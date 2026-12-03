package server

import (
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 153: POST /v1/sessions/{id}/ask pela API real (sem conversa gravada → 400; id desconhecido → 404; corpo inválido → 400).
func TestPerguntaLateralPelaAPI(t *testing.T) {
	o := setupOrqComTranscript(t, "cat", 0, func(x store.Session) string { return "" })
	mae := o.mk("pessoal", true, "")
	if code, raw := o.do(tok, "POST", "/v1/sessions/"+mae+"/ask", `{"pergunta":"oi"}`); code != 400 || !strings.Contains(string(raw), "conversa") {
		t.Fatalf("ask sem conversa = %d %s, quer 400", code, raw)
	}
	if code, _ := o.do(tok, "POST", "/v1/sessions/nao-existe/ask", `{"pergunta":"oi"}`); code != 404 {
		t.Fatalf("ask de sessão inexistente = %d, quer 404", code)
	}
	if code, _ := o.do(tok, "POST", "/v1/sessions/"+mae+"/ask", `{"pergunta":`); code != 400 {
		t.Fatalf("ask com corpo quebrado = %d, quer 400", code)
	}
}

// Plano 159: /ask é só do token mestre (como o /fork). Token de escopo, da própria sessão, de executora dela ou de
// outra árvore, recebe 403 e nunca chega ao handler (não lê a conversa nem gasta).
func TestPerguntaLateralTokenDeEscopoRecebe403(t *testing.T) {
	o := setupOrqComTranscript(t, "cat", 0, func(x store.Session) string { return "" })
	a, b := o.mk("pessoal", true, ""), o.mk("pessoal", true, "")
	fa := o.mk("pessoal", false, a)
	fb := o.mk("pessoal", false, b)
	tokA := o.sc.Issue(a)
	for _, alvo := range []string{a, fa, b, fb} {
		if code, raw := o.do(tokA, "POST", "/v1/sessions/"+alvo+"/ask", `{"pergunta":"oi"}`); code != 403 {
			t.Fatalf("ask com token de escopo em %s = %d %s, quer 403", alvo, code, raw)
		}
	}
	if code, _ := o.do(o.sc.Issue(fa), "POST", "/v1/sessions/"+fa+"/ask", `{"pergunta":"oi"}`); code != 403 {
		t.Fatalf("ask com token de executora = %d, quer 403", code)
	}
}
