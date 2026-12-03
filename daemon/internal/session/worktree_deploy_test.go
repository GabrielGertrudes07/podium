package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/deploy"
)

func TestParseWorktreeConfigSecaoDeploy(t *testing.T) {
	casos := []struct {
		nome     string
		src      string
		quer     *deploy.Config
		erroDep  string // trecho de DeployErr
		erro     string // trecho do erro geral do parse
		preparar string
	}{
		{"sem seção", `preparar = "make"`, nil, "", "", "make"},
		{"deploy completo", "preparar = \"make\"\n[deploy]\ncomando = \"scripts/deploy.sh --env prod\" # comentário\nalvo = 'vps'\nsaude = \"https://x.test/h\"\ntrava = \"srv\"\ntimeout = \"3m\"\n",
			&deploy.Config{Comando: "scripts/deploy.sh --env prod", Alvo: "vps", Saude: "https://x.test/h", Trava: "srv", Timeout: 3 * time.Minute}, "", "", "make"},
		{"deploy inválido não derruba o resto", "preparar = \"make\"\n[deploy]\ncomando = \"x\"\n", nil, "falta o alvo", "", "make"},
		{"chave de setup dentro de [deploy] é erro do deploy", "[deploy]\ncomando = \"x\"\nalvo = \"a\"\ncopiar = \"y\"\n", nil, "desconhecida", "", ""},
		{"valor sem aspas no deploy", "[deploy]\ncomando = x\nalvo = \"a\"\n", nil, "aspas", "", ""},
		{"segredo no toml", "[deploy]\ncomando = \"curl -H 'Authorization: Bearer abcdefgh12345678' x\"\nalvo = \"a\"\n", nil, "segredo", "", ""},
		{"seção desconhecida", "[outra]\nx = \"1\"\n", nil, "", "seção desconhecida", ""},
		{"seção repetida", "[deploy]\ncomando = \"x\"\nalvo = \"a\"\n[deploy]\n", nil, "", "repetida", ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got, err := parseWorktreeConfig(c.src)
			if c.erro != "" {
				if err == nil || !strings.Contains(err.Error(), c.erro) {
					t.Fatalf("erro = %v, quer %q", err, c.erro)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Preparar != c.preparar {
				t.Errorf("preparar = %q", got.Preparar)
			}
			if c.erroDep != "" {
				if got.DeployErr == nil || !strings.Contains(got.DeployErr.Error(), c.erroDep) || got.Deploy != nil {
					t.Fatalf("DeployErr = %v, Deploy = %+v; quer erro %q", got.DeployErr, got.Deploy, c.erroDep)
				}
				return
			}
			if got.DeployErr != nil {
				t.Fatalf("DeployErr = %v", got.DeployErr)
			}
			if (c.quer == nil) != (got.Deploy == nil) || (c.quer != nil && *c.quer != *got.Deploy) {
				t.Errorf("Deploy = %+v, quer %+v", got.Deploy, c.quer)
			}
		})
	}
}

func TestLerDeploy(t *testing.T) {
	repo := t.TempDir()
	if _, err := LerDeploy(repo); !errors.Is(err, deploy.ErrSemDeploy) {
		t.Fatalf("sem arquivo: %v", err)
	}
	gravar := func(s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(repo, ".podium"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, worktreeConfigPath), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gravar(`preparar = "make"`)
	if _, err := LerDeploy(repo); !errors.Is(err, deploy.ErrSemDeploy) {
		t.Fatalf("sem seção: %v", err)
	}
	gravar("[deploy]\ncomando = \"x\"\n")
	if _, err := LerDeploy(repo); err == nil || errors.Is(err, deploy.ErrSemDeploy) {
		t.Fatalf("inválido deve dar erro próprio: %v", err)
	}
	gravar("[deploy]\ncomando = \"./d\"\nalvo = \"a\"\n")
	c, err := LerDeploy(repo)
	if err != nil || c.Alvo != "a" || c.Comando != "./d" || c.Chave() != "a" {
		t.Fatalf("LerDeploy = %+v, %v", c, err)
	}
}

func TestSetupWorktreeIgnoraDeployInvalido(t *testing.T) {
	repo, wt := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".podium"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := "preparar = \"echo ok > preparado\"\n[deploy]\ncomando = \"x\"\n" // [deploy] sem alvo
	if err := os.WriteFile(filepath.Join(repo, worktreeConfigPath), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	msg, failed := setupWorktree(t.Context(), repo, wt)
	if failed {
		t.Fatalf("[deploy] inválido derrubou o setup: %s", msg)
	}
	if _, err := os.Stat(filepath.Join(wt, "preparado")); err != nil {
		t.Errorf("preparar não rodou: %v", err)
	}
}
