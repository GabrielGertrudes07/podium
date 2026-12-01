package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/git"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// semPR: git de verdade, gh sempre "sem PR" (sem rede).
type semPR struct{ real git.ExecRunner }

func (g semPR) Run(ctx context.Context, dir, name string, args ...string) (string, error) {
	if name == "gh" {
		return "", &git.RunError{Name: "gh", Args: args, Stderr: "no pull requests found", Code: 1, Err: errors.New("exit 1")}
	}
	return g.real.Run(ctx, dir, name, args...)
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func setupGit(t *testing.T) (*env, string) {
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
	m := session.New(st, session.Options{Launcher: shLauncher{"cat"}, PendingAfter: time.Second,
		EnterDelay: 10 * time.Millisecond, StopGrace: time.Second,
		Git: git.New(git.Options{Run: semPR{}}), Worktrees: ws})
	ts := httptest.NewServer(New(m, Options{Token: tok}).Handler())
	t.Cleanup(func() { ts.Close(); m.Shutdown(); ws.Close(); st.Close() })
	return &env{t: t, ts: ts, m: m, dir: dir}, repo
}

func TestWorktreePelaAPIDoCriarAoRemover(t *testing.T) {
	e, repo := setupGit(t)
	body, _ := json.Marshal(api.CreateSessionRequest{Title: "via api", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal", Folder: repo, Worktree: true})
	code, _, b := e.do("POST", "/v1/sessions", string(body))
	if code != 201 {
		t.Fatalf("create = %d %s", code, b)
	}
	var s api.Session
	json.Unmarshal(b, &s)
	want := filepath.Join(repo, ".claude", "worktrees", "via-api")
	if s.Folder != want {
		t.Fatalf("folder = %q", s.Folder)
	}

	code, _, b = e.do("GET", "/v1/sessions/"+s.ID, "")
	var got api.Session
	json.Unmarshal(b, &got)
	if code != 200 || got.Git == nil || got.Git.Branch != "podium/via-api" || got.Git.Worktree == nil {
		t.Fatalf("get = %d %s", code, b)
	}

	// sem confirm → 400; ativa → 409 worktree_not_removable
	if code, _, b = e.do("POST", "/v1/sessions/"+s.ID+"/worktree/remove", `{"confirm":false}`); code != 400 || errCode(b) != api.CodeInvalidRequest {
		t.Fatalf("sem confirm = %d %s", code, b)
	}
	if code, _, b = e.do("POST", "/v1/sessions/"+s.ID+"/worktree/remove", `{"confirm":true}`); code != 409 || errCode(b) != api.CodeWorktreeBlocked {
		t.Fatalf("ativa = %d %s", code, b)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatal("a pasta sumiu numa recusa")
	}

	if code, _, b = e.do("DELETE", "/v1/sessions/"+s.ID, ""); code != 204 {
		t.Fatalf("delete = %d %s", code, b)
	}
	code, _, b = e.do("POST", "/v1/sessions/"+s.ID+"/worktree/remove", `{"confirm":true}`)
	var rm api.WorktreeRemoved
	json.Unmarshal(b, &rm)
	if code != 200 || !rm.Removed || rm.Path != want {
		t.Fatalf("remover = %d %s", code, b)
	}
	if _, err := os.Stat(want); err == nil {
		t.Fatal("pasta continua")
	}
	code, _, b = e.do("POST", "/v1/sessions/"+s.ID+"/worktree/remove", `{"confirm":true}`)
	json.Unmarshal(b, &rm)
	if code != 200 || !rm.Already {
		t.Fatalf("repetir = %d %s", code, b)
	}
}

func TestWorktreeForaDeRepositorioPelaAPIDa400(t *testing.T) {
	e, _ := setupGit(t)
	fora, _ := filepath.EvalSymlinks(t.TempDir())
	body, _ := json.Marshal(api.CreateSessionRequest{Title: "x", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal", Folder: fora, Worktree: true})
	code, _, b := e.do("POST", "/v1/sessions", string(body))
	if code != 400 || errCode(b) != api.CodeInvalidRequest || !strings.Contains(string(b), "repositório git") {
		t.Fatalf("= %d %s", code, b)
	}
}

func TestRemoverWorktreeDeSessaoSemWorktreeEInexistente(t *testing.T) {
	e, _ := setupGit(t)
	s := e.create()
	if code, _, b := e.do("POST", "/v1/sessions/"+s.ID+"/worktree/remove", `{"confirm":true}`); code != 404 || errCode(b) != api.CodeNotFound {
		t.Fatalf("sem worktree = %d %s", code, b)
	}
	if code, _, b := e.do("POST", "/v1/sessions/nao-existe/worktree/remove", `{"confirm":true}`); code != 404 {
		t.Fatalf("inexistente = %d %s", code, b)
	}
}
