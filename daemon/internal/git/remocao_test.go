package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Defeito nomeado: `git worktree remove` apaga arquivos ignorados (.env, chaves, bancos locais) sem avisar.
func TestRemoverBloqueiaArquivoIgnoradoQueNaoDaParaRecriar(t *testing.T) {
	repo := newRepo(t)
	s := semGH()
	ctx := context.Background()
	w, err := s.CreateWorktree(ctx, repo, "segredo")
	if err != nil {
		t.Fatal(err)
	}
	// o .gitignore chega ao worktree por um commit que também está em origin/main
	if err := os.WriteFile(filepath.Join(w.Path, ".gitignore"), []byte(".env\nnode_modules/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, w.Path, "git", "add", ".gitignore")
	run(t, w.Path, "git", "commit", "-m", "ignora")
	run(t, w.Path, "git", "push", "origin", "HEAD:main")
	run(t, repo, "git", "fetch", "origin")

	env := filepath.Join(w.Path, ".env")
	if err := os.WriteFile(env, []byte("TOKEN=abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	var nr *NotRemovableError
	_, err = s.RemoveWorktree(ctx, w)
	if !errors.As(err, &nr) || !strings.Contains(err.Error(), ".env") {
		t.Fatalf("devia bloquear citando .env: %v", err)
	}
	if b, _ := os.ReadFile(env); string(b) != "TOKEN=abc" {
		t.Fatal("perdeu o .env")
	}

	// só regenerável (node_modules) não bloqueia
	if err := os.Remove(env); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(w.Path, "node_modules", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Path, "node_modules", "x", "i.js"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res, err := s.RemoveWorktree(ctx, w); err != nil || res.Already {
		t.Fatalf("node_modules ignorado devia permitir: %+v %v", res, err)
	}
	if _, err := os.Stat(w.Path); err == nil {
		t.Fatal("pasta continua")
	}
}

// Defeito nomeado: erro de Lstat (permissão, I/O) era tratado como "pasta já removida".
func TestErroAoVerificarPastaNaoViraJaRemovido(t *testing.T) {
	repo := newRepo(t)
	s := semGH()
	ctx := context.Background()
	w, err := s.CreateWorktree(ctx, repo, "perm")
	if err != nil {
		t.Fatal(err)
	}
	// caminho cujo pai é um arquivo: Lstat devolve ENOTDIR, não ENOENT
	arq := filepath.Join(t.TempDir(), "arquivo")
	if err := os.WriteFile(arq, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	falso := w
	falso.Path = filepath.Join(arq, "wt")
	var nr *NotRemovableError
	res, err := s.RemoveWorktree(ctx, falso)
	if !errors.As(err, &nr) || res.Already {
		t.Fatalf("erro de Lstat não pode virar Already: %+v %v", res, err)
	}
}

// Defeito nomeado: a checagem da sessão acontecia fora do lock; o guard roda dentro dele, antes de remover.
func TestGuardBloqueiaARemocaoSemTocarNoWorktree(t *testing.T) {
	repo := newRepo(t)
	s := semGH()
	ctx := context.Background()
	w, err := s.CreateWorktree(ctx, repo, "guarda")
	if err != nil {
		t.Fatal(err)
	}
	var nr *NotRemovableError
	_, err = s.RemoveWorktree(ctx, w, func() []string { return []string{"sessão filha aberta"} })
	if !errors.As(err, &nr) || !strings.Contains(err.Error(), "sessão filha aberta") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(w.Path); err != nil || !branchExists(t, repo, w.Branch) {
		t.Fatal("o guard não impediu a remoção")
	}
}
