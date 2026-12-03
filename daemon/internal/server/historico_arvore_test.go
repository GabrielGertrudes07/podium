package server

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 160, defeito nomeado: o token de orquestradora lia o texto de TODAS as sessões na busca de conteúdo.
// Agora só vê a própria sessão e as executoras dela; o dono (token mestre) continua vendo tudo.
func TestBuscaConteudoDaOrquestradoraSoVeAPropriaArvore(t *testing.T) {
	o := setupOrq(t, "cat", 0)
	a := o.mk("pessoal", true, "")
	b := o.mk("pessoal", true, "")
	filhaA := o.mk("pessoal", false, a)
	filhaB := o.mk("pessoal", false, b)

	st2, err := store.Open(o.dir) // segunda conexão (WAL) só para semear o índice
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	for id, txt := range map[string]string{a: "zumbi da mae A", filhaA: "zumbi da filha A", b: "zumbi da mae B", filhaB: "zumbi da filha B"} {
		if err := st2.PutConteudo(context.Background(), id, store.ConteudoCursor{Path: "/" + id, Offset: 1, Ord: 1},
			[]store.ConteudoMsg{{Ord: 1, Role: "dono", UUID: "u" + id, Texto: txt}}, false); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(l api.SearchList) string {
		var s []string
		for _, h := range l.Items {
			s = append(s, h.SessionID)
		}
		return strings.Join(s, ",")
	}
	busca := func(token string, limit string) api.SearchList {
		code, body := o.do(token, "GET", "/v1/search?scope=conteudo&limit="+limit+"&q="+url.QueryEscape("zumbi"), "")
		if code != 200 {
			t.Fatalf("busca = %d %s", code, body)
		}
		var l api.SearchList
		_ = json.Unmarshal(body, &l)
		return l
	}
	tkA := o.sc.Issue(a)
	got := busca(tkA, "10")
	if len(got.Items) != 2 {
		t.Fatalf("HTTP: orquestradora A viu %q, quer só a mãe e a filha dela (%s,%s)", ids(got), a, filhaA)
	}
	for _, h := range got.Items {
		if h.SessionID != a && h.SessionID != filhaA {
			t.Errorf("HTTP: orquestradora A viu a sessão alheia %s", h.SessionID)
		}
	}
	// o filtro vale antes do LIMIT: com limite 2 a orquestradora ainda recebe as 2 dela
	if got := busca(tkA, "2"); len(got.Items) != 2 {
		t.Errorf("limite 2: A recebeu %q, quer as 2 da própria árvore", ids(got))
	}
	if got := busca(tok, "10"); len(got.Items) != 4 {
		t.Errorf("dono viu %q, quer as 4 sessões", ids(got))
	}
	// MCP
	c := o.mcp(a, 0)
	txt, isErr := c.call("buscar_historico", map[string]any{"q": "zumbi"})
	if isErr {
		t.Fatalf("buscar_historico erro: %s", txt)
	}
	for _, alheia := range []string{b, filhaB} {
		if strings.Contains(txt, alheia) {
			t.Errorf("MCP: A viu a sessão alheia %s: %s", alheia, txt)
		}
	}
	if !strings.Contains(txt, filhaA) || !strings.Contains(txt, a) {
		t.Errorf("MCP: A não viu a própria árvore: %s", txt)
	}
}
