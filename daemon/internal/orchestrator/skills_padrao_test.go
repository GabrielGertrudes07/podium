package orchestrator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Plano 44: a executora aberta por orquestradora nasce SEM skills (padrão do dono, 29/11); `skills: true` as liga
// (plano que lista skills). Lean continua true. Pega a volta do padrão antigo (skills ligadas quando omitido).
func TestCriarSessaoSkillsPadraoDesligadas(t *testing.T) {
	for _, c := range []struct {
		nome   string
		args   string
		skills any // valor esperado de body["skills"]; nil = campo ausente (ligadas)
	}{
		{"omitido", `{"titulo":"t","prompt":"p"}`, false},
		{"false explícito", `{"titulo":"t","prompt":"p","skills":false}`, false},
		{"true liga", `{"titulo":"t","prompt":"p","skills":true}`, nil},
	} {
		t.Run(c.nome, func(t *testing.T) {
			var corpo map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					w.Write([]byte(`{"agent":"claude","model":"m","effort":"low","folder":"/p"}`))
					return
				}
				_ = json.NewDecoder(r.Body).Decode(&corpo)
				w.WriteHeader(201)
				w.Write([]byte(`{"id":"f1","title":"t","status":"ativa"}`))
			}))
			defer srv.Close()
			m := &MCP{Cfg: Config{API: srv.URL, Token: "t", Parent: "mae"}, HTTP: srv.Client()}
			txt, err := m.call(context.Background(), "criar_sessao", json.RawMessage(c.args))
			if err != nil || !strings.Contains(txt, "id=f1") {
				t.Fatalf("criar_sessao = %q, %v", txt, err)
			}
			if got, tem := corpo["skills"]; c.skills == nil && tem || c.skills != nil && got != c.skills {
				t.Errorf("skills no corpo = %v (presente=%v), quer %v", got, tem, c.skills)
			}
			if corpo["lean"] != true {
				t.Errorf("lean no corpo = %v, quer true (padrão enxuto)", corpo["lean"])
			}
		})
	}
}
