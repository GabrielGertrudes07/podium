package orchestrator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 147: o token da orquestradora alcança só a busca de conteúdo; a busca global padrão e a executora continuam de fora.
func TestGuardBuscarHistorico(t *testing.T) {
	sc := NewScopes(time.Hour)
	orq := sc.Issue("orq")
	filha := sc.IssueFilha("filha")
	h := Guard("mestre", sc, irmasFake{}, okHandler())
	casos := []struct {
		nome, tok, method, path string
		quer                    int
	}{
		{"orquestradora busca conteúdo", orq, "GET", "/v1/search?scope=conteudo&q=cert", 200},
		{"busca global padrão segue do dono", orq, "GET", "/v1/search?q=cert", 403},
		{"executora não busca", filha, "GET", "/v1/search?scope=conteudo&q=cert", 403},
		{"só leitura", orq, "POST", "/v1/search?scope=conteudo", 403},
	}
	for _, c := range casos {
		if got := chamada(t, h, c.tok, c.method, c.path); got != c.quer {
			t.Errorf("%s: %s %s = %d, quer %d", c.nome, c.method, c.path, got, c.quer)
		}
	}
}

// Defeito nomeado: resposta grande da busca virava contexto sem teto na orquestradora (e o schema crescia a cada turno).
func TestBuscarHistoricoRespeitaOTetoDeBytesEFormatoCurto(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.String()
		var l api.SearchList
		for i := 0; i < 10; i++ {
			l.Items = append(l.Items, api.SearchHit{SessionID: "sess-" + strings.Repeat("x", 30), Title: strings.Repeat("título ", 30), Status: "encerrada",
				Role: "agente", MsgOrd: i + 1, Snippet: strings.Repeat("palavra «achado» ", 100)})
		}
		api.WriteJSON(w, 200, l)
	}))
	defer srv.Close()
	m := &MCP{Cfg: Config{API: srv.URL, Token: "pst_x", Parent: "orq", Role: ""}, HTTP: srv.Client(), Poll: 10 * time.Millisecond}
	out, err := m.call(context.Background(), "buscar_historico", json.RawMessage(`{"q":"achado raro","limite":10}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) > buscaTetoBytes+200 {
		t.Errorf("retorno com %d bytes, teto %d", len(out), buscaTetoBytes)
	}
	if !strings.Contains(out, "cortados pelo teto") || !strings.Contains(out, "msg 1 agente") {
		t.Errorf("retorno sem corte sinalizado ou sem a posição da mensagem: %.300s", out)
	}
	if !strings.Contains(gotPath, "scope=conteudo") || !strings.Contains(gotPath, "limit=10") || !strings.Contains(gotPath, "q=achado+raro") {
		t.Errorf("chamada ao daemon = %s", gotPath)
	}
	for _, ruim := range []string{`{"q":""}`, `{"q":"a","limite":11}`, `{"q":"a","limite":-1}`, `{"q":"a","x":1}`} {
		if _, err := m.call(context.Background(), "buscar_historico", json.RawMessage(ruim)); err == nil {
			t.Errorf("%s deveria falhar", ruim)
		}
	}
}

func TestBuscarHistoricoSoNaListaDaOrquestradora(t *testing.T) {
	d := novoFalsoDaemon(t, 0)
	nomes, _ := nomesListados(t, d.mcp(""))
	if !strings.Contains(strings.Join(nomes, ","), "buscar_historico") {
		t.Errorf("orquestradora sem buscar_historico: %v", nomes)
	}
	nomes, _ = nomesListados(t, d.mcp("filha"))
	if strings.Contains(strings.Join(nomes, ","), "buscar_historico") {
		t.Errorf("executora não deve ter buscar_historico: %v", nomes)
	}
}
