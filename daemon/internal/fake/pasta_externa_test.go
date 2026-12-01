package fake

import (
	"encoding/json"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 99: o fake responde como o daemon real em pasta externa (aprovação do dono) e em worktree automático.
// O cabeçalho X-Fake-Scope=<orquestradora> simula o token de escopo (o fake só conhece o token do dono).
func TestFakePastaExternaEWorktreeAutomatico(t *testing.T) {
	ts, _ := newTestServer(t)
	var mae api.Session
	_ = json.Unmarshal(call(t, ts, "GET", "/v1/sessions/"+IDOrqA, testToken, nil, nil).body, &mae)
	escopo := map[string]string{"X-Fake-Scope": IDOrqA}
	req := func(folder string, f func(*api.CreateSessionRequest)) api.CreateSessionRequest {
		r := api.CreateSessionRequest{Title: "x", Area: api.AreaTrabalho, Agent: api.AgentClaude, Model: "m", Effort: api.EffortLow, Account: "principal", Folder: folder}
		if f != nil {
			f(&r)
		}
		return r
	}
	criar := func(r api.CreateSessionRequest) resp {
		return call(t, ts, "POST", "/v1/sessions", testToken, r, escopo)
	}
	// sem aprovação: 202 com o item pasta_externa, nada aberto; repetir devolve o mesmo item
	r1 := criar(req("/tmp/outro-repo", nil))
	if r1.status != 202 {
		t.Fatalf("pasta externa = %d %s, quer 202", r1.status, r1.body)
	}
	item := obj(t, r1)
	if item["kind"] != api.QueuePastaExterna || item["status"] != api.QueuePendente || item["command"] != "/tmp/outro-repo" {
		t.Fatalf("item = %v", item)
	}
	if r := criar(req("/tmp/outro-repo/", nil)); r.status != 202 || obj(t, r)["id"] != item["id"] {
		t.Fatalf("repetir = %d %s, quer o mesmo item", r.status, r.body)
	}
	if r := criar(req("relativo", nil)); r.status != 403 {
		t.Errorf("relativa = %d, quer 403", r.status)
	}
	// aprovado: abre e fica lembrado
	id, _ := item["id"].(string)
	if r := call(t, ts, "POST", "/v1/queue/"+id+"/decide", testToken, api.DecideRequest{Decision: api.DecisaoAprovar}, nil); r.status != 200 {
		t.Fatalf("decidir = %d %s", r.status, r.body)
	}
	var l api.ApprovedFolders
	_ = json.Unmarshal(call(t, ts, "GET", "/v1/approved-folders", testToken, nil, nil).body, &l)
	if len(l.Items) != 1 || l.Items[0].Root != "/tmp/outro-repo" || l.Items[0].SessionID != IDOrqA {
		t.Fatalf("aprovadas = %+v", l.Items)
	}
	if r := criar(req("/tmp/outro-repo/sub", nil)); r.status != 201 {
		t.Fatalf("depois de aprovar = %d %s, quer 201 (subpasta do repositório aprovado)", r.status, r.body)
	}
	// worktree automático: a 1ª executora já está na pasta, então a 2ª ganha worktree; worktree:false é respeitado
	if r := criar(req("/tmp/outro-repo/sub", nil)); r.status != 201 || obj(t, r)["folder"] == "/tmp/outro-repo/sub" {
		t.Fatalf("2ª na mesma pasta = %d %s, quer worktree automático", r.status, r.body)
	}
	if r := criar(req("/tmp/outro-repo/sub", func(c *api.CreateSessionRequest) { c.NoWorktree = true })); r.status != 201 || obj(t, r)["folder"] != "/tmp/outro-repo/sub" {
		t.Fatalf("no_worktree = %d %s, quer a pasta sem worktree", r.status, r.body)
	}
	// revogar: 204 e a próxima abertura volta a pedir; revogar de novo dá 404; relativo dá 400
	if r := call(t, ts, "DELETE", "/v1/approved-folders?path=/tmp/outro-repo", testToken, nil, nil); r.status != 204 {
		t.Fatalf("revogar = %d %s", r.status, r.body)
	}
	if r := call(t, ts, "DELETE", "/v1/approved-folders?path=/tmp/outro-repo", testToken, nil, nil); r.status != 404 {
		t.Errorf("revogar de novo = %d, quer 404", r.status)
	}
	if r := call(t, ts, "DELETE", "/v1/approved-folders?path=x", testToken, nil, nil); r.status != 400 {
		t.Errorf("revogar relativo = %d, quer 400", r.status)
	}
	if r := criar(req("/tmp/outro-repo", nil)); r.status != 202 {
		t.Errorf("depois de revogar = %d, quer 202 de novo", r.status)
	}
	// sem o cabeçalho de escopo (o dono), nada disso se aplica
	if r := call(t, ts, "POST", "/v1/sessions", testToken, req("/tmp/qualquer", nil), nil); r.status != 201 {
		t.Errorf("dono = %d %s, quer 201", r.status, r.body)
	}
}
