package server

// Plano 07 pela API HTTP: Histórico, busca, Renovar e linha do tempo.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

func (e *env) createTitled(title string, orch bool) api.Session {
	e.t.Helper()
	var r api.CreateSessionRequest
	_ = json.Unmarshal([]byte(e.body("")), &r)
	r.Title, r.Orchestrator = title, orch
	b, _ := json.Marshal(r)
	code, _, out := e.do("POST", "/v1/sessions", string(b))
	if code != 201 {
		e.t.Fatalf("criar = %d %s", code, out)
	}
	var s api.Session
	_ = json.Unmarshal(out, &s)
	return s
}

func (e *env) end(id string) {
	e.t.Helper()
	if code, _, b := e.do("DELETE", "/v1/sessions/"+id, ""); code != 204 && code != 200 {
		e.t.Fatalf("encerrar = %d %s", code, b)
	}
}

func TestHistoricoPelaAPIPaginaEValidaEntrada(t *testing.T) {
	e := setup(t, "cat")
	for i := 0; i < 5; i++ {
		e.end(e.createTitled("Rotina de câmeras", false).ID)
	}
	viva := e.createTitled("Ainda viva", false)

	code, _, b := e.do("GET", "/v1/history?limit=2", "")
	var h api.HistoryList
	_ = json.Unmarshal(b, &h)
	if code != 200 || len(h.Items) != 2 || h.NextCursor == nil {
		t.Fatalf("1ª página = %d %s", code, b)
	}
	vistos := map[string]bool{}
	cursor := ""
	for pag := 0; pag < 10; pag++ {
		code, _, b = e.do("GET", "/v1/history?limit=2&cursor="+url.QueryEscape(cursor), "")
		if code != 200 {
			t.Fatalf("página %d = %d %s", pag, code, b)
		}
		var l api.HistoryList
		_ = json.Unmarshal(b, &l)
		for _, it := range l.Items {
			if vistos[it.SessionID] || it.SessionID == viva.ID {
				t.Fatalf("repetida ou viva no histórico: %s", it.SessionID)
			}
			vistos[it.SessionID] = true
		}
		if l.NextCursor == nil {
			break
		}
		cursor = *l.NextCursor
	}
	if len(vistos) != 5 {
		t.Fatalf("o histórico trouxe %d sessões; queria 5", len(vistos))
	}
	for _, c := range []string{"limit=0", "limit=101", "limit=abc", "limit=-1", "cursor=lixo!", "cursor=" + url.QueryEscape("' OR 1=1 --")} {
		code, _, b := e.do("GET", "/v1/history?"+c, "")
		if code != 400 || errCode(b) != "invalid_request" {
			t.Errorf("history?%s = %d %s, queria 400 invalid_request", c, code, b)
		}
	}
}

// Defeito nomeado: o texto digitado na busca ia direto para o MATCH do FTS5 e quebrava (ou consultava coluna alheia).
func TestBuscaPelaAPIComEntradaHostil(t *testing.T) {
	e := setup(t, "cat")
	e.end(e.createTitled("Câmeras do galpão", false).ID)
	e.createTitled("Outra coisa", false)

	code, _, b := e.do("GET", "/v1/search?q="+url.QueryEscape("camera"), "")
	if code != 200 {
		t.Fatalf("busca simples = %d %s", code, b)
	}
	code, _, b = e.do("GET", "/v1/search?q="+url.QueryEscape("câmer"), "")
	var l api.SearchList
	_ = json.Unmarshal(b, &l)
	if code != 200 || len(l.Items) != 1 {
		t.Fatalf("prefixo = %d %s", code, b)
	}
	hostis := []string{
		"", "   ", `"`, `*`, `()`, `AND`, `OR`, `NOT`, `NEAR(`, `title:*`, `summary : x`, `-câmeras`,
		`"a" OR "b"`, `a AND (b`, `'; DROP TABLE session; --`, strings.Repeat("a ", 500), strings.Repeat("x", 5000),
		"\x00\x01", `{title}: câmeras`, `^câmeras`,
	}
	for _, q := range hostis {
		code, _, b := e.do("GET", "/v1/search?q="+url.QueryEscape(q), "")
		if code != 200 && code != 400 {
			t.Errorf("busca %q = %d %s; só 200 ou 400 são aceitáveis (nunca 500)", q, code, b)
		}
		if code == 400 && errCode(b) != "invalid_request" {
			t.Errorf("busca %q = 400 com código %q", q, errCode(b))
		}
	}
	// vazio e só símbolo são 400, com mensagem em português
	for _, q := range []string{"", "   ", `"*()`} {
		if code, _, b := e.do("GET", "/v1/search?q="+url.QueryEscape(q), ""); code != 400 {
			t.Errorf("busca %q = %d %s, queria 400", q, code, b)
		}
	}
	// as tabelas continuam lá depois do ataque
	if code, _, b := e.do("GET", "/v1/history", ""); code != 200 || !strings.Contains(string(b), "Câmeras") {
		t.Fatalf("a base foi afetada pela busca hostil: %d %s", code, b)
	}
	if code, _, _ := e.do("GET", "/v1/search?q=a&limit=51", ""); code != 400 {
		t.Errorf("limit 51 deveria ser 400, deu %d", code)
	}
}

func TestRenovarPelaAPIPreviewRenewEReplay(t *testing.T) {
	e := setup(t, "cat")
	velha := e.createTitled("Plano 07", false)

	code, _, b := e.do("POST", "/v1/sessions/"+velha.ID+"/renew/preview", "")
	var p api.PreviewResponse
	_ = json.Unmarshal(b, &p)
	if code != 200 || p.Summary == "" || p.Source != api.SummaryMechanical {
		t.Fatalf("preview = %d %s", code, b)
	}
	if all := e.listAll(); len(all) != 1 {
		t.Fatalf("o preview criou sessão: %d", len(all))
	}

	corpo := `{"summary":"Texto que o dono revisou."}`
	if code, _, b := e.do("POST", "/v1/sessions/"+velha.ID+"/renew", corpo); code != 400 || errCode(b) != "invalid_request" {
		t.Errorf("sem Idempotency-Key = %d %s", code, b)
	}
	code, hd, b := e.do("POST", "/v1/sessions/"+velha.ID+"/renew", corpo, "Idempotency-Key", "k-1")
	var nova api.Session
	_ = json.Unmarshal(b, &nova)
	if code != 201 || hd.Get("Idempotent-Replay") != "" || nova.RenewedFrom == nil || *nova.RenewedFrom != velha.ID {
		t.Fatalf("renew = %d %v %s", code, hd, b)
	}
	code, hd, b = e.do("POST", "/v1/sessions/"+velha.ID+"/renew", corpo, "Idempotency-Key", "k-1")
	var again api.Session
	_ = json.Unmarshal(b, &again)
	if code != 200 || hd.Get("Idempotent-Replay") != "true" || again.ID != nova.ID {
		t.Fatalf("replay = %d %v %s", code, hd, b)
	}
	if code, _, b := e.do("POST", "/v1/sessions/"+velha.ID+"/renew", `{"summary":"outro texto"}`, "Idempotency-Key", "k-1"); code != 409 || errCode(b) != "idempotency_conflict" {
		t.Errorf("mesma chave, outro corpo = %d %s", code, b)
	}
	if all := e.listAll(); len(all) != 2 {
		t.Fatalf("%d sessões, queria 2", len(all))
	}
	for _, ruim := range []string{`{"summary":""}`, `{"summary":"   "}`, `{}`, `{"summary":"x","extra":1}`, `nao-e-json`} {
		if code, _, b := e.do("POST", "/v1/sessions/"+velha.ID+"/renew", ruim, "Idempotency-Key", "k-ruim"); code != 400 {
			t.Errorf("corpo %q = %d %s, queria 400", ruim, code, b)
		}
	}
	if code, _, b := e.do("POST", "/v1/sessions/inexistente/renew/preview", ""); code != 404 || errCode(b) != "not_found" {
		t.Errorf("preview de inexistente = %d %s", code, b)
	}
	if code, _, b := e.do("POST", "/v1/sessions/inexistente/renew", corpo, "Idempotency-Key", "k-9"); code != 404 {
		t.Errorf("renew de inexistente = %d %s", code, b)
	}
}

func TestRenovarSessaoAtivaDa409SessionBusy(t *testing.T) {
	e := setup(t, "cat")
	var r api.CreateSessionRequest
	_ = json.Unmarshal([]byte(e.body("")), &r)
	r.Prompt = "trabalhe"
	b, _ := json.Marshal(r)
	code, _, out := e.do("POST", "/v1/sessions", string(b))
	if code != 201 {
		t.Fatal(code, out)
	}
	var s api.Session
	_ = json.Unmarshal(out, &s)
	for _, rota := range []struct{ path, body string }{{"/renew/preview", ""}, {"/renew", `{"summary":"x"}`}} {
		code, _, b := e.do("POST", "/v1/sessions/"+s.ID+rota.path, rota.body, "Idempotency-Key", "k")
		if code != http.StatusConflict || errCode(b) != "session_busy" {
			t.Errorf("%s com a sessão em turno = %d %s, queria 409 session_busy", rota.path, code, b)
		}
	}
}

func TestLinhaDoTempoPelaAPI(t *testing.T) {
	e := setup(t, "cat")
	comum := e.createTitled("Comum", false)
	if code, _, b := e.do("GET", "/v1/sessions/"+comum.ID+"/timeline", ""); code != 404 {
		t.Errorf("timeline de sessão comum = %d %s", code, b)
	}
	orq := e.createTitled("Orquestradora", true)
	code, _, b := e.do("GET", "/v1/sessions/"+orq.ID+"/timeline?limit=1", "")
	var l api.TimelineList
	_ = json.Unmarshal(b, &l)
	if code != 200 || len(l.Items) != 1 || l.Items[0].Type != "created" {
		t.Fatalf("timeline = %d %s", code, b)
	}
	for _, c := range []string{"limit=0", "limit=201", "cursor=lixo!"} {
		if code, _, b := e.do("GET", "/v1/sessions/"+orq.ID+"/timeline?"+c, ""); code != 400 {
			t.Errorf("timeline?%s = %d %s, queria 400", c, code, b)
		}
	}
}

func TestRotasNovasExigemToken(t *testing.T) {
	e := setup(t, "cat")
	for _, r := range [][2]string{{"GET", "/v1/history"}, {"GET", "/v1/search?q=a"}, {"POST", "/v1/sessions/x/renew/preview"},
		{"POST", "/v1/sessions/x/renew"}, {"GET", "/v1/sessions/x/timeline"}} {
		req, _ := http.NewRequest(r[0], e.ts.URL+r[1], nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Errorf("%s %s sem token = %d, queria 401", r[0], r[1], resp.StatusCode)
		}
	}
}

func (e *env) listAll() []api.Session {
	e.t.Helper()
	all, err := e.m.List(context.Background(), session.Filter{})
	if err != nil {
		e.t.Fatal(err)
	}
	return all
}

// Plano 07, trava do README: a orquestradora NÃO abre sessão nova sozinha. O MCP dela e o pacote
// orchestrator não podem ganhar ferramenta nem rota de renovar. O teste varre o código (a ferramenta
// não pode existir) e lista as ferramentas que o MCP realmente anuncia.
func TestOrquestradoraNaoTemFerramentaDeRenovar(t *testing.T) {
	re := regexp.MustCompile(`(?i)renew|renovar|renovad|renovação`)
	entries, err := os.ReadDir("../orchestrator")
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range entries {
		n := en.Name()
		if en.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(filepath.Join("../orchestrator", n))
		for i, ln := range strings.Split(string(b), "\n") {
			if re.MatchString(ln) {
				t.Errorf("orchestrator/%s:%d fala de renovar: %s", n, i+1, strings.TrimSpace(ln))
			}
		}
	}
	o := setupOrq(t, "cat", 0)
	mae := o.mk("pessoal", true, "")
	c := o.mcp(mae, 0)
	res := c.rpc("tools/list", map[string]any{})
	raw, _ := json.Marshal(res)
	if re.Match(raw) {
		t.Fatalf("o MCP da orquestradora anuncia algo de renovar: %s", raw)
	}
	if !strings.Contains(string(raw), "tools") {
		t.Fatalf("tools/list não devolveu a lista (o teste não provaria nada): %s", raw)
	}
}

// Plano 147: GET /v1/search?scope=conteudo devolve sessão, trecho e a posição da mensagem; scope desconhecido é 400.
func TestBuscaConteudoPelaAPIDevolveSessaoTrechoEMensagem(t *testing.T) {
	e := setup(t, "cat")
	x := e.createTitled("Conversa do certificado", false)
	st2, err := store.Open(e.dir) // segunda conexão (WAL) só para semear o índice, como faria o indexador
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if err := st2.PutConteudo(context.Background(), x.ID, store.ConteudoCursor{Path: "/x", Offset: 9, Ord: 2}, []store.ConteudoMsg{
		{Ord: 1, Role: "dono", UUID: "u1", Texto: "troque o certificado wildcard"},
		{Ord: 2, Role: "agente", UUID: "u2", Texto: "certificado trocado"},
	}, false); err != nil {
		t.Fatal(err)
	}
	code, _, b := e.do("GET", "/v1/search?scope=conteudo&q="+url.QueryEscape("wildcard"), "")
	var l api.SearchList
	_ = json.Unmarshal(b, &l)
	if code != 200 || len(l.Items) != 1 {
		t.Fatalf("scope=conteudo = %d %s", code, b)
	}
	h := l.Items[0]
	if h.SessionID != x.ID || h.MsgOrd != 1 || h.MsgID != "u1" || h.Role != "dono" || !strings.Contains(h.Snippet, "«wildcard»") {
		t.Errorf("hit = %+v", h)
	}
	// o scope padrão continua buscando só título/resumo/pedido: o texto da conversa não aparece nele
	code, _, b = e.do("GET", "/v1/search?q="+url.QueryEscape("wildcard"), "")
	_ = json.Unmarshal(b, &l)
	if code != 200 || len(l.Items) != 0 {
		t.Errorf("busca padrão achou conteúdo da conversa: %d %s", code, b)
	}
	for _, q := range []string{"scope=tudo&q=a", "scope=conteudo&q=", "scope=conteudo&q=" + url.QueryEscape(`"*()`)} {
		if code, _, b := e.do("GET", "/v1/search?"+q, ""); code != 400 || errCode(b) != "invalid_request" {
			t.Errorf("search?%s = %d %s, queria 400 invalid_request", q, code, b)
		}
	}
}
