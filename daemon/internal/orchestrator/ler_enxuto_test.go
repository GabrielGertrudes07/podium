package orchestrator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Plano 61: ler/ler_irma pedem 4096 bytes por padrão; completo=true pede 65536; bytes explícito vale; os dois juntos é erro.
func TestLerPedeOTamanhoCerto(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"status":"parada","text":"oi","truncated":false,"session_id":"x"}`))
	}))
	defer srv.Close()
	m := &MCP{Cfg: Config{API: srv.URL, Token: "t", Parent: "mae"}, HTTP: srv.Client()}
	casos := []struct{ nome, tool, args, quer string }{
		{"padrão", "ler", `{"id":"x"}`, "bytes=4096"},
		{"completo", "ler", `{"id":"x","completo":true}`, "bytes=65536"},
		{"explícito", "ler", `{"id":"x","bytes":1000}`, "bytes=1000"},
		{"irmã padrão", "ler_irma", `{"id":"x"}`, "bytes=4096"},
		{"irmã completo", "ler_irma", `{"id":"x","completo":true}`, "bytes=65536"},
		{"irmã explícito", "ler_irma", `{"id":"x","bytes":1000}`, "bytes=1000"},
	}
	for _, c := range casos {
		query = ""
		if _, err := m.call(context.Background(), c.tool, json.RawMessage(c.args)); err != nil {
			t.Fatalf("%s: %v", c.nome, err)
		}
		if !strings.Contains(query, c.quer) || strings.Contains(query, "bytes=16384") {
			t.Errorf("%s: query %q, esperava %q", c.nome, query, c.quer)
		}
	}
	for _, tool := range []string{"ler", "ler_irma"} {
		_, err := m.call(context.Background(), tool, json.RawMessage(`{"id":"x","completo":true,"bytes":1000}`))
		if err == nil || !strings.Contains(err.Error(), "completo") {
			t.Errorf("%s com completo+bytes: erro %v, queria erro claro", tool, err)
		}
	}
}

// Plano 61: a regra de saída enxuta chega aos dois prompts, dentro de 450 B; a frase dos testes só na executora.
func TestRegraSaidaEnxutaNosPrompts(t *testing.T) {
	if len(RegraSaidaEnxuta)+len(RegraTesteAfetado) > 450 {
		t.Errorf("regra com %d B, máximo 450", len(RegraSaidaEnxuta)+len(RegraTesteAfetado))
	}
	for nome, txt := range map[string]string{"orquestradora": Instrucoes, "executora": InstrucoesExecutora} {
		if !strings.Contains(txt, "rg -l") || !strings.Contains(txt, "ler.sh arq:ini-fim") {
			t.Errorf("%s sem a regra de saída enxuta", nome)
		}
	}
	if !strings.Contains(InstrucoesExecutora, "scripts/teste-afetado.sh") || strings.Contains(Instrucoes, "teste-afetado") {
		t.Error("a frase de teste afetado vai só na executora")
	}
}
