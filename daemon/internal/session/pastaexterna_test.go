package session

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Plano 99: o caminho que o dono aprova é sempre canônico (sem links) e a raiz é o toplevel git.
func TestCanonicalDirRecusaRelativoInexistenteEArquivo(t *testing.T) {
	t.Parallel()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	arq := filepath.Join(base, "a.txt")
	if err := os.WriteFile(arq, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for nome, p := range map[string]string{"vazio": "", "relativo": "x/y", "relativo ..": "../x", "inexistente": filepath.Join(base, "nada"), "arquivo": arq} {
		_, err := CanonicalDir(p)
		var inv *InvalidError
		if !errors.As(err, &inv) {
			t.Errorf("%s: err = %v, quer InvalidError", nome, err)
		}
	}
	// ".." no meio é resolvido no disco; link vira o destino real
	real := filepath.Join(base, "real")
	_ = os.MkdirAll(filepath.Join(real, "sub"), 0o755)
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{real, link, filepath.Join(link, "sub", "..")} {
		got, err := CanonicalDir(p)
		if err != nil || got != real {
			t.Errorf("CanonicalDir(%q) = %q, %v, quer %q", p, got, err, real)
		}
	}
}

func TestRaizDaPastaEhOToplevelGitOuAPropriaPasta(t *testing.T) {
	t.Parallel()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	repo := filepath.Join(base, "repo")
	_ = os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	_ = os.MkdirAll(filepath.Join(repo, "a", "b"), 0o755)
	wt := filepath.Join(repo, ".claude", "worktrees", "x") // worktree: .git é um ARQUIVO e a raiz é o próprio worktree
	_ = os.MkdirAll(wt, 0o755)
	_ = os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: x"), 0o644)
	solta := filepath.Join(base, "solta", "c")
	_ = os.MkdirAll(solta, 0o755)
	for nome, c := range map[string]struct{ in, want string }{
		"raiz":        {repo, repo},
		"subpasta":    {filepath.Join(repo, "a", "b"), repo},
		"worktree":    {wt, wt},
		"fora de git": {solta, solta},
	} {
		if got := RaizDaPasta(c.in); got != c.want {
			t.Errorf("%s: RaizDaPasta(%q) = %q, quer %q", nome, c.in, got, c.want)
		}
	}
}

func TestSobNaoCasaPrefixoDeNome(t *testing.T) {
	t.Parallel()
	if !sob("/a/repo", "/a/repo/x") || !sob("/a/repo", "/a/repo") {
		t.Error("subpasta e a própria raiz estão sob a raiz")
	}
	if sob("/a/repo", "/a/repo2") || sob("/a/repo", "/a") || sob("/a/repo", "/a/repo/../x") {
		t.Error("/a/repo2, o pai e fora não estão sob /a/repo")
	}
}
