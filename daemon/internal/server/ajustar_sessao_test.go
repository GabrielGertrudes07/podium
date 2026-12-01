package server

import (
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
)

func orqComCatalogo(t *testing.T) *orq {
	return setupOrqOpts(t, "cat", 0, nil, func(o *session.Options) {
		ok := func(m, a string) bool {
			return a == api.AgentClaude && (m == "claude-opus-5-5" || m == "claude-sonnet-5-5")
		}
		o.ModeloValido = ok
		o.ModelosDoAgente = func(string) []string { return []string{"claude-opus-5-5", "claude-sonnet-5-5"} }
	})
}

// Plano 103: o token de escopo só troca modelo/esforço da própria sessão e das executoras dela; sessão de outra árvore é 404
// (igual a inexistente, como o resto do Guard: não revela que existe) e nada nela muda.
func TestAjustarSessaoDeOutraArvoreNaoAlcancaENadaMuda(t *testing.T) {
	o := orqComCatalogo(t)
	mae := o.mk("pessoal", true, "")
	outraMae := o.mk("pessoal", true, "")
	alheia := o.mk("pessoal", false, outraMae)
	tk := o.sc.Issue(mae)
	antes := o.session(alheia)
	for _, id := range []string{alheia, outraMae, "nao-existe"} {
		code, b := o.do(tk, "PATCH", "/v1/sessions/"+id, `{"model":"claude-sonnet-5-5"}`)
		if code != 404 {
			t.Errorf("PATCH em %s = %d %s, quer 404", id, code, b)
		}
	}
	if got := o.session(alheia); got.Model != antes.Model || got.Effort != antes.Effort {
		t.Fatalf("a troca alheia mexeu na sessão: %+v", got)
	}
	// o token de executora não alcança o PATCH nem da própria sessão
	tf := o.sc.IssueFilha(alheia)
	if code, b := o.do(tf, "PATCH", "/v1/sessions/"+alheia, `{"model":"claude-sonnet-5-5"}`); code != 403 {
		t.Errorf("PATCH com token de executora = %d %s, quer 403", code, b)
	}
}

// Troca em executora parada (aqui, encerrada: só grava) pelo MCP diz "aplicado"; a própria orquestradora também alcança o PATCH.
func TestAjustarSessaoMCPAplicaNaFilhaEAlcancaASiMesma(t *testing.T) {
	o := orqComCatalogo(t)
	mae := o.mk("pessoal", true, "")
	filha := o.mk("pessoal", false, mae)
	o.do(tok, "DELETE", "/v1/sessions/"+filha, "")
	c := o.mcp(mae, 0)
	txt, isErr := c.call("ajustar_sessao", map[string]any{"id": filha, "modelo": "claude-sonnet-5-5"})
	if isErr || !strings.HasPrefix(txt, "aplicado") {
		t.Fatalf("ajustar_sessao = %q (erro=%v), quer 'aplicado'", txt, isErr)
	}
	if got := o.session(filha); got.Model != "claude-sonnet-5-5" {
		t.Fatalf("modelo = %s", got.Model)
	}
	// a própria sessão passa pelo Guard (a resposta é do daemon: terminal vivo não troca pela API, 400, e não 403/404)
	if code, b := o.do(o.sc.Issue(mae), "PATCH", "/v1/sessions/"+mae, `{"model":"claude-sonnet-5-5"}`); code == 403 || code == 404 {
		t.Errorf("PATCH na própria orquestradora = %d %s: o Guard devia deixar passar", code, b)
	}
}

// Modelo inválido: erro claro com a lista do catálogo do agente.
func TestAjustarSessaoModeloInvalidoDevolveALista(t *testing.T) {
	o := orqComCatalogo(t)
	mae := o.mk("pessoal", true, "")
	filha := o.mk("pessoal", false, mae)
	txt, isErr := o.mcp(mae, 0).call("ajustar_sessao", map[string]any{"id": filha, "modelo": "gpt-inventado"})
	if !isErr || !strings.Contains(txt, "claude-opus-5-5") || !strings.Contains(txt, "claude-sonnet-5-5") {
		t.Fatalf("modelo inválido = %q (erro=%v), quer erro com a lista", txt, isErr)
	}
}
