package session

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func repoSetup(t *testing.T, cfg string) (repo, wt string) {
	t.Helper()
	repo, wt = t.TempDir(), t.TempDir()
	run := func(a ...string) {
		if out, err := exec.Command("git", append([]string{"-C", repo}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", a, err, out)
		}
	}
	run("init", "-q")
	w := func(p, c string) {
		os.MkdirAll(filepath.Dir(filepath.Join(repo, p)), 0o755)
		os.WriteFile(filepath.Join(repo, p), []byte(c), 0o644)
	}
	w(".gitignore", "vendor/\n.env.testing\nnode_modules/\n")
	w("vendor/a/b.php", "x")
	w(".env.testing", "SEGREDO=1")
	w("node_modules/m/i.js", "y")
	w("tracked.txt", "t")
	if cfg != "" {
		w(worktreeConfigPath, cfg)
	}
	return
}

func TestSetupWorktree(t *testing.T) {
	t.Parallel()
	cases := []struct {
		nome, cfg string
		confere   func(t *testing.T, repo, wt, msg string)
	}{
		{"sem config = comportamento atual", "", func(t *testing.T, repo, wt, msg string) {
			if msg != "" {
				t.Fatalf("msg = %q", msg)
			}
			if _, err := os.Stat(filepath.Join(wt, "vendor")); err == nil {
				t.Fatal("copiou sem config")
			}
		}},
		{"copia vendor e .env.testing, liga node_modules", "copiar = [\"vendor\", \".env.testing\"]\nligar = [\n  \"node_modules\", # dep\n]\n", func(t *testing.T, repo, wt, msg string) {
			if msg != "" {
				t.Fatalf("msg = %q", msg)
			}
			if b, _ := os.ReadFile(filepath.Join(wt, "vendor/a/b.php")); string(b) != "x" {
				t.Fatal("vendor não copiado")
			}
			if b, _ := os.ReadFile(filepath.Join(wt, ".env.testing")); string(b) != "SEGREDO=1" {
				t.Fatal(".env.testing não copiado")
			}
			if l, err := os.Readlink(filepath.Join(wt, "node_modules")); err != nil || l != filepath.Join(repo, "node_modules") {
				t.Fatalf("symlink: %q %v", l, err)
			}
		}},
		{"recusa ../ e absoluto", "copiar = [\"../fora\", \"/etc/passwd\"]\nligar = [\"a/../../x\"]\n", func(t *testing.T, repo, wt, msg string) {
			if strings.Count(msg, "recusado") != 3 {
				t.Fatalf("msg = %q", msg)
			}
		}},
		{"copiar de arquivo versionado (não ignorado) é recusado", "copiar = [\"tracked.txt\"]\n", func(t *testing.T, repo, wt, msg string) {
			if !strings.Contains(msg, "não é ignorado") {
				t.Fatalf("msg = %q", msg)
			}
			if _, err := os.Stat(filepath.Join(wt, "tracked.txt")); err == nil {
				t.Fatal("copiou")
			}
		}},
		{"preparar roda no worktree e a saída vai na msg", "preparar = 'echo oi > feito.txt; echo saiu'\n", func(t *testing.T, repo, wt, msg string) {
			if _, err := os.Stat(filepath.Join(wt, "feito.txt")); err != nil {
				t.Fatal("não rodou no worktree")
			}
			if !strings.Contains(msg, "saiu") {
				t.Fatalf("msg = %q", msg)
			}
		}},
		{"preparar que falha avisa", "preparar = \"echo ruim; exit 3\"\n", func(t *testing.T, repo, wt, msg string) {
			if !strings.Contains(msg, "falhou") || !strings.Contains(msg, "ruim") {
				t.Fatalf("msg = %q", msg)
			}
		}},
		{"toml inválido avisa", "lixo\n", func(t *testing.T, repo, wt, msg string) {
			if !strings.Contains(msg, "inválido") {
				t.Fatalf("msg = %q", msg)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.nome, func(t *testing.T) {
			repo, wt := repoSetup(t, c.cfg)
			msg, _ := setupWorktree(context.Background(), repo, wt)
			c.confere(t, repo, wt, msg)
		})
	}
}

func TestSetupWorktreeRecusaSymlinkDeOrigem(t *testing.T) {
	t.Parallel()
	repo, wt := repoSetup(t, "ligar = [\"escape\"]\ncopiar = [\"vendor/link\"]\n")
	os.Symlink("/etc", filepath.Join(repo, "escape"))
	os.Symlink("/etc/passwd", filepath.Join(repo, "vendor", "link"))
	msg, failed := setupWorktree(context.Background(), repo, wt)
	if !failed || strings.Count(msg, "symlink") != 2 {
		t.Fatalf("msg = %q", msg)
	}
	if _, err := os.Lstat(filepath.Join(wt, "escape")); err == nil {
		t.Fatal("ligou symlink para fora")
	}
}

func TestSetupWorktreeTimeout(t *testing.T) {
	old := setupTimeout
	setupTimeout = 300 * time.Millisecond
	defer func() { setupTimeout = old }()
	repo, wt := repoSetup(t, "preparar = \"sleep 30\"\n")
	t0 := time.Now()
	msg, failed := setupWorktree(context.Background(), repo, wt)
	if !failed || !strings.Contains(msg, "estourou") || time.Since(t0) > 10*time.Second {
		t.Fatalf("msg = %q em %s", msg, time.Since(t0))
	}
}
