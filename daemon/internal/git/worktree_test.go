package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestSlug(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Corrigir bug do Login", "corrigir-bug-do-login"},
		{"  Ação  rápida!! ", "acao-rapida"},
		{"", "sessao"},
		{"???", "sessao"},
		{"../../etc/passwd", "etc-passwd"},
		{strings.Repeat("a", 80), strings.Repeat("a", 40)},
		{"Plano 08 — Git/PR", "plano-08-git-pr"},
	}
	for _, c := range cases {
		if got := Slug(c.in); got != c.want {
			t.Errorf("Slug(%q) = %q, quero %q", c.in, got, c.want)
		}
	}
}

func TestCriarWorktreeParteDeOriginMain(t *testing.T) {
	repo := newRepo(t)
	s := semGH()
	// um commit local à frente do origin/main não pode ir junto: o worktree parte de origin/main
	run(t, repo, "git", "checkout", "-b", "outra")
	commitIn(t, repo, "local.txt")
	originMain := run(t, repo, "git", "rev-parse", "origin/main")

	w, err := s.CreateWorktree(context.Background(), repo, "Minha Tarefa")
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(repo, ".claude", "worktrees", "minha-tarefa")
	if w.Path != wantPath || w.Branch != "podium/minha-tarefa" || w.Repo != repo {
		t.Fatalf("worktree inesperado: %+v", w)
	}
	if w.BaseRef != "origin/main" || w.BaseSHA != originMain {
		t.Fatalf("base = %s %s, quero origin/main %s", w.BaseRef, w.BaseSHA, originMain)
	}
	if head := run(t, w.Path, "git", "rev-parse", "HEAD"); head != originMain {
		t.Fatalf("HEAD do worktree %s, quero %s", head, originMain)
	}
	if br := run(t, w.Path, "git", "rev-parse", "--abbrev-ref", "HEAD"); br != "podium/minha-tarefa" {
		t.Fatalf("branch do worktree %q", br)
	}
	if _, err := os.Stat(filepath.Join(w.Path, "local.txt")); err == nil {
		t.Fatal("o worktree herdou o commit local, não só origin/main")
	}
	// o repositório principal não fica sujo por causa de .claude/worktrees (info/exclude local, sem tocar em arquivo versionado)
	if st := run(t, repo, "git", "status", "--porcelain"); st != "" {
		t.Fatalf("repo principal ficou sujo: %q", st)
	}
}

func TestCriarWorktreeSemRepositorio(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	_, err := semGH().CreateWorktree(context.Background(), dir, "x")
	if !errors.Is(err, ErrNotRepo) {
		t.Fatalf("err = %v, quero ErrNotRepo", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude")); err == nil {
		t.Fatal("criou .claude fora de repositório")
	}
}

func TestCriarWorktreeRepoSemBase(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	run(t, dir, "git", "init", "-b", "main") // sem commit: não há de onde partir
	_, err := semGH().CreateWorktree(context.Background(), dir, "x")
	if !errors.Is(err, ErrNoBase) {
		t.Fatalf("err = %v, quero ErrNoBase", err)
	}
}

func TestCriarWorktreeNomeOcupadoNaoReaproveita(t *testing.T) {
	repo := newRepo(t)
	s := semGH()
	if err := os.MkdirAll(filepath.Join(repo, ".claude", "worktrees", "dup"), 0o755); err != nil { // pasta de outra pessoa
		t.Fatal(err)
	}
	run(t, repo, "git", "branch", "podium/dup-2") // branch solta
	w, err := s.CreateWorktree(context.Background(), repo, "dup")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(w.Path) != "dup-3" || w.Branch != "podium/dup-3" {
		t.Fatalf("reaproveitou nome ocupado: %+v", w)
	}
	if _, err := os.Stat(filepath.Join(repo, ".claude", "worktrees", "dup")); err != nil {
		t.Fatal("mexeu na pasta que já existia")
	}
}

func TestCriarWorktreeDuasAberturasSimultaneasNaoColidem(t *testing.T) {
	repo := newRepo(t)
	s := semGH()
	const n = 6
	var wg sync.WaitGroup
	res := make([]Worktree, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res[i], errs[i] = s.CreateWorktree(context.Background(), repo, "mesmo titulo")
		}(i)
	}
	wg.Wait()
	paths, branches := map[string]bool{}, map[string]bool{}
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("criação %d: %v", i, errs[i])
		}
		if paths[res[i].Path] || branches[res[i].Branch] {
			t.Fatalf("colisão: %+v", res[i])
		}
		paths[res[i].Path], branches[res[i].Branch] = true, true
		if _, err := os.Stat(res[i].Path); err != nil {
			t.Fatalf("pasta ausente: %v", err)
		}
	}
}

func TestCriarWorktreeFalhaAMeioNaoDeixaRastro(t *testing.T) {
	repo := newRepo(t)
	f := &fakeGH{failGit: func(args []string) error {
		if len(args) > 1 && args[0] == "worktree" && args[1] == "add" {
			return &RunError{Name: "git", Args: args, Stderr: "fatal: disco cheio", Code: 128, Err: errExit}
		}
		return nil
	}}
	_, err := New(Options{Run: f}).CreateWorktree(context.Background(), repo, "quebra")
	if err == nil {
		t.Fatal("esperava erro")
	}
	if _, err := os.Stat(filepath.Join(repo, ".claude", "worktrees", "quebra")); err == nil {
		t.Fatal("sobrou a pasta do worktree")
	}
	if branchExists(t, repo, "podium/quebra") {
		t.Fatal("sobrou a branch")
	}
	if l := run(t, repo, "git", "worktree", "list", "--porcelain"); strings.Count(l, "worktree ") != 1 {
		t.Fatalf("sobrou worktree registrado:\n%s", l)
	}
}

func TestRollbackDesfazWorktreeNovo(t *testing.T) {
	repo := newRepo(t)
	s := semGH()
	w, err := s.CreateWorktree(context.Background(), repo, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Rollback(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.Path); err == nil {
		t.Fatal("pasta continua")
	}
	if branchExists(t, repo, w.Branch) {
		t.Fatal("branch continua")
	}
}

func TestRollbackNaoApagaTrabalhoNemBranchComCommit(t *testing.T) {
	repo := newRepo(t)
	s := semGH()
	ctx := context.Background()

	sujo, _ := s.CreateWorktree(ctx, repo, "sujo")
	if err := os.WriteFile(filepath.Join(sujo.Path, "novo.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Rollback(ctx, sujo); err == nil {
		t.Fatal("rollback removeu worktree com arquivo novo")
	}
	if _, err := os.Stat(filepath.Join(sujo.Path, "novo.txt")); err != nil {
		t.Fatal("perdeu o arquivo do worktree sujo")
	}

	com, _ := s.CreateWorktree(ctx, repo, "commitado")
	sha := commitIn(t, com.Path, "c.txt")
	_ = s.Rollback(ctx, com) // remove a pasta (limpa), mas a branch tem commit próprio: tem que ficar
	if !branchExists(t, repo, com.Branch) {
		t.Fatal("rollback apagou branch com commit próprio")
	}
	if got := run(t, repo, "git", "rev-parse", com.Branch); got != sha {
		t.Fatalf("branch mudou: %s", got)
	}
}

func TestRemoverLimpoEMergeadoApagaWorktreeEBranch(t *testing.T) {
	repo := newRepo(t)
	s := semGH()
	ctx := context.Background()
	w, _ := s.CreateWorktree(ctx, repo, "feito")
	outro, _ := s.CreateWorktree(ctx, repo, "outro")

	sha := commitIn(t, w.Path, "f.txt")
	run(t, w.Path, "git", "push", "origin", "HEAD:main") // mergeado de verdade no origin/main
	run(t, repo, "git", "fetch", "origin")

	res, err := s.RemoveWorktree(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if res.Already || !res.BranchDeleted {
		t.Fatalf("resultado %+v", res)
	}
	if _, err := os.Stat(w.Path); err == nil {
		t.Fatal("pasta continua")
	}
	if branchExists(t, repo, w.Branch) {
		t.Fatal("branch mergeada deveria ter sido apagada")
	}
	if run(t, repo, "git", "rev-parse", "origin/main") != sha {
		t.Fatal("origin/main mudou")
	}
	if _, err := os.Stat(outro.Path); err != nil || !branchExists(t, repo, outro.Branch) {
		t.Fatal("mexeu em outro worktree")
	}
	// idempotente
	res, err = s.RemoveWorktree(ctx, w)
	if err != nil || !res.Already {
		t.Fatalf("segunda remoção: %+v %v", res, err)
	}
}

func TestRemoverWorktreeSemCommitNemMudancaEstaMergeado(t *testing.T) {
	repo := newRepo(t)
	s := semGH()
	w, _ := s.CreateWorktree(context.Background(), repo, "vazio")
	res, err := s.RemoveWorktree(context.Background(), w)
	if err != nil || !res.BranchDeleted {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestRemoverSujoRecusaENaoApagaNada(t *testing.T) {
	repo := newRepo(t)
	s := semGH()
	ctx := context.Background()
	w, _ := s.CreateWorktree(ctx, repo, "sujo")
	for _, f := range []string{"novo.txt"} {
		if err := os.WriteFile(filepath.Join(w.Path, f), []byte("trabalho"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(w.Path, "a.txt"), []byte("alterado\n"), 0o644); err != nil { // arquivo versionado alterado
		t.Fatal(err)
	}
	_, err := s.RemoveWorktree(ctx, w)
	var nr *NotRemovableError
	if !errors.As(err, &nr) {
		t.Fatalf("err = %v, quero NotRemovableError", err)
	}
	if !strings.Contains(strings.Join(nr.Reasons, " "), "2 arquivo") {
		t.Fatalf("o motivo deveria dizer quantos arquivos: %v", nr.Reasons)
	}
	if b, _ := os.ReadFile(filepath.Join(w.Path, "novo.txt")); string(b) != "trabalho" {
		t.Fatal("perdeu o arquivo novo")
	}
	if b, _ := os.ReadFile(filepath.Join(w.Path, "a.txt")); string(b) != "alterado\n" {
		t.Fatal("desfez a alteração")
	}
	if !branchExists(t, repo, w.Branch) {
		t.Fatal("apagou a branch")
	}
}

func TestRemoverNuncaApagaBranchNaoMergeada(t *testing.T) {
	repo := newRepo(t)
	s := semGH()
	ctx := context.Background()
	w, _ := s.CreateWorktree(ctx, repo, "trabalho")
	sha := commitIn(t, w.Path, "t.txt") // commit só local: não está em origin/main
	_, err := s.RemoveWorktree(ctx, w)
	var nr *NotRemovableError
	if !errors.As(err, &nr) {
		t.Fatalf("err = %v, quero NotRemovableError", err)
	}
	if !strings.Contains(strings.Join(nr.Reasons, " "), "ainda não estão") {
		t.Fatalf("motivo: %v", nr.Reasons)
	}
	if _, err := os.Stat(w.Path); err != nil {
		t.Fatal("removeu a pasta do trabalho não mergeado")
	}
	if got := run(t, repo, "git", "rev-parse", w.Branch); got != sha {
		t.Fatalf("branch mudou: %s", got)
	}
}

func prJSON(state, head string) string {
	return `{"number":42,"state":"` + state + `","url":"https://github.com/o/r/pull/42","headRefOid":"` + head + `","statusCheckRollup":[]}`
}

func TestRemoverMergeadoPorSquashSoComPRDaMesmaPonta(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()
	w, _ := semGH().CreateWorktree(ctx, repo, "squash")
	sha := commitIn(t, w.Path, "s.txt")

	// PR mergeado, mas de outra ponta (alguém commitou depois): não pode remover
	f := &fakeGH{gh: func(int, []string) (string, error) { return prJSON("MERGED", strings.Repeat("0", 40)), nil }}
	_, err := newSvc(f, newClock()).RemoveWorktree(ctx, w)
	var nr *NotRemovableError
	if !errors.As(err, &nr) {
		t.Fatalf("PR de outra ponta: err = %v", err)
	}

	// PR aberto: não pode
	f = &fakeGH{gh: func(int, []string) (string, error) { return prJSON("OPEN", sha), nil }}
	if _, err := newSvc(f, newClock()).RemoveWorktree(ctx, w); !errors.As(err, &nr) {
		t.Fatalf("PR aberto: err = %v", err)
	}

	// PR mergeado com a mesma ponta (squash): remove a pasta, mas NÃO apaga a branch (git não prova o merge)
	f = &fakeGH{gh: func(int, []string) (string, error) { return prJSON("MERGED", sha), nil }}
	res, err := newSvc(f, newClock()).RemoveWorktree(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if res.BranchDeleted {
		t.Fatal("apagou branch que o git não prova mergeada")
	}
	if _, err := os.Stat(w.Path); err == nil {
		t.Fatal("pasta continua")
	}
	if !branchExists(t, repo, w.Branch) {
		t.Fatal("a branch tinha que continuar")
	}
}

func TestRemoverPastaForaDoLugarOuBranchTrocada(t *testing.T) {
	repo := newRepo(t)
	s := semGH()
	ctx := context.Background()
	w, _ := s.CreateWorktree(ctx, repo, "trocada")
	run(t, w.Path, "git", "switch", "-c", "outra-coisa")
	_, err := s.RemoveWorktree(ctx, w)
	var nr *NotRemovableError
	if !errors.As(err, &nr) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(w.Path); err != nil {
		t.Fatal("removeu worktree que mudou de branch")
	}
}

func TestRemoverSemOrigemAindaFuncionaComMainLocal(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	run(t, dir, "git", "init", "-b", "main")
	commitIn(t, dir, "a.txt")
	s := semGH()
	w, err := s.CreateWorktree(context.Background(), dir, "local")
	if err != nil {
		t.Fatal(err)
	}
	if w.BaseRef != "main" {
		t.Fatalf("base %s", w.BaseRef)
	}
	if _, err := s.RemoveWorktree(context.Background(), w); err != nil {
		t.Fatal(err)
	}
}
