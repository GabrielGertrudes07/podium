package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// run roda um comando de verdade nos testes (preparo de repositório; nunca no código de produção).
func run(t *testing.T, dir string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// newRepo cria um repositório temporário real (sem rede) com um commit em main e um origin local (bare).
func newRepo(t *testing.T) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir()) // no macOS /var é link para /private/var
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "repo")
	origin := filepath.Join(base, "origin.git")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, base, "git", "init", "--bare", "-b", "main", origin)
	run(t, repo, "git", "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "git", "add", "a.txt")
	run(t, repo, "git", "commit", "-m", "inicial")
	run(t, repo, "git", "remote", "add", "origin", origin)
	run(t, repo, "git", "push", "origin", "main")
	run(t, repo, "git", "fetch", "origin")
	return repo
}

func commitIn(t *testing.T, dir, file string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(file+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "git", "add", file)
	run(t, dir, "git", "commit", "-m", "muda "+file)
	return run(t, dir, "git", "rev-parse", "HEAD")
}

func branchExists(t *testing.T, repo, branch string) bool {
	t.Helper()
	cmd := exec.Command("git", "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	cmd.Dir = repo
	return cmd.Run() == nil
}

// fakeGH é o gh falso na borda: git vai para o git real; gh vai para a função.
type fakeGH struct {
	mu    sync.Mutex
	calls int
	gh    func(call int, args []string) (string, error)
	real  ExecRunner
	// bloqueia/recusa comandos git (simula falha a meio)
	failGit func(args []string) error
	seen    [][]string
}

func (f *fakeGH) Run(ctx context.Context, dir, name string, args ...string) (string, error) {
	f.mu.Lock()
	f.seen = append(f.seen, append([]string{name}, args...))
	f.mu.Unlock()
	if name == "gh" {
		f.mu.Lock()
		f.calls++
		n := f.calls
		f.mu.Unlock()
		if f.gh == nil {
			return "", &RunError{Name: "gh", Args: args, Stderr: "no pull requests found for branch", Code: 1, Err: errExit}
		}
		return f.gh(n, args)
	}
	if f.failGit != nil {
		if err := f.failGit(args); err != nil {
			return "", err
		}
	}
	return f.real.Run(ctx, dir, name, args...)
}

func (f *fakeGH) ghCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type exitErr struct{}

func (exitErr) Error() string { return "exit status 1" }

var errExit error = exitErr{}

// svc monta um Service com tempo controlável e sem espera real.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newSvc(f Runner, ck *clock) *Service {
	return New(Options{Run: f, Now: ck.Now, Sleep: func(context.Context, time.Duration) {}, Backoff: time.Millisecond})
}

func newClock() *clock { return &clock{t: time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)} }

// semGH é um Service com git real e gh falso ("nenhum PR"): nenhum teste chega à rede nem ao gh de verdade.
func semGH() *Service { return newSvc(&fakeGH{}, newClock()) }
