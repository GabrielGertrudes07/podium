package orchestrator

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

type semParentesco struct{}

func (semParentesco) IsChildOf(context.Context, string, string) (bool, error) { return false, nil }

type pedidoEnv struct {
	srv    *httptest.Server
	svc    *queue.Service
	scopes *Scopes
	master string
	orqA   string // sessão orquestradora A
	orqB   string // sessão orquestradora B (outra)
	tokA   string
}

func novaSessao(t *testing.T, st *store.Store) string {
	t.Helper()
	id := api.NewUUIDv7()
	n := store.Now()
	if _, _, err := st.InsertSession(context.Background(), store.Session{ID: id, Title: "t", Area: "pessoal", Agent: "claude", Model: "m",
		Effort: "low", Account: "principal", Folder: "/tmp", Status: api.StatusAtiva, CreatedAt: n, UpdatedAt: n}, "", ""); err != nil {
		t.Fatal(err)
	}
	return id
}

func newPedidoEnv(t *testing.T) *pedidoEnv {
	t.Helper()
	st, err := store.Open(t.TempDir()) // nunca o mesa.db real
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := &pedidoEnv{master: "mestre-de-teste", scopes: NewScopes(time.Hour)}
	e.svc = queue.New(st.DB(), queue.Options{Timeout: time.Minute})
	e.orqA, e.orqB = novaSessao(t, st), novaSessao(t, st)
	e.tokA = e.scopes.Issue(e.orqA)
	mux := http.NewServeMux()
	queue.RegisterRoutes(mux, e.svc)
	queue.RegisterRequestRoutes(mux, e.svc, ScopeFrom)
	e.srv = httptest.NewServer(Guard(e.master, e.scopes, semParentesco{}, mux))
	t.Cleanup(e.srv.Close)
	return e
}

func (e *pedidoEnv) do(t *testing.T, tok, method, path, body string) (int, string) {
	t.Helper()
	r, _ := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func idDe(t *testing.T, body string) string {
	t.Helper()
	var it api.QueueItem
	if err := json.Unmarshal([]byte(body), &it); err != nil || it.ID == "" {
		t.Fatalf("resposta sem item: %s (%v)", body, err)
	}
	return it.ID
}

// O token de escopo pede em nome da PRÓPRIA sessão (o servidor força o dono), mas nunca decide a fila.
func TestPedidoOrquestradoraPedeMasNuncaDecide(t *testing.T) {
	e := newPedidoEnv(t)
	c, b := e.do(t, e.tokA, "POST", "/v1/queue/requests", `{"text":"posso abrir 10 executoras?"}`)
	if c != 201 || !strings.Contains(b, `"kind":"pedido_orquestradora"`) || !strings.Contains(b, e.orqA) {
		t.Fatalf("pedir = %d %s", c, b)
	}
	id := idDe(t, b)
	if c, _ := e.do(t, e.tokA, "POST", "/v1/queue/requests", `{"text":"posso abrir 10 executoras?"}`); c != 200 {
		t.Errorf("repetir o mesmo texto = %d, quer 200 (sem duplicar)", c)
	}
	// em nome de outra sessão: 403; o mesmo id da própria, aceito
	if c, _ := e.do(t, e.tokA, "POST", "/v1/queue/requests", `{"session_id":"`+e.orqB+`","text":"x"}`); c != 403 {
		t.Errorf("pedir por outra sessão = %d, quer 403", c)
	}
	if c, _ := e.do(t, e.tokA, "POST", "/v1/queue/requests", `{"session_id":"`+e.orqA+`","text":"outro"}`); c != 201 {
		t.Errorf("session_id próprio = %d, quer 201", c)
	}
	// nunca decide, nem lista a fila, nem muda o pedido
	for _, rota := range [][2]string{
		{"POST", "/v1/queue/" + id + "/decide"}, {"GET", "/v1/queue"}, {"GET", "/v1/queue?status=all"},
		{"DELETE", "/v1/queue/" + id}, {"GET", "/v1/queue/requests"}, {"POST", "/v1/queue/requests/x"},
	} {
		body := ""
		if rota[0] == "POST" {
			body = `{"decision":"aprovar"}`
		}
		if c, _ := e.do(t, e.tokA, rota[0], rota[1], body); c != 403 {
			t.Errorf("%s %s com escopo = %d, quer 403", rota[0], rota[1], c)
		}
	}
	if it, _ := e.svc.Get(context.Background(), id); it.Status != api.QueuePendente {
		t.Fatalf("o escopo mexeu no pedido: %+v", it)
	}
	// o dono (token mestre) decide, e a orquestradora vê o resultado
	if c, b := e.do(t, e.master, "POST", "/v1/queue/"+id+"/decide", `{"decision":"aprovar"}`); c != 200 || !strings.Contains(b, `"status":"aprovado"`) {
		t.Fatalf("dono aprova = %d %s", c, b)
	}
	if c, b := e.do(t, e.tokA, "GET", "/v1/queue/"+id, ""); c != 200 || !strings.Contains(b, `"status":"aprovado"`) {
		t.Errorf("GET do próprio pedido = %d %s", c, b)
	}
}

// Pedido alheio e aprovação de ferramenta não aparecem para o escopo: 404 igual a inexistente.
func TestPedidoEscopoNaoEnxergaItemAlheioNemAprovacao(t *testing.T) {
	e := newPedidoEnv(t)
	_, b := e.do(t, e.master, "POST", "/v1/queue/requests", `{"session_id":"`+e.orqB+`","text":"pedido da B"}`)
	alheio := idDe(t, b)
	ap, _, err := e.svc.Enqueue(context.Background(), e.orqA, queue.Classify("Bash", json.RawMessage(`{"command":"rm -rf /Users/x/dados"}`), "/tmp"))
	if err != nil {
		t.Fatal(err)
	}
	for nome, id := range map[string]string{"pedido de outra": alheio, "aprovação de ferramenta": ap.ID, "inexistente": "nao-existe"} {
		if c, _ := e.do(t, e.tokA, "GET", "/v1/queue/"+id, ""); c != 404 {
			t.Errorf("%s = %d, quer 404", nome, c)
		}
	}
	// sem token ou com token inventado: 401 (nunca cai no mestre)
	if c, _ := e.do(t, "pst_inventado", "POST", "/v1/queue/requests", `{"text":"x"}`); c != 401 {
		t.Errorf("token desconhecido = %d, quer 401", c)
	}
	// token mestre precisa informar a sessão
	if c, _ := e.do(t, e.master, "POST", "/v1/queue/requests", `{"text":"x"}`); c != 400 {
		t.Errorf("mestre sem session_id = %d, quer 400", c)
	}
	for nome, corpo := range map[string]string{"vazio": `{"text":"  "}`, "campo extra": `{"text":"a","risk":"alto"}`, "grande": `{"text":"` + strings.Repeat("a", queue.MaxPedidoBytes+1) + `"}`} {
		if c, _ := e.do(t, e.tokA, "POST", "/v1/queue/requests", corpo); c != 400 {
			t.Errorf("%s = %d, quer 400", nome, c)
		}
	}
}

func TestPedidoLimiteDevolve429(t *testing.T) {
	e := newPedidoEnv(t)
	for i := 0; i < queue.MaxPedidosPendentes; i++ {
		if c, b := e.do(t, e.tokA, "POST", "/v1/queue/requests", `{"text":"pedido `+string(rune('a'+i))+`"}`); c != 201 {
			t.Fatalf("pedido %d = %d %s", i, c, b)
		}
	}
	if c, b := e.do(t, e.tokA, "POST", "/v1/queue/requests", `{"text":"mais um"}`); c != 429 || !strings.Contains(b, "rate_limited") {
		t.Errorf("excedente = %d %s, quer 429 rate_limited", c, b)
	}
}

// Ferramenta MCP pedir_ao_dono: espera a resposta do dono e a devolve como texto; sem resposta no prazo
// não é erro (o pedido segue na fila); repetir o texto volta ao mesmo pedido.
func TestMCPPedirAoDono(t *testing.T) {
	e := newPedidoEnv(t)
	m := &MCP{Cfg: Config{API: e.srv.URL, Token: e.tokA, Parent: e.orqA}, HTTP: http.DefaultClient, Poll: 10 * time.Millisecond}

	achados := make(chan string, 1)
	go func() {
		for i := 0; i < 300; i++ {
			if it, _ := e.svc.List(context.Background(), nil); len(it) == 1 {
				if _, err := e.svc.Decide(context.Background(), it[0].ID, "negar"); err == nil {
					achados <- it[0].ID
				}
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	txt, err := m.call(context.Background(), "pedir_ao_dono", json.RawMessage(`{"texto":"posso abrir 10 executoras?","timeout_s":5}`))
	if err != nil || !strings.Contains(txt, "NEGOU") || !strings.Contains(txt, <-achados) {
		t.Fatalf("negado = %q %v", txt, err)
	}

	m.Poll = 5 * time.Millisecond
	txt, err = m.call(context.Background(), "pedir_ao_dono", json.RawMessage(`{"texto":"outro pedido","timeout_s":1}`))
	if err != nil || !strings.Contains(txt, "Ainda sem resposta") {
		t.Fatalf("sem resposta no prazo = %q %v", txt, err)
	}
	if it, _ := e.svc.List(context.Background(), nil); len(it) != 1 || it[0].Command != "outro pedido" {
		t.Errorf("o pedido sem resposta deve continuar na fila: %+v", it)
	}
	for nome, args := range map[string]string{"sem texto": `{}`, "prazo alto": `{"texto":"x","timeout_s":601}`, "campo extra": `{"texto":"x","risco":"alto"}`} {
		if _, err := m.call(context.Background(), "pedir_ao_dono", json.RawMessage(args)); err == nil {
			t.Errorf("%s: deveria dar erro", nome)
		}
	}
	var achouFerramenta bool
	for _, tl := range toolList {
		if tl["name"] == "pedir_ao_dono" {
			achouFerramenta = true
		}
	}
	if !achouFerramenta {
		t.Error("pedir_ao_dono não está na lista de ferramentas")
	}
}
