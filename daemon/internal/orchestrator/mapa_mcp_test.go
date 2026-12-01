package orchestrator

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Plano 91.8: o aviso do mapa chega ao texto do criar_sessao com o motivo parcial e a sugestão; falha da consulta não bloqueia.
func TestAvisoSobreposicaoMostraQuemTocaESugestao(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		w.Write([]byte(`{"files":["a.go"],"items":[{"file":"a.go","suggestion":"esperar o PR #7 (aviso, não bloqueia)","touchers":[{"kind":"pr","branch":"podium/x","pr":7},{"kind":"worktree","title":"plano 99","branch":"podium/p99"}]}],"partial":true,"reason":"gh indisponível"}`))
	}))
	defer srv.Close()
	m := &MCP{Cfg: Config{API: srv.URL, Token: "t", Parent: "mae"}, HTTP: srv.Client()}
	txt := m.avisoSobreposicao(context.Background(), "/x/01-plano.md", "")
	for _, quer := range []string{"a.go", "PR #7", "plano 99", "esperar o PR #7", "aviso parcial: gh indisponível"} {
		if !strings.Contains(txt, quer) {
			t.Errorf("aviso sem %q: %s", quer, txt)
		}
	}
	if !strings.Contains(query, "session=mae") || !strings.Contains(query, "plan=") {
		t.Errorf("consulta sem session/plan: %s", query)
	}
}

func TestAvisoSobreposicaoDaemonForaNaoBloqueia(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer srv.Close()
	m := &MCP{Cfg: Config{API: srv.URL, Token: "t", Parent: "mae"}, HTTP: srv.Client()}
	if txt := m.avisoSobreposicao(context.Background(), "/x/01-plano.md", ""); !strings.Contains(txt, "não consegui conferir") {
		t.Errorf("esperava aviso de falha, veio %q", txt)
	}
	if txt := m.avisoSobreposicao(context.Background(), "", ""); txt != "" {
		t.Errorf("sem plano não há aviso: %q", txt)
	}
}

func TestGuardOverlapsSoEmNomeDaPropriaSessao(t *testing.T) {
	sc := NewScopes(time.Hour)
	orq := sc.Issue("orq")
	filha := sc.IssueFilha("filha")
	h := Guard("mestre", sc, paiDeFilha{}, okHandler())
	for _, c := range []struct {
		nome, tok, path string
		quer            int
	}{
		{"orquestradora em nome próprio", orq, "/v1/overlaps?session=orq", 200},
		{"orquestradora em nome de outra", orq, "/v1/overlaps?session=outra", 403},
		{"sem session", orq, "/v1/overlaps", 403},
		{"executora não alcança", filha, "/v1/overlaps?session=filha", 403},
		{"mestre", "mestre", "/v1/overlaps?session=orq", 200},
	} {
		if got := chamada(t, h, c.tok, "GET", c.path); got != c.quer {
			t.Errorf("%s: %d, quer %d", c.nome, got, c.quer)
		}
	}
}
