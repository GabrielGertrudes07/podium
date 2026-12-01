package session

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/git"
)

// ghFalso: git de verdade, gh sempre "sem PR" (nenhum teste usa rede nem o gh real).
type ghFalso struct{ real git.ExecRunner }

func (g ghFalso) Run(ctx context.Context, dir, name string, args ...string) (string, error) {
	if name == "gh" {
		return "", &git.RunError{Name: "gh", Args: args, Stderr: "no pull requests found", Code: 1, Err: errors.New("exit 1")}
	}
	return g.real.Run(ctx, dir, name, args...)
}

func sh(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func novoRepo(t *testing.T) string {
	t.Helper()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	repo := filepath.Join(base, "repo")
	if err := os.MkdirAll(filepath.Join(repo, "sub", "pasta"), 0o755); err != nil {
		t.Fatal(err)
	}
	sh(t, repo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "sub", "pasta", "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sh(t, repo, "add", ".")
	sh(t, repo, "commit", "-m", "inicial")
	return repo
}

// mgrGit liga git+worktrees a um Manager de teste (o banco dos worktrees é o mesmo mesa.db da sessão).
func mgrGit(t *testing.T, script string) (*Manager, *fakeLauncher, string) {
	t.Helper()
	m, fl, _, dir := newMgr(t, script, nil)
	ws, err := git.OpenStore(filepath.Join(dir, "mesa.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Close() })
	m.opt.Git = git.New(git.Options{Run: ghFalso{}})
	m.opt.Worktrees = ws
	return m, fl, novoRepo(t)
}

func comWorktree(folder, title string) api.CreateSessionRequest {
	r := req(folder)
	r.Title = title
	r.Worktree = true
	return r
}

func TestCriarComWorktreeAbreASessaoNoWorktreeEPermiteRemoverDepoisDeEncerrar(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, repo := mgrGit(t, "cat")
	s, _, err := m.Create(ctx, comWorktree(repo, "Tarefa Um"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	wantDir := filepath.Join(repo, ".claude", "worktrees", "tarefa-um")
	if s.Folder != wantDir || fl.last().Session.Folder != wantDir {
		t.Fatalf("a sessão devia abrir no worktree: folder=%q launcher=%q", s.Folder, fl.last().Session.Folder)
	}
	got, err := m.Get(ctx, s.ID)
	if err != nil || got.Git == nil || got.Git.Worktree == nil || got.Git.Branch != "podium/tarefa-um" {
		t.Fatalf("Get sem estado de git: %+v %v", got.Git, err)
	}

	// confirmação obrigatória; sessão ativa não deixa remover
	if _, err := m.RemoveWorktree(ctx, s.ID, false); err == nil || !strings.Contains(err.Error(), "confirm") {
		t.Fatalf("sem confirm: %v", err)
	}
	var nr *git.NotRemovableError
	if _, err := m.RemoveWorktree(ctx, s.ID, true); !errors.As(err, &nr) || !strings.Contains(err.Error(), "ativa") {
		t.Fatalf("sessão ativa: %v", err)
	}
	if _, err := os.Stat(wantDir); err != nil {
		t.Fatal("removeu o worktree de sessão ativa")
	}

	if err := m.End(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	res, err := m.RemoveWorktree(ctx, s.ID, true)
	if err != nil || !res.Removed || res.Already || res.Path != wantDir || res.Branch != "podium/tarefa-um" {
		t.Fatalf("remoção: %+v %v", res, err)
	}
	if _, err := os.Stat(wantDir); err == nil {
		t.Fatal("a pasta continua")
	}
	again, err := m.RemoveWorktree(ctx, s.ID, true)
	if err != nil || !again.Already || again.Removed {
		t.Fatalf("repetir: %+v %v", again, err)
	}
	// depois de removida, a sessão continua listável e sem git
	items, err := m.List(ctx, Filter{All: true})
	if err != nil || len(items) != 1 || items[0].Git != nil {
		t.Fatalf("lista: %+v %v", items, err)
	}
}

func TestWorktreeComTrabalhoNaoSaiMesmoEncerrada(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, repo := mgrGit(t, "cat")
	s, _, err := m.Create(ctx, comWorktree(repo, "suja"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Folder, "meu.txt"), []byte("trabalho"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = m.End(ctx, s.ID)
	var nr *git.NotRemovableError
	if _, err := m.RemoveWorktree(ctx, s.ID, true); !errors.As(err, &nr) {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(s.Folder, "meu.txt")); string(b) != "trabalho" {
		t.Fatal("perdeu o trabalho")
	}
	g, _ := m.Get(ctx, s.ID)
	if g.Git == nil || g.Git.Dirty != 1 || g.Git.Worktree == nil || g.Git.Worktree.Removable {
		t.Fatalf("estado: %+v", g.Git)
	}
}

func TestWorktreeForaDeRepositorioDa400ENaoCriaSessao(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _ := mgrGit(t, "cat")
	fora, _ := filepath.EvalSymlinks(t.TempDir())
	_, _, err := m.Create(ctx, comWorktree(fora, "x"), "", "")
	var inv *InvalidError
	if !errors.As(err, &inv) || !strings.Contains(inv.Msg, "repositório git") {
		t.Fatalf("err = %v", err)
	}
	if items, _ := m.List(ctx, Filter{All: true}); len(items) != 0 {
		t.Fatal("criou sessão mesmo com 400")
	}
	if _, err := os.Stat(filepath.Join(fora, ".claude")); err == nil {
		t.Fatal("criou .claude fora de repositório")
	}
}

func TestSemWorktreeNaoCriaNada(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, repo := mgrGit(t, "cat")
	s, _, err := m.Create(ctx, req(repo), "", "")
	if err != nil || s.Folder != repo {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".claude")); err == nil {
		t.Fatal("criou worktree sem ser pedido")
	}
	if _, err := m.RemoveWorktree(ctx, s.ID, true); !errors.Is(err, ErrNoWorktree) {
		t.Fatalf("remover sem worktree: %v", err)
	}
	if _, err := m.RemoveWorktree(ctx, "nao-existe", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("sessão inexistente: %v", err)
	}
}

func TestWorktreeMantemASubpastaPedida(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, repo := mgrGit(t, "cat")
	s, _, err := m.Create(ctx, comWorktree(filepath.Join(repo, "sub", "pasta"), "sub"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(repo, ".claude", "worktrees", "sub", "sub", "pasta"); s.Folder != want {
		t.Fatalf("folder = %q, quero %q", s.Folder, want)
	}
}

func TestIdempotenciaComWorktreeNaoDeixaWorktreeSobrando(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, repo := mgrGit(t, "cat")
	a, _, err := m.Create(ctx, comWorktree(repo, "idem"), "k1", "h")
	if err != nil {
		t.Fatal(err)
	}
	b, existed, err := m.Create(ctx, comWorktree(repo, "idem"), "k1", "h")
	if err != nil || !existed || b.ID != a.ID || b.Folder != a.Folder {
		t.Fatalf("repetição: %+v %v %v", b, existed, err)
	}
	ents, _ := os.ReadDir(filepath.Join(repo, ".claude", "worktrees"))
	if len(ents) != 1 || len(fl.specs) != 1 {
		t.Fatalf("worktrees=%d processos=%d: a repetição deixou lixo", len(ents), len(fl.specs))
	}
	if out := sh(t, repo, "branch", "--list", "podium/*"); strings.Count(out, "podium/") != 1 {
		t.Fatalf("branches sobrando:\n%s", out)
	}
}

func TestFalhaAoIniciarComWorktreeDesfazOWorktree(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, repo := mgrGit(t, "cat")
	m.opt.Launcher = failLauncher{}
	if _, _, err := m.Create(ctx, comWorktree(repo, "quebra"), "", ""); err == nil {
		t.Fatal("deveria falhar")
	}
	if _, err := os.Stat(filepath.Join(repo, ".claude", "worktrees", "quebra")); err == nil {
		t.Fatal("sobrou a pasta")
	}
	if out := sh(t, repo, "branch", "--list", "podium/*"); out != "" {
		t.Fatalf("sobrou branch: %s", out)
	}
	if ws, _ := m.opt.Worktrees.Active(ctx); len(ws) != 0 {
		t.Fatalf("registro ativo sobrou: %v", ws)
	}
}

func TestDuasCriacoesSimultaneasComOMesmoTituloNaoColidem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, repo := mgrGit(t, "cat")
	var wg sync.WaitGroup
	out := make([]api.Session, 4)
	errs := make([]error, 4)
	for i := range out {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			out[i], _, errs[i] = m.Create(ctx, comWorktree(repo, "igual"), "", "")
		}(i)
	}
	wg.Wait()
	seen := map[string]bool{}
	for i := range out {
		if errs[i] != nil {
			t.Fatalf("criação %d: %v", i, errs[i])
		}
		if seen[out[i].Folder] {
			t.Fatalf("duas sessões no mesmo worktree: %s", out[i].Folder)
		}
		seen[out[i].Folder] = true
	}
}

func TestPastaForaDeGitFicaSemEstadoDeGit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _ := mgrGit(t, "cat")
	fora, _ := filepath.EvalSymlinks(t.TempDir())
	s, _, err := m.Create(ctx, req(fora), "", "")
	if err != nil {
		t.Fatal(err)
	}
	items, err := m.List(ctx, Filter{})
	if err != nil || len(items) != 1 || items[0].ID != s.ID || items[0].Git != nil {
		t.Fatalf("%+v %v", items, err)
	}
	if g, err := m.Get(ctx, s.ID); err != nil || g.Git != nil {
		t.Fatalf("%+v %v", g.Git, err)
	}
}

func TestWorktreeSemGitConfiguradoDa400(t *testing.T) {
	t.Parallel()
	m, _, _, dir := newMgr(t, "cat", nil)
	_, _, err := m.Create(context.Background(), comWorktree(dir, "x"), "", "")
	var inv *InvalidError
	if !errors.As(err, &inv) {
		t.Fatalf("err = %v", err)
	}
}
