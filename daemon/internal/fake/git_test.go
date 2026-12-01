package fake

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

func getFrom(t *testing.T, ts *httptest.Server, id string) api.Session {
	t.Helper()
	r := call(t, ts, "GET", "/v1/sessions/"+id, testToken, nil, nil)
	var s api.Session
	if r.status != 200 || json.Unmarshal(r.body, &s) != nil {
		t.Fatalf("GET %s = %d %s", id, r.status, r.body)
	}
	return s
}

func TestFakeTemSessoesEmWorktreeSujaComPRDegradadaESemGit(t *testing.T) {
	ts, _ := newTestServer(t)
	get := func(id string) api.Session { return getFrom(t, ts, id) }

	if g := get(IDKidA1).Git; g == nil || g.Worktree == nil || g.Dirty != 3 || g.Worktree.Removable || len(g.Worktree.Blockers) < 2 {
		t.Fatalf("worktree sujo: %+v", g)
	}
	if g := get(IDKidA2).Git; g == nil || g.PR == nil || g.PR.Number != 812 || g.PR.State != api.PRAberto || g.PR.Checks.State != api.ChecksOK {
		t.Fatalf("PR aberto: %+v", g)
	}
	if g := get(IDKidA3).Git; g == nil || g.PR == nil || g.PR.Checks.State != api.ChecksFalhando || g.PR.Checks.Failing != 2 {
		t.Fatalf("checks falhando: %+v", g)
	}
	if g := get(IDKidA4).Git; g == nil || g.Worktree == nil || !g.Worktree.Removable || len(g.Worktree.Blockers) != 0 {
		t.Fatalf("worktree removível: %+v", g)
	}
	if g := get(IDKidB1).Git; g == nil || g.Degradado == nil || g.Branch == "" {
		t.Fatalf("degradado: %+v", g)
	}
	if g := get(IDSolo2).Git; g != nil {
		t.Fatalf("pasta fora de git devia vir null: %+v", g)
	}
}

func TestFakeRemoverWorktreeSegueAsRegrasDoDaemon(t *testing.T) {
	ts, _ := newTestServer(t)
	path := func(id string) string { return "/v1/sessions/" + id + "/worktree/remove" }
	confirm := api.WorktreeRemoveRequest{Confirm: true}

	if r := call(t, ts, "POST", path(IDKidA4), testToken, api.WorktreeRemoveRequest{}, nil); r.status != 400 {
		t.Fatalf("sem confirm = %d", r.status)
	}
	// sessão ativa e suja: 409 com o motivo
	r := call(t, ts, "POST", path(IDKidA1), testToken, confirm, nil)
	if r.status != 409 || !strings.Contains(string(r.body), api.CodeWorktreeBlocked) || !strings.Contains(string(r.body), "3 arquivo") {
		t.Fatalf("suja = %d %s", r.status, r.body)
	}
	// PR aberto: 409
	if r := call(t, ts, "POST", path(IDKidA2), testToken, confirm, nil); r.status != 409 {
		t.Fatalf("PR aberto = %d", r.status)
	}
	// sessão sem worktree e inexistente
	if r := call(t, ts, "POST", path(IDSolo2), testToken, confirm, nil); r.status != 404 {
		t.Fatalf("sem worktree = %d", r.status)
	}
	if r := call(t, ts, "POST", path("nao-existe"), testToken, confirm, nil); r.status != 404 {
		t.Fatalf("inexistente = %d", r.status)
	}
	// encerrada + limpa + mergeada: remove; repetir é already
	r = call(t, ts, "POST", path(IDKidA4), testToken, confirm, nil)
	var out api.WorktreeRemoved
	json.Unmarshal(r.body, &out)
	if r.status != 200 || !out.Removed || out.Already || !strings.Contains(out.Path, "/.claude/worktrees/") {
		t.Fatalf("remover = %d %s", r.status, r.body)
	}
	r = call(t, ts, "POST", path(IDKidA4), testToken, confirm, nil)
	json.Unmarshal(r.body, &out)
	if r.status != 200 || !out.Already || out.Removed {
		t.Fatalf("repetir = %d %s", r.status, r.body)
	}
	if g := getFrom(t, ts, IDKidA4).Git; g != nil {
		t.Fatalf("depois de removido o git devia ser null: %+v", g)
	}
}

func TestFakeWorktreeLiberaAoEncerrarEBloqueiaForaDeRepositorio(t *testing.T) {
	ts, _ := newTestServer(t)
	mk := func(folder string) resp {
		return call(t, ts, "POST", "/v1/sessions", testToken, api.CreateSessionRequest{Title: "Minha Tarefa", Area: api.AreaPessoal,
			Agent: api.AgentClaude, Model: "m", Effort: api.EffortLow, Account: "principal", Folder: folder, Worktree: true}, nil)
	}
	r := mk("/Users/voce/projetos/podium")
	var s api.Session
	json.Unmarshal(r.body, &s)
	if r.status != 201 || s.Folder != "/Users/voce/projetos/podium/.claude/worktrees/minha-tarefa" ||
		s.Git == nil || s.Git.Branch != "podium/minha-tarefa" || s.Git.Worktree.Removable {
		t.Fatalf("criar = %d %s", r.status, r.body)
	}
	if r := call(t, ts, "DELETE", "/v1/sessions/"+s.ID, testToken, nil, nil); r.status != 204 {
		t.Fatalf("encerrar = %d", r.status)
	}
	if g := getFrom(t, ts, s.ID).Git; g == nil || !g.Worktree.Removable {
		t.Fatalf("encerrada e limpa devia ser removível: %+v", g)
	}
	if r := mk("/Users/voce/projetos/sem-repo"); r.status != 400 || !strings.Contains(string(r.body), "repositório git") {
		t.Fatalf("fora de repositório = %d %s", r.status, r.body)
	}
}
