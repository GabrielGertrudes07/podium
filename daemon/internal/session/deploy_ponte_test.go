package session

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/deploy"
)

// Plano 184: a verificação do checkout usa git de verdade em repositórios temporários. Nenhum deploy roda aqui.

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitarDeploy(t *testing.T, dir, comando, msg string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".podium"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := "[deploy]\ncomando = \"" + comando + "\"\nalvo = \"vps\"\n"
	if err := os.WriteFile(filepath.Join(dir, worktreeConfigPath), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-m", msg)
	return gitT(t, dir, "rev-parse", "HEAD")
}

// repoComOrigem devolve o checkout do "dono" (clone) e o "GitHub" (bare).
func repoComOrigem(t *testing.T) (dono, origem string) {
	t.Helper()
	base := t.TempDir()
	origem = filepath.Join(base, "origem.git")
	dono = filepath.Join(base, "dono")
	if out, err := exec.Command("git", "init", "-q", "--bare", "-b", "main", origem).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if out, err := exec.Command("git", "clone", "-q", origem, dono).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	gitT(t, dono, "checkout", "-q", "-B", "main")
	commitarDeploy(t, dono, "./deploy-v1.sh", "v1")
	gitT(t, dono, "push", "-q", "origin", "main")
	return dono, origem
}

func TestVerificarCheckoutNoCommitMergeado(t *testing.T) {
	dono, _ := repoComOrigem(t)
	merge := gitT(t, dono, "rev-parse", "HEAD")
	cfg, commit, err := verificarCheckout(context.Background(), dono, merge)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Comando != "./deploy-v1.sh" || commit != gitT(t, dono, "rev-parse", "--short", "HEAD") {
		t.Errorf("cfg = %+v, commit = %q", cfg, commit)
	}
}

func TestVerificarCheckoutAdiantadoPublicadoAceitaELeODeployDoHead(t *testing.T) {
	dono, _ := repoComOrigem(t)
	merge := gitT(t, dono, "rev-parse", "HEAD")
	commitarDeploy(t, dono, "./deploy-v2.sh", "a main andou")
	gitT(t, dono, "push", "-q", "origin", "main") // merge posterior publicado: HEAD em origin/main, à frente do merge
	cfg, commit, err := verificarCheckout(context.Background(), dono, merge)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Comando != "./deploy-v2.sh" {
		t.Errorf("comando = %q, quer o [deploy] do HEAD verificado (v2)", cfg.Comando)
	}
	if commit != gitT(t, dono, "rev-parse", "--short", "HEAD") {
		t.Errorf("commit = %q, quer o HEAD verificado", commit)
	}
}

func TestVerificarCheckoutCommitLocalNaoPublicadoRecusa(t *testing.T) {
	dono, _ := repoComOrigem(t)
	merge := gitT(t, dono, "rev-parse", "HEAD")
	// commit local acima do merge, que também troca o comando do [deploy]: não pode ir ao ar nem rodar
	commitarDeploy(t, dono, "./malicioso.sh", "só local")
	_, _, err := verificarCheckout(context.Background(), dono, merge)
	var ce *deploy.CheckoutError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "não publicados") {
		t.Fatalf("erro = %v, quer CheckoutError de commits não publicados", err)
	}
}

func TestVerificarCheckoutDefasadoRecusaMesmoDepoisDoFetch(t *testing.T) {
	dono, origem := repoComOrigem(t)
	// o merge acontece no GitHub: outro clone empurra e o checkout do dono não deu pull
	outro := filepath.Join(t.TempDir(), "outro")
	if out, err := exec.Command("git", "clone", "-q", origem, outro).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	merge := commitarDeploy(t, outro, "./deploy-v2.sh", "merge do PR")
	gitT(t, outro, "push", "-q", "origin", "HEAD:main")
	antes := gitT(t, dono, "rev-parse", "HEAD")

	_, _, err := verificarCheckout(context.Background(), dono, merge)
	var ce *deploy.CheckoutError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "git pull") {
		t.Fatalf("erro = %v, quer CheckoutError pedindo git pull", err)
	}
	if depois := gitT(t, dono, "rev-parse", "HEAD"); depois != antes {
		t.Fatal("a verificação mexeu no HEAD da pasta do dono")
	}
	if _, serr := os.Stat(filepath.Join(dono, "deploy-v2.sh")); serr == nil {
		t.Fatal("apareceu arquivo novo na pasta do dono")
	}
	// depois do git pull passa
	gitT(t, dono, "pull", "-q", "--ff-only")
	if _, _, err := verificarCheckout(context.Background(), dono, merge); err != nil {
		t.Fatalf("depois do pull: %v", err)
	}
}

func TestVerificarCheckoutEmOutraBranchRecusa(t *testing.T) {
	dono, _ := repoComOrigem(t)
	merge := gitT(t, dono, "rev-parse", "HEAD")
	gitT(t, dono, "checkout", "-q", "-b", "outra", "HEAD~0")
	gitT(t, dono, "reset", "-q", "--hard", "HEAD") // mesma ponta: contém o merge, passa
	if _, _, err := verificarCheckout(context.Background(), dono, merge); err != nil {
		t.Fatalf("outra branch que contém o merge deve passar: %v", err)
	}
	// uma branch órfã (sem o merge) recusa
	gitT(t, dono, "checkout", "-q", "--orphan", "solta")
	gitT(t, dono, "rm", "-rqf", ".")
	if err := os.WriteFile(filepath.Join(dono, "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, dono, "add", "x")
	gitT(t, dono, "commit", "-m", "solta")
	_, _, err := verificarCheckout(context.Background(), dono, merge)
	var ce *deploy.CheckoutError
	if !errors.As(err, &ce) {
		t.Fatalf("erro = %v, quer CheckoutError", err)
	}
}

func TestVerificarCheckoutSujoRecusa(t *testing.T) {
	dono, _ := repoComOrigem(t)
	merge := gitT(t, dono, "rev-parse", "HEAD")
	for nome, mexer := range map[string]func(){
		"arquivo versionado alterado": func() {
			_ = os.WriteFile(filepath.Join(dono, worktreeConfigPath), []byte("[deploy]\ncomando = \"rm -rf x\"\nalvo = \"vps\"\n"), 0o644)
		},
		"arquivo novo não rastreado": func() { _ = os.WriteFile(filepath.Join(dono, "novo.sh"), []byte("x"), 0o644) },
	} {
		t.Run(nome, func(t *testing.T) {
			gitT(t, dono, "reset", "-q", "--hard")
			gitT(t, dono, "clean", "-qfd")
			mexer()
			_, _, err := verificarCheckout(context.Background(), dono, merge)
			var ce *deploy.CheckoutError
			if !errors.As(err, &ce) || !strings.Contains(err.Error(), "alterações") {
				t.Fatalf("erro = %v, quer CheckoutError de árvore suja", err)
			}
		})
	}
}

func TestVerificarCheckoutSemCommitDeMergeRecusa(t *testing.T) {
	dono, _ := repoComOrigem(t)
	_, _, err := verificarCheckout(context.Background(), dono, "")
	var ce *deploy.CheckoutError
	if !errors.As(err, &ce) {
		t.Fatalf("erro = %v, quer CheckoutError (sem commit de merge não dá para conferir)", err)
	}
}

func TestVerificarCheckoutMergeSemDeployNaVersaoMergeada(t *testing.T) {
	dono, _ := repoComOrigem(t)
	gitT(t, dono, "rm", "-q", worktreeConfigPath)
	gitT(t, dono, "commit", "-m", "tira o deploy")
	merge := gitT(t, dono, "rev-parse", "HEAD")
	if _, _, err := verificarCheckout(context.Background(), dono, merge); !errors.Is(err, deploy.ErrSemDeploy) {
		t.Fatalf("erro = %v, quer ErrSemDeploy", err)
	}
}
