package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const prComChecks = `{"number":7,"state":"OPEN","url":"https://github.com/o/r/pull/7","headRefOid":"abc",
"statusCheckRollup":[
 {"__typename":"CheckRun","status":"COMPLETED","conclusion":"SUCCESS"},
 {"__typename":"CheckRun","status":"COMPLETED","conclusion":"FAILURE"},
 {"__typename":"CheckRun","status":"IN_PROGRESS","conclusion":""},
 {"__typename":"StatusContext","state":"SUCCESS"}]}`

func gitRunErr(stderr string, code int, err error) error {
	return &RunError{Name: "gh", Args: []string{"pr", "view"}, Stderr: stderr, Code: code, Err: err}
}

func TestInspectEstadoLocalESemPR(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()
	s := semGH()
	w, _ := s.CreateWorktree(ctx, repo, "estado")
	commitIn(t, w.Path, "c1.txt")
	commitIn(t, w.Path, "c2.txt")
	if err := os.WriteFile(filepath.Join(w.Path, "sujo.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Path, "a.txt"), []byte("mudou\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fakeGH{} // gh: "no pull requests found"
	gs, err := newSvc(f, newClock()).Inspect(ctx, w.Path, &w, true)
	if err != nil {
		t.Fatal(err)
	}
	if gs.Branch != w.Branch || gs.Dirty != 2 || gs.Ahead != 2 || gs.Behind != 0 {
		t.Fatalf("estado: %+v", gs)
	}
	if gs.PR != nil || gs.Degradado != nil {
		t.Fatalf("sem PR não é erro: pr=%v degradado=%v", gs.PR, gs.Degradado)
	}
	if gs.Worktree == nil || gs.Worktree.Removable || len(gs.Worktree.Blockers) == 0 || gs.Worktree.Path != w.Path {
		t.Fatalf("worktree: %+v", gs.Worktree)
	}
}

func TestInspectPastaForaDeGit(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	_, err := semGH().Inspect(context.Background(), dir, nil, true)
	if !errors.Is(err, ErrNotRepo) {
		t.Fatalf("err = %v", err)
	}
}

func TestInspectPRComChecks(t *testing.T) {
	repo := newRepo(t)
	run(t, repo, "git", "switch", "-c", "feat/x")
	f := &fakeGH{gh: func(int, []string) (string, error) { return prComChecks, nil }}
	gs, err := newSvc(f, newClock()).Inspect(context.Background(), repo, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if gs.PR == nil || gs.PR.Number != 7 || gs.PR.State != "aberto" || !strings.HasSuffix(gs.PR.URL, "/pull/7") {
		t.Fatalf("pr: %+v", gs.PR)
	}
	c := gs.PR.Checks
	if c.State != "falhando" || c.Total != 4 || c.Failing != 1 || c.Pending != 1 {
		t.Fatalf("checks: %+v", c)
	}
	if gs.Degradado != nil {
		t.Fatalf("degradado: %s", *gs.Degradado)
	}
}

func TestParsePRTabela(t *testing.T) {
	cases := []struct {
		name, json, state, checks string
	}{
		{"mergeado sem checks", `{"number":1,"state":"MERGED","statusCheckRollup":[]}`, "mergeado", "nenhum"},
		{"fechado", `{"number":1,"state":"CLOSED","statusCheckRollup":[]}`, "fechado", "nenhum"},
		{"tudo ok", `{"number":1,"state":"OPEN","statusCheckRollup":[{"__typename":"CheckRun","status":"COMPLETED","conclusion":"SUCCESS"},{"__typename":"CheckRun","status":"COMPLETED","conclusion":"SKIPPED"}]}`, "aberto", "ok"},
		{"pendente", `{"number":1,"state":"OPEN","statusCheckRollup":[{"__typename":"CheckRun","status":"QUEUED","conclusion":""}]}`, "aberto", "pendente"},
		{"contexto falhou", `{"number":1,"state":"OPEN","statusCheckRollup":[{"__typename":"StatusContext","state":"FAILURE"}]}`, "aberto", "falhando"},
		{"contexto pendente", `{"number":1,"state":"OPEN","statusCheckRollup":[{"__typename":"StatusContext","state":"PENDING"}]}`, "aberto", "pendente"},
		{"cancelado conta como falha", `{"number":1,"state":"OPEN","statusCheckRollup":[{"__typename":"CheckRun","status":"COMPLETED","conclusion":"CANCELLED"}]}`, "aberto", "falhando"},
	}
	for _, c := range cases {
		p, err := parsePR(c.json)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if p.State != c.state || p.Checks.State != c.checks {
			t.Errorf("%s: estado=%s checks=%s, quero %s/%s", c.name, p.State, p.Checks.State, c.state, c.checks)
		}
	}
	if _, err := parsePR("não é json"); err == nil {
		t.Error("JSON inválido deveria falhar")
	}
}

func branchRepo(t *testing.T) string {
	repo := newRepo(t)
	run(t, repo, "git", "switch", "-c", "feat/y")
	return repo
}

func TestInspectGHComErroViraDegradadoENaoErro(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		quero  string
		chamas int
	}{
		{"erro definitivo", gitRunErr("HTTP 404: Not Found", 1, errExit), "o gh falhou", 1},
		{"não autenticado", gitRunErr("To get started with GitHub CLI, please run:  gh auth login", 4, errExit), "gh auth login", 1},
		{"gh ausente", gitRunErr("", -1, &os.PathError{Op: "exec", Path: "gh", Err: errors.New("x")}), "gh falhou", 1},
		{"timeout com retry", gitRunErr("", -1, context.DeadlineExceeded), "demorou demais", 3},
		{"rede com retry", gitRunErr("could not resolve host: api.github.com", 1, errExit), "sem conexão", 3},
	}
	for _, c := range cases {
		repo := branchRepo(t)
		f := &fakeGH{gh: func(int, []string) (string, error) { return "", c.err }}
		gs, err := newSvc(f, newClock()).Inspect(context.Background(), repo, nil, true)
		if err != nil {
			t.Fatalf("%s: Inspect devolveu erro (deveria só degradar): %v", c.name, err)
		}
		if gs.Degradado == nil || !strings.Contains(*gs.Degradado, c.quero) {
			t.Errorf("%s: degradado = %v, quero conter %q", c.name, gs.Degradado, c.quero)
		}
		if gs.Branch != "feat/y" || gs.PR != nil {
			t.Errorf("%s: o estado local tinha que sobreviver: %+v", c.name, gs)
		}
		if got := f.ghCalls(); got != c.chamas {
			t.Errorf("%s: %d chamadas ao gh, quero %d", c.name, got, c.chamas)
		}
	}
}

func TestInspectRetryRecuperaDeFalhaTemporaria(t *testing.T) {
	repo := branchRepo(t)
	f := &fakeGH{gh: func(n int, _ []string) (string, error) {
		if n < 3 {
			return "", gitRunErr("", -1, context.DeadlineExceeded)
		}
		return prJSON("OPEN", "abc"), nil
	}}
	gs, err := newSvc(f, newClock()).Inspect(context.Background(), repo, nil, true)
	if err != nil || gs.Degradado != nil || gs.PR == nil || f.ghCalls() != 3 {
		t.Fatalf("gs=%+v err=%v chamadas=%d", gs, err, f.ghCalls())
	}
}

func TestInspectBackoffDobraEntreTentativas(t *testing.T) {
	repo := branchRepo(t)
	f := &fakeGH{gh: func(int, []string) (string, error) { return "", gitRunErr("", -1, context.DeadlineExceeded) }}
	var waits []time.Duration
	s := New(Options{Run: f, Backoff: 100 * time.Millisecond, Sleep: func(_ context.Context, d time.Duration) { waits = append(waits, d) }})
	if _, err := s.Inspect(context.Background(), repo, nil, true); err != nil {
		t.Fatal(err)
	}
	if len(waits) != 2 || waits[0] != 100*time.Millisecond || waits[1] != 200*time.Millisecond {
		t.Fatalf("esperas = %v, quero [100ms 200ms]", waits)
	}
}

func Test429PausaOGHSemNovasChamadas(t *testing.T) {
	repo := branchRepo(t)
	ck := newClock()
	f := &fakeGH{gh: func(int, []string) (string, error) {
		return "", gitRunErr("HTTP 429: API rate limit exceeded", 1, errExit)
	}}
	s := newSvc(f, ck)
	gs, _ := s.Inspect(context.Background(), repo, nil, true)
	if gs.Degradado == nil || !strings.Contains(*gs.Degradado, "limite de requisições") {
		t.Fatalf("degradado = %v", gs.Degradado)
	}
	if f.ghCalls() != 1 {
		t.Fatalf("429 não repete: %d chamadas", f.ghCalls())
	}
	// 31 s depois o cache venceu, mas o gh segue em pausa (60 s): nenhuma chamada nova
	ck.Add(31 * time.Second)
	gs, _ = s.Inspect(context.Background(), repo, nil, true)
	if f.ghCalls() != 1 || gs.Degradado == nil || !strings.Contains(*gs.Degradado, "nova consulta em") {
		t.Fatalf("chamadas=%d degradado=%v", f.ghCalls(), gs.Degradado)
	}
	// passada a pausa, volta a consultar
	ck.Add(40 * time.Second)
	f.gh = func(int, []string) (string, error) { return prJSON("OPEN", "abc"), nil }
	gs, _ = s.Inspect(context.Background(), repo, nil, true)
	if f.ghCalls() != 2 || gs.PR == nil || gs.Degradado != nil {
		t.Fatalf("chamadas=%d gs=%+v", f.ghCalls(), gs)
	}
}

func TestCacheEvitaRajadaDeGH(t *testing.T) {
	repo := branchRepo(t)
	ck := newClock()
	var mu sync.Mutex
	inside := 0
	f := &fakeGH{gh: func(int, []string) (string, error) {
		mu.Lock()
		inside++
		mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		return prJSON("OPEN", "abc"), nil
	}}
	s := newSvc(f, ck)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if gs, err := s.Inspect(context.Background(), repo, nil, true); err != nil || gs.PR == nil {
				t.Errorf("gs=%+v err=%v", gs, err)
			}
		}()
	}
	wg.Wait()
	if f.ghCalls() != 1 {
		t.Fatalf("12 leituras simultâneas viraram %d chamadas ao gh", f.ghCalls())
	}
	ck.Add(29 * time.Second)
	s.Inspect(context.Background(), repo, nil, true)
	if f.ghCalls() != 1 {
		t.Fatal("dentro dos 30 s não pode consultar de novo")
	}
	ck.Add(2 * time.Second)
	s.Inspect(context.Background(), repo, nil, true)
	if f.ghCalls() != 2 {
		t.Fatalf("passados 30 s deveria consultar de novo, chamadas=%d", f.ghCalls())
	}
}

func TestListaNaoDisparaGHMasUsaOCache(t *testing.T) {
	repo := branchRepo(t)
	f := &fakeGH{gh: func(int, []string) (string, error) { return prJSON("OPEN", "abc"), nil }}
	s := newSvc(f, newClock())
	gs, err := s.Inspect(context.Background(), repo, nil, false)
	if err != nil || gs.PR != nil || f.ghCalls() != 0 {
		t.Fatalf("lista chamou o gh: gs=%+v chamadas=%d", gs, f.ghCalls())
	}
	if _, err := s.Inspect(context.Background(), repo, nil, true); err != nil { // detalhe aquece o cache
		t.Fatal(err)
	}
	gs, _ = s.Inspect(context.Background(), repo, nil, false)
	if gs.PR == nil || gs.PR.Number != 42 || f.ghCalls() != 1 {
		t.Fatalf("a lista deveria usar o PR em cache: %+v chamadas=%d", gs.PR, f.ghCalls())
	}
}

func TestFalhaDoGHNaoApagaOUltimoPRBom(t *testing.T) {
	repo := branchRepo(t)
	ck := newClock()
	f := &fakeGH{gh: func(int, []string) (string, error) { return prJSON("OPEN", "abc"), nil }}
	s := newSvc(f, ck)
	s.Inspect(context.Background(), repo, nil, true)
	f.gh = func(int, []string) (string, error) { return "", gitRunErr("HTTP 500", 1, errExit) }
	ck.Add(31 * time.Second)
	gs, _ := s.Inspect(context.Background(), repo, nil, true)
	if gs.Degradado == nil {
		t.Fatal("deveria marcar degradado")
	}
	if gs.PR == nil || gs.PR.Number != 42 {
		t.Fatalf("o último PR bom tinha que continuar visível: %+v", gs.PR)
	}
}

func TestBranchPrincipalNaoConsultaPR(t *testing.T) {
	repo := newRepo(t)
	f := &fakeGH{gh: func(int, []string) (string, error) { return prJSON("OPEN", "abc"), nil }}
	gs, err := newSvc(f, newClock()).Inspect(context.Background(), repo, nil, true)
	if err != nil || gs.PR != nil || f.ghCalls() != 0 || gs.Branch != "main" {
		t.Fatalf("gs=%+v chamadas=%d", gs, f.ghCalls())
	}
}

func TestSemRemotoNaoConsultaPR(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	run(t, dir, "git", "init", "-b", "main")
	commitIn(t, dir, "a.txt")
	run(t, dir, "git", "switch", "-c", "feat/z")
	f := &fakeGH{gh: func(int, []string) (string, error) { return prJSON("OPEN", "abc"), nil }}
	gs, err := newSvc(f, newClock()).Inspect(context.Background(), dir, nil, true)
	if err != nil || gs.PR != nil || gs.Degradado != nil || f.ghCalls() != 0 {
		t.Fatalf("gs=%+v err=%v chamadas=%d", gs, err, f.ghCalls())
	}
}

func TestInspectAtrasDoOrigin(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()
	w, _ := semGH().CreateWorktree(ctx, repo, "atras")
	run(t, repo, "git", "push", "origin", "HEAD:refs/heads/main") // no-op
	commitIn(t, repo, "novo-no-main.txt")
	run(t, repo, "git", "push", "origin", "main")
	run(t, repo, "git", "fetch", "origin")
	run(t, w.Path, "git", "branch", "--set-upstream-to=origin/main")
	gs, err := newSvc(&fakeGH{}, newClock()).Inspect(ctx, w.Path, &w, true)
	if err != nil || gs.Behind != 1 || gs.Ahead != 0 {
		t.Fatalf("gs=%+v err=%v", gs, err)
	}
}

// Plano 184: o commit de merge do PR vem do gh (mergeCommit.oid) e só existe com o PR mergeado.
func TestParsePRLeOCommitDeMerge(t *testing.T) {
	p, err := parsePR(`{"number":3,"state":"MERGED","mergeCommit":{"oid":"a1b2c3d4"},"statusCheckRollup":[]}`)
	if err != nil || p.State != "mergeado" || p.MergeSHA != "a1b2c3d4" {
		t.Fatalf("mergeado = %+v, %v", p, err)
	}
	p, err = parsePR(`{"number":3,"state":"OPEN","mergeCommit":null,"statusCheckRollup":[]}`)
	if err != nil || p.MergeSHA != "" {
		t.Fatalf("aberto = %+v, %v", p, err)
	}
}
