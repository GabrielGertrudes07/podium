package fake

import (
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 91.5: o fake aceita rotate de orquestradora (antes 400 "use Renovar"): a nova leva as executoras vivas e os esforços.
func TestFakeRotateDeOrquestradoraLevaFilhasEEsforcos(t *testing.T) {
	ts, srv := newTestServer(t)
	srv.mu.Lock()
	o := srv.st.session(IDOrqA)
	o.Status, o.ContextTokens = api.StatusParada, 200_000
	var vivas int
	for _, c := range srv.st.children(IDOrqA) {
		if c.Status != api.StatusEncerrada {
			vivas++
		}
	}
	srv.mu.Unlock()
	if vivas == 0 {
		t.Skip("a orquestradora de exemplo não tem executora viva")
	}
	r := call(t, ts, "POST", "/v1/sessions/"+IDOrqA+"/rotate", testToken, nil, nil)
	if r.status != 200 {
		t.Fatalf("rotate de orquestradora = %d %s", r.status, r.body)
	}
	b := obj(t, r)
	if b["old_id"] != IDOrqA || b["new_id"] == "" || b["new_id"] == IDOrqA {
		t.Fatalf("resultado = %v", b)
	}
	if mv, _ := b["moved_children"].([]any); len(mv) != vivas {
		t.Errorf("moved_children = %v, quer %d", b["moved_children"], vivas)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	nova := srv.st.session(b["new_id"].(string))
	if nova == nil || !nova.Orchestrator || nova.ParentID != nil {
		t.Fatalf("a nova devia ser orquestradora raiz: %+v", nova)
	}
	for _, c := range srv.st.children(IDOrqA) {
		if c.Status != api.StatusEncerrada {
			t.Errorf("a executora viva %s ficou na antiga", c.ID)
		}
	}
	for _, e := range srv.esforcos {
		if e.OrchestratorID == IDOrqA {
			t.Errorf("o esforço %s ficou na antiga", e.Slug)
		}
	}
}
