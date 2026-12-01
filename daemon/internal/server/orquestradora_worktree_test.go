package server

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/git"
	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// setupOrqGit é o setupOrq com a fiação do plano 08 (Git e Worktrees) e um repositório real como pasta.
func setupOrqGit(t *testing.T) (*orq, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	ws, err := git.OpenStore(filepath.Join(dir, "mesa.db"))
	if err != nil {
		t.Fatal(err)
	}
	base, _ := filepath.EvalSymlinks(t.TempDir())
	repo := filepath.Join(base, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-m", "inicial")
	sc := orchestrator.NewScopes(0)
	m := session.New(st, session.Options{Launcher: shLauncher{"cat"}, PendingAfter: 200 * time.Millisecond,
		EnterDelay: 10 * time.Millisecond, StopGrace: time.Second, OnRevoke: sc.Revoke,
		CheckAccount: func(string, string) error { return nil },
		Git:          git.New(git.Options{Run: semPR{}}), Worktrees: ws})
	h := New(m, Options{Token: tok, Auth: func(next http.Handler) http.Handler { return orchestrator.Guard(tok, sc, m, next) }}).Handler()
	ts := httptest.NewServer(h)
	logs := &syncBuf{}
	old := log.Writer()
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(old); ts.Close(); m.Shutdown(); ws.Close(); st.Close() })
	return &orq{t: t, ts: ts, m: m, sc: sc, dir: dir, logs: logs}, repo
}

func idDaExecutora(t *testing.T, txt string) string {
	t.Helper()
	i := strings.Index(txt, "id=")
	if i < 0 {
		t.Fatalf("resposta sem id: %q", txt)
	}
	return strings.Fields(txt[i+3:])[0]
}

// Plano 04 + 08: a orquestradora pode pedir que a executora trabalhe num worktree próprio (isolado da pasta da mãe).
func TestCriarSessaoComWorktreeUsaAAPIDoPlano08(t *testing.T) {
	o, repo := setupOrqGit(t)
	code, b := o.do(tok, "POST", "/v1/sessions", o.body("pessoal", repo, true, ""))
	if code != 201 {
		t.Fatalf("mãe = %d %s", code, b)
	}
	var mae api.Session
	_ = json.Unmarshal(b, &mae)
	c := o.mcp(mae.ID, 0)

	txt, isErr := c.call("criar_sessao", map[string]any{"titulo": "isolada", "prompt": "faça X", "worktree": true})
	if isErr {
		t.Fatalf("criar_sessao com worktree: %s", txt)
	}
	filha := o.session(idDaExecutora(t, txt))
	want := filepath.Join(repo, ".claude", "worktrees", "isolada")
	if filha.Folder != want {
		t.Errorf("pasta da executora = %q, quer o worktree %q", filha.Folder, want)
	}
	if filha.Git == nil || filha.Git.Worktree == nil || filha.Git.Branch != "podium/isolada" {
		t.Errorf("git da executora = %+v, quer branch podium/isolada com worktree", filha.Git)
	}
	if filha.ParentID == nil || *filha.ParentID != mae.ID {
		t.Errorf("parent_id = %v, quer %s", filha.ParentID, mae.ID)
	}

	// o mesmo pedido sem worktree é outra executora (a chave de idempotência inclui o worktree), na pasta da mãe
	txt2, isErr := c.call("criar_sessao", map[string]any{"titulo": "isolada", "prompt": "faça X"})
	if isErr {
		t.Fatalf("criar_sessao sem worktree: %s", txt2)
	}
	sem := o.session(idDaExecutora(t, txt2))
	if sem.ID == filha.ID || sem.Folder != repo || (sem.Git != nil && sem.Git.Worktree != nil) {
		t.Errorf("sem worktree: id=%s folder=%q git=%+v, quer outra sessão na pasta %q sem worktree", sem.ID, sem.Folder, sem.Git, repo)
	}

	// retry da chamada com worktree devolve a mesma executora, sem criar outro worktree
	txt3, isErr := c.call("criar_sessao", map[string]any{"titulo": "isolada", "prompt": "faça X", "worktree": true})
	if isErr || idDaExecutora(t, txt3) != filha.ID {
		t.Errorf("retry = %q (erro=%v), quer a mesma executora %s", txt3, isErr, filha.ID)
	}
}
