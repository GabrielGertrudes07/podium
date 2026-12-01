package fake

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

const testToken = "token-de-teste-123"

var uuidV7 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func newTestServer(t *testing.T) (*httptest.Server, *Server) {
	t.Helper()
	f := New(Options{Token: testToken, Version: "teste"})
	ts := httptest.NewServer(f.Handler())
	t.Cleanup(ts.Close)
	return ts, f
}

type resp struct {
	status int
	body   []byte
	header http.Header
}

func call(t *testing.T, ts *httptest.Server, method, path, token string, body any, hdr map[string]string) resp {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, ts.URL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return resp{r.StatusCode, b, r.Header}
}

func obj(t *testing.T, r resp) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.body, &m); err != nil {
		t.Fatalf("JSON inválido: %v\n%s", err, r.body)
	}
	return m
}

func requireKeys(t *testing.T, where string, m map[string]any, keys []string) {
	t.Helper()
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			t.Errorf("%s: falta o campo %q em %v", where, k, keysOf(m))
		}
	}
}

func keysOf(m map[string]any) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	return ks
}

var (
	sessionFields = []string{"id", "title", "subtitle", "area", "agent", "model", "effort", "account", "folder", "status", "orchestrator",
		"parent_id", "context_tokens", "cost_usd", "created_at", "updated_at", "ended_at"}
	queueFields   = []string{"id", "session_id", "kind", "command", "risk", "preview", "status", "reason", "created_at", "expires_at", "decided_at"}
	accountFields = []string{"id", "name", "provider", "window_5h", "window_7d", "quota_status", "updated_at", "login", "folder", "live_sessions"}
	effortFields  = []string{"id", "title", "slug", "orchestrator_id", "state", "version", "approvals", "sessions", "critico_ok", "budget_usd", "budget_before_usd", "spent_usd", "execution_usd", "over_budget", "created_at", "updated_at"}
	costRowFields = []string{"key", "label", "model", "agent", "session_id", "tokens_in", "tokens_out", "tokens_cache", "cost_usd"}
)

// Tabela do contrato, escrita à mão a partir de docs/API.md: rota, método, status e campos obrigatórios.
// "items" valida o primeiro elemento da lista `items`.
func TestContratoRotasFeliz(t *testing.T) {
	casos := []struct {
		nome, method, path string
		body               any
		status             int
		fields             []string // no objeto de topo
		items              []string // no primeiro elemento de "items"
	}{
		{"saúde", "GET", "/healthz", nil, 200, []string{"status", "version"}, nil},
		{"autocompletar pasta", "GET", "/v1/fs/complete?path=~", nil, 200, []string{"dir", "prefix", "items", "truncated", "valid", "resolved"}, nil},
		{"lista de sessões", "GET", "/v1/sessions", nil, 200, []string{"items"}, sessionFields},
		{"sessão", "GET", "/v1/sessions/" + IDOrqA, nil, 200, sessionFields, nil},
		{"sobreposição de arquivos (plano 91.8)", "GET", "/v1/overlaps?session=" + IDOrqA + "&files=daemon/internal/orchestrator/mcp.go", nil, 200, []string{"files", "items"}, []string{"file", "touchers", "suggestion"}},
		{"árvore", "GET", "/v1/sessions/" + IDOrqA + "/tree", nil, 200, []string{"session", "children"}, nil},
		{"contas", "GET", "/v1/accounts", nil, 200, []string{"items"}, accountFields},
		{"diagnóstico de setup (plano 56)", "GET", "/v1/setup", nil, 200, []string{"items", "essencial_ok"}, []string{"id", "titulo", "estado", "essencial", "mensagem"}},
		{"fila", "GET", "/v1/queue", nil, 200, []string{"items"}, queueFields},
		{"resumo de custo", "GET", "/v1/cost/summary", nil, 200, []string{"totals", "by_day", "by_model", "by_session", "by_account", "alerts", "tokens_series"}, nil},
		{"custo da sessão", "GET", "/v1/cost/sessions/" + IDOrqA, nil, 200, []string{"session_id", "total_usd", "by_model", "by_executor", "by_task"}, nil},
		{"histórico", "GET", "/v1/history", nil, 200, []string{"items", "next_cursor"},
			[]string{"session_id", "title", "area", "agent", "model", "account", "summary", "orchestrator", "context_tokens", "cost_usd", "ended_at"}},
		{"tela acesa", "GET", "/v1/awake/display", nil, 200, []string{"ligado", "rodando", "erro"}, nil},
		{"tela acesa liga", "PUT", "/v1/awake/display", api.AwakeDisplayRequest{Ligado: ptr(true)}, 200, []string{"ligado", "rodando", "erro"}, nil},
		{"orquestração automática", "GET", "/v1/auto-orchestration", nil, 200, []string{"modo"}, nil},
		{"orquestração automática muda", "PUT", "/v1/auto-orchestration", api.OrchestrationAutoRequest{Modo: api.OrchAutoPerguntar}, 200, []string{"modo"}, nil},
		{"pedidos salvos (plano 111)", "GET", "/v1/pedidos-salvos", nil, 200, []string{"pedidos"}, nil},
		{"status do daemon (plano 93)", "GET", "/v1/status", nil, 200, []string{"version", "restart_pending", "restart_blocked", "idle_minutes"}, nil},
		{"reinício sem versão nova (plano 93)", "POST", "/v1/daemon/restart", nil, 409, nil, nil},
		{"automações (plano 91.1)", "GET", "/v1/automations", nil, 200, []string{"preferencias"}, nil},
		{"automações muda", "PUT", "/v1/automations", api.AutomationsRequest{Preferencias: map[string]string{api.AutoRotacionar: api.AutoSempre}}, 200, []string{"preferencias"}, nil},
		{"retomada automática", "GET", "/v1/auto-resume", nil, 200, []string{"ligado"}, nil},
		{"retomada automática desliga", "PUT", "/v1/auto-resume", api.AutoResumeRequest{Ligado: ptr(false)}, 200, []string{"ligado"}, nil},
		{"modelos (plano 59A)", "GET", "/v1/models", nil, 200, []string{"prices_version", "models"}, nil},
		{"ajustes de consumo (plano 59A)", "GET", "/v1/consumo", nil, 200, []string{"budget_tolerance", "context_ceiling"}, nil},
		{"ajustes de consumo muda", "PUT", "/v1/consumo", api.ConsumoAjustesRequest{ContextCeiling: ptr(int64(200000))}, 200, []string{"budget_tolerance", "context_ceiling"}, nil},
		{"orçamento define (plano 59A)", "PUT", "/v1/sessions/" + IDSolo1 + "/budget", api.BudgetRequest{BudgetUSD: ptr(5.0)}, 200, []string{"session_id", "state", "budget_usd", "base_usd", "max_raise_usd", "used_usd", "pct"}, nil},
		{"orçamento lê", "GET", "/v1/sessions/" + IDSolo1 + "/budget", nil, 200, []string{"session_id", "state", "budget_usd", "base_usd", "max_raise_usd", "used_usd", "pct"}, nil},
		{"orçamento tira", "DELETE", "/v1/sessions/" + IDSolo1 + "/budget", nil, 200, []string{"session_id", "state", "budget_usd", "used_usd", "pct"}, nil},
		{"esforços (plano 59B)", "GET", "/v1/efforts", nil, 200, []string{"efforts"}, nil},
		{"esforço (plano 59B)", "GET", "/v1/efforts/" + IDEsforcoAprovar, nil, 200, effortFields, nil},
		{"rotação (plano 59A)", "GET", "/v1/sessions/" + IDSolo1 + "/rotation", nil, 200, []string{"session_id", "state", "context_tokens", "ceiling", "handover_path", "handover_exists", "handover_bytes", "handover_updated_at", "resume_prompt"}, nil},
		{"input", "POST", "/v1/sessions/" + IDSolo1 + "/input", api.InputRequest{Text: "oi"}, 202, []string{"accepted"}, nil},
		{"renomear", "POST", "/v1/sessions/" + IDSolo1 + "/rename", api.RenameRequest{Title: "Novo nome"}, 200, sessionFields, nil},
		{"decidir", "POST", "/v1/queue/" + IDQueueKidA3 + "/decide", api.DecideRequest{Decision: api.DecisaoAprovar}, 200, queueFields, nil},
		{"retomar", "POST", "/v1/sessions/" + IDSolo2 + "/resume", nil, 200, sessionFields, nil},
		{"encerrar", "DELETE", "/v1/sessions/" + IDSolo1, nil, 204, nil, nil},
	}
	ts, _ := newTestServer(t)
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			token := testToken
			if c.path == "/healthz" {
				token = "" // única rota sem token
			}
			r := call(t, ts, c.method, c.path, token, c.body, nil)
			if r.status != c.status {
				t.Fatalf("status = %d, esperado %d: %s", r.status, c.status, r.body)
			}
			if c.status == 204 {
				return
			}
			m := obj(t, r)
			requireKeys(t, c.nome, m, c.fields)
			if c.items != nil {
				list, _ := m["items"].([]any)
				if len(list) == 0 {
					t.Fatalf("%s: lista vazia, esperado dados de exemplo", c.nome)
				}
				requireKeys(t, c.nome+" (item)", list[0].(map[string]any), c.items)
			}
		})
	}
}

func TestContratoCriarSessaoEEnums(t *testing.T) {
	ts, _ := newTestServer(t)
	body := api.CreateSessionRequest{Title: "Teste", Area: api.AreaPessoal, Agent: api.AgentCodex, Model: "gpt-6.2-astra",
		Effort: api.EffortLow, Account: "principal", Folder: "/tmp/x"}
	r := call(t, ts, "POST", "/v1/sessions", testToken, body, nil)
	if r.status != 201 {
		t.Fatalf("status = %d: %s", r.status, r.body)
	}
	m := obj(t, r)
	requireKeys(t, "criada", m, sessionFields)
	if id, _ := m["id"].(string); !uuidV7.MatchString(id) {
		t.Errorf("id %q não é UUID v7", id)
	}
	if m["status"] != api.StatusAtiva || m["parent_id"] != nil || m["ended_at"] != nil {
		t.Errorf("sessão nova deveria ser ativa, sem pai e sem fim: %v", m)
	}

	// Enums de toda sessão, fila e conta do exemplo.
	enums := map[string][]string{
		"status": {api.StatusAtiva, api.StatusPrecisaVoce, api.StatusParada, api.StatusEncerrada},
		"agent":  {api.AgentClaude, api.AgentCodex},
		"area":   {api.AreaPessoal, api.AreaTrabalho},
		"effort": {api.EffortLow, api.EffortMedium, api.EffortHigh, api.EffortXHigh},
	}
	var list api.SessionList
	if err := json.Unmarshal(call(t, ts, "GET", "/v1/sessions?status=all", testToken, nil, nil).body, &list); err != nil {
		t.Fatal(err)
	}
	has := map[string]bool{}
	for _, s := range list.Items {
		if !uuidV7.MatchString(s.ID) {
			t.Errorf("id %q não é UUID v7", s.ID)
		}
		has[s.Status] = true
		if !oneOf(s.Status, enums["status"]...) || !oneOf(s.Agent, enums["agent"]...) || !oneOf(s.Area, enums["area"]...) || !oneOf(s.Effort, enums["effort"]...) {
			t.Errorf("enum fora do contrato em %+v", s)
		}
	}
	for _, st := range enums["status"] {
		if !has[st] {
			t.Errorf("o exemplo não traz nenhuma sessão %q (o cliente precisa ver os 4 estados)", st)
		}
	}
	var q api.QueueList
	_ = json.Unmarshal(call(t, ts, "GET", "/v1/queue?status=all", testToken, nil, nil).body, &q)
	kinds := map[string]bool{}
	for _, it := range q.Items {
		kinds[it.Kind] = true
		if !oneOf(it.Risk, api.RiscoBaixo, api.RiscoMedio, api.RiscoAlto) || !oneOf(it.Kind, api.QueueAprovacao, api.QueuePergunta, api.QueuePedidoOrquestradora, api.QueueVirarOrquestradora) {
			t.Errorf("enum fora do contrato em %+v", it)
		}
	}
	if len(kinds) != 3 {
		t.Errorf("o exemplo deveria cobrir os 3 tipos de fila, cobre %v", kinds)
	}
	// plano 05: o cliente precisa ver risco baixo, médio e alto, pergunta e um pedido expirado
	riscos, expirado := map[string]bool{}, false
	for _, it := range q.Items {
		if it.Kind == api.QueueAprovacao {
			riscos[it.Risk] = true
		}
		if it.Status == api.QueueNegado && it.Reason == "expirou" {
			expirado = true
		}
	}
	if len(riscos) != 3 || !expirado {
		t.Errorf("o exemplo da fila deve cobrir os 3 riscos de aprovação (%v) e um item expirado (%v)", riscos, expirado)
	}
}

// Defeito nomeado: rota sem token ou com token errado respondendo dados (regra de segurança do projeto).
func TestAutenticacaoEmToda(t *testing.T) {
	ts, _ := newTestServer(t)
	rotas := [][2]string{
		{"GET", "/v1/sessions"}, {"POST", "/v1/sessions"}, {"GET", "/v1/sessions/" + IDOrqA}, {"DELETE", "/v1/sessions/" + IDOrqA},
		{"POST", "/v1/sessions/" + IDOrqA + "/input"}, {"POST", "/v1/sessions/" + IDOrqA + "/resume"}, {"POST", "/v1/sessions/" + IDOrqA + "/rename"},
		{"GET", "/v1/sessions/" + IDOrqA + "/tree"}, {"GET", "/v1/overlaps?session=" + IDOrqA}, {"GET", "/v1/sessions/" + IDOrqA + "/stream"}, {"GET", "/v1/events"},
		{"GET", "/v1/accounts"}, {"GET", "/v1/setup"}, {"GET", "/v1/queue"}, {"POST", "/v1/queue/" + IDQueueKidA3 + "/decide"},
		{"GET", "/v1/cost/summary"}, {"GET", "/v1/fs/complete?path=~"}, {"GET", "/v1/cost/sessions/" + IDOrqA}, {"GET", "/v1/history"}, {"GET", "/rota-que-nao-existe"},
	}
	for _, r := range rotas {
		for _, token := range []string{"", "errado"} {
			got := call(t, ts, r[0], r[1], token, nil, nil)
			if got.status != 401 {
				t.Errorf("%s %s com token %q: status %d, esperado 401", r[0], r[1], token, got.status)
				continue
			}
			if m := obj(t, got); m["error"].(map[string]any)["code"] != api.CodeUnauthorized {
				t.Errorf("%s %s: envelope de erro inesperado %s", r[0], r[1], got.body)
			}
		}
	}
}

func TestErros(t *testing.T) {
	ts, _ := newTestServer(t)
	inexistente := "019357a0-0000-7000-8000-ffffffffffff"
	casos := []struct {
		nome, method, path string
		body               any
		status             int
		code               string
	}{
		{"sessão inexistente", "GET", "/v1/sessions/" + inexistente, nil, 404, api.CodeNotFound},
		{"árvore inexistente", "GET", "/v1/sessions/" + inexistente + "/tree", nil, 404, api.CodeNotFound},
		{"custo inexistente", "GET", "/v1/cost/sessions/" + inexistente, nil, 404, api.CodeNotFound},
		{"input inexistente", "POST", "/v1/sessions/" + inexistente + "/input", api.InputRequest{Text: "x"}, 404, api.CodeNotFound},
		{"decidir inexistente", "POST", "/v1/queue/" + inexistente + "/decide", api.DecideRequest{Decision: api.DecisaoNegar}, 404, api.CodeNotFound},
		{"rota inexistente", "GET", "/v1/nada", nil, 404, api.CodeNotFound},
		{"orquestradora com executoras ativas não fecha", "DELETE", "/v1/sessions/" + IDOrqA, nil, 409, api.CodeActiveChildren},
		{"input em sessão encerrada", "POST", "/v1/sessions/" + IDSolo2 + "/input", api.InputRequest{Text: "x"}, 409, api.CodeSessionEnded},
		{"retomar sessão viva", "POST", "/v1/sessions/" + IDOrqA + "/resume", nil, 409, api.CodeSessionNotEnded},
		{"conta esgotada ao criar", "POST", "/v1/sessions", api.CreateSessionRequest{Area: api.AreaPessoal, Agent: api.AgentClaude, Model: "m",
			Effort: api.EffortLow, Account: AccountEsgotada, Folder: "/tmp"}, 429, api.CodeRateLimited},
		{"conta esgotada ao retomar", "POST", "/v1/sessions/" + IDSolo2 + "/resume", api.ResumeRequest{Account: AccountEsgotada}, 429, api.CodeRateLimited},
		{"enum inválido", "POST", "/v1/sessions", api.CreateSessionRequest{Area: "lazer", Agent: api.AgentClaude, Model: "m",
			Effort: api.EffortLow, Account: "principal", Folder: "/tmp"}, 400, api.CodeInvalidRequest},
		{"conta inexistente", "POST", "/v1/sessions", api.CreateSessionRequest{Area: api.AreaPessoal, Agent: api.AgentClaude, Model: "m",
			Effort: api.EffortLow, Account: "fantasma", Folder: "/tmp"}, 400, api.CodeInvalidRequest},
		{"input vazio", "POST", "/v1/sessions/" + IDOrqA + "/input", api.InputRequest{Text: "  "}, 400, api.CodeInvalidRequest},
		{"decisão inválida", "POST", "/v1/queue/" + IDQueueKidA3 + "/decide", api.DecideRequest{Decision: "talvez"}, 400, api.CodeInvalidRequest},
		{"pergunta não se decide pelo Podium", "POST", "/v1/queue/" + IDQueueOrqB + "/decide", api.DecideRequest{Decision: api.DecisaoAprovar}, 400, api.CodeInvalidRequest},
		{"histórico com limit ruim", "GET", "/v1/history?limit=0", nil, 400, api.CodeInvalidRequest},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			r := call(t, ts, c.method, c.path, testToken, c.body, nil)
			if r.status != c.status {
				t.Fatalf("status = %d, esperado %d: %s", r.status, c.status, r.body)
			}
			e := obj(t, r)["error"].(map[string]any)
			if e["code"] != c.code || e["message"] == "" {
				t.Errorf("envelope = %v, esperado code %q com mensagem", e, c.code)
			}
			if c.status == 429 && r.header.Get("Retry-After") == "" {
				t.Error("429 sem Retry-After")
			}
		})
	}
}

// Defeito nomeado: repetir a operação duplicava ou mudava o resultado.
func TestRepeticaoIdempotente(t *testing.T) {
	ts, _ := newTestServer(t)
	for _, p := range []string{"/v1/sessions", "/v1/accounts", "/v1/queue", "/v1/cost/summary", "/v1/history", "/v1/sessions/" + IDOrqA + "/tree"} {
		a, b := call(t, ts, "GET", p, testToken, nil, nil), call(t, ts, "GET", p, testToken, nil, nil)
		if a.status != 200 || !bytes.Equal(a.body, b.body) {
			t.Errorf("GET %s não é repetível", p)
		}
	}
	// Idempotency-Key: a segunda chamada devolve a mesma sessão, sem criar outra.
	body := api.CreateSessionRequest{Area: api.AreaPessoal, Agent: api.AgentClaude, Model: "m", Effort: api.EffortLow, Account: "principal", Folder: "/tmp"}
	h := map[string]string{"Idempotency-Key": "chave-1"}
	r1 := call(t, ts, "POST", "/v1/sessions", testToken, body, h)
	r2 := call(t, ts, "POST", "/v1/sessions", testToken, body, h)
	if r1.status != 201 || r2.status != 200 || r2.header.Get("Idempotent-Replay") != "true" || obj(t, r1)["id"] != obj(t, r2)["id"] {
		t.Errorf("Idempotency-Key falhou: %d %d %s | %s", r1.status, r2.status, r1.body, r2.body)
	}
	var l api.SessionList
	_ = json.Unmarshal(call(t, ts, "GET", "/v1/sessions", testToken, nil, nil).body, &l)
	n := 0
	for _, s := range l.Items {
		if s.Title == "Nova sessão" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("a chave repetida criou %d sessões, esperado 1", n)
	}
	// Decisão repetida igual: 200; diferente: 409.
	d := func(dec string) int {
		return call(t, ts, "POST", "/v1/queue/"+IDQueueSolo3+"/decide", testToken, api.DecideRequest{Decision: dec}, nil).status
	}
	if a, b, c := d(api.DecisaoAprovar), d(api.DecisaoAprovar), d(api.DecisaoNegar); a != 200 || b != 200 || c != 409 {
		t.Errorf("decide: %d %d %d, esperado 200 200 409", a, b, c)
	}
	// DELETE repetido: 204 duas vezes.
	if a, b := call(t, ts, "DELETE", "/v1/sessions/"+IDSolo1, testToken, nil, nil).status, call(t, ts, "DELETE", "/v1/sessions/"+IDSolo1, testToken, nil, nil).status; a != 204 || b != 204 {
		t.Errorf("DELETE repetido: %d %d", a, b)
	}
}

func TestOrquestradoraFechaDepoisDasExecutoras(t *testing.T) {
	ts, _ := newTestServer(t)
	for _, id := range []string{IDKidB1, IDKidB2} {
		if s := call(t, ts, "DELETE", "/v1/sessions/"+id, testToken, nil, nil).status; s != 204 {
			t.Fatalf("encerrar executora: %d", s)
		}
	}
	if s := call(t, ts, "DELETE", "/v1/sessions/"+IDOrqB, testToken, nil, nil).status; s != 204 {
		t.Errorf("sem executoras vivas a orquestradora deveria fechar, status %d", s)
	}
}

func TestCustoBate(t *testing.T) {
	ts, _ := newTestServer(t)
	var s api.CostSummary
	_ = json.Unmarshal(call(t, ts, "GET", "/v1/cost/summary", testToken, nil, nil).body, &s)
	var soma float64
	for _, r := range s.BySession {
		soma += r.CostUSD
	}
	if d := soma - s.Totals.TodayUSD; d > 1e-9 || d < -1e-9 {
		t.Errorf("soma por sessão %.4f != hoje %.4f", soma, s.Totals.TodayUSD)
	}
	if len(s.ByDay) != 30 {
		t.Errorf("by_day tem %d dias, esperado 30 (padrão do contrato, igual ao daemon real)", len(s.ByDay))
	}
	var sc api.SessionCost
	_ = json.Unmarshal(call(t, ts, "GET", "/v1/cost/sessions/"+IDOrqA, testToken, nil, nil).body, &sc)
	if want := 3.92 + 0.84 + 0.31 + 0.12 + 0.05; sc.TotalUSD < want-1e-9 || sc.TotalUSD > want+1e-9 {
		t.Errorf("total da orquestradora = %.4f, esperado %.4f (ela + 4 executoras)", sc.TotalUSD, want)
	}
	if len(sc.ByExecutor) != 4 || len(sc.ByTask) != 3 {
		t.Errorf("executoras=%d tarefas=%d, esperado 4 e 3", len(sc.ByExecutor), len(sc.ByTask))
	}
	// plano 110: campos do cache frio presentes e coerentes (quente < frio)
	if sc.NextTurn == nil || sc.NextTurn.WarmUSD >= sc.NextTurn.ColdUSD || sc.CacheTTLSeconds != 300 || sc.LastUse == "" || sc.ColdCacheUSD <= 0 {
		t.Errorf("campos de cache frio ausentes ou incoerentes: %+v", sc)
	}
}

func TestHistoricoPaginaEBusca(t *testing.T) {
	ts, _ := newTestServer(t)
	var p1, p2 api.HistoryList
	_ = json.Unmarshal(call(t, ts, "GET", "/v1/history?limit=2", testToken, nil, nil).body, &p1)
	if len(p1.Items) != 2 || p1.NextCursor == nil {
		t.Fatalf("página 1: %d itens, cursor %v", len(p1.Items), p1.NextCursor)
	}
	_ = json.Unmarshal(call(t, ts, "GET", "/v1/history?limit=2&cursor="+*p1.NextCursor, testToken, nil, nil).body, &p2)
	if len(p2.Items) == 0 || p2.Items[0].SessionID == p1.Items[0].SessionID {
		t.Errorf("página 2 repetiu ou veio vazia: %+v", p2)
	}
	var b api.HistoryList
	_ = json.Unmarshal(call(t, ts, "GET", "/v1/history?q=planilha", testToken, nil, nil).body, &b)
	if len(b.Items) != 1 || b.Items[0].Title != "Importar planilha de produtos" {
		t.Errorf("busca 'planilha' = %+v", b.Items)
	}
}

// --- WebSocket ---

func wsDial(t *testing.T, ts *httptest.Server, path, token string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	protos := []string{api.WSProtocol}
	if token != "" {
		protos = append(protos, api.WSTokenPrefix+token)
	}
	return websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+path, &websocket.DialOptions{Subprotocols: protos})
}

func TestWebSocketExigeToken(t *testing.T) {
	ts, _ := newTestServer(t)
	for _, p := range []string{"/v1/events", "/v1/sessions/" + IDOrqA + "/stream"} {
		for _, token := range []string{"", "errado"} {
			c, resp, err := wsDial(t, ts, p, token)
			if err == nil {
				c.CloseNow()
				t.Errorf("%s com token %q conectou", p, token)
			} else if resp == nil || resp.StatusCode != 401 {
				t.Errorf("%s com token %q: resposta %v, esperado 401", p, token, resp)
			}
		}
	}
	if _, resp, err := wsDial(t, ts, "/v1/sessions/"+IDSolo2+"/stream", testToken); err == nil || resp == nil || resp.StatusCode != 409 {
		t.Errorf("stream de sessão encerrada deveria dar 409, deu %v %v", resp, err)
	}
	if _, resp, err := wsDial(t, ts, "/v1/sessions/019357a0-0000-7000-8000-ffffffffffff/stream", testToken); err == nil || resp == nil || resp.StatusCode != 404 {
		t.Errorf("stream inexistente deveria dar 404, deu %v %v", resp, err)
	}
}

func TestWebSocketStream(t *testing.T) {
	ts, _ := newTestServer(t)
	c, _, err := wsDial(t, ts, "/v1/sessions/"+IDKidA1+"/stream", testToken)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if c.Subprotocol() != api.WSProtocol {
		t.Errorf("subprotocolo = %q", c.Subprotocol())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	typ, data, err := c.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || !bytes.Contains(data, []byte("podiumd --fake")) {
		t.Fatalf("primeiro frame: tipo %v, %q, erro %v (esperado binário com o banner)", typ, data, err)
	}
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":120,"rows":32}`)); err != nil {
		t.Fatal(err)
	}
	if err := c.Write(ctx, websocket.MessageBinary, []byte("ls")); err != nil {
		t.Fatal(err)
	}
	var got []byte
	for !bytes.Contains(got, []byte("ls")) {
		typ, data, err = c.Read(ctx)
		if err != nil {
			t.Fatalf("eco da entrada não chegou: %v (recebido %q)", err, got)
		}
		if typ == websocket.MessageBinary {
			got = append(got, data...)
		}
	}
}

func TestWebSocketEventos(t *testing.T) {
	ts, _ := newTestServer(t)
	c, _, err := wsDial(t, ts, "/v1/events", testToken)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(100 * time.Millisecond)
		call(t, ts, "POST", "/v1/sessions/"+IDSolo1+"/rename", testToken, api.RenameRequest{Title: "Renomeada"}, nil)
		// a sessão 04c tem 3 pedidos pendentes: só muda de status quando o último é decidido
		for _, id := range []string{IDQueueKidA3, IDQueueBaixo, IDQueueAlto} {
			call(t, ts, "POST", "/v1/queue/"+id+"/decide", testToken, api.DecideRequest{Decision: api.DecisaoNegar}, nil)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	seen := map[string]bool{}
	for !(seen[api.EventSessionUpdated] && seen[api.EventQueueDecided] && seen[api.EventSessionStatus]) {
		typ, data, err := c.Read(ctx)
		if err != nil || typ != websocket.MessageText {
			t.Fatalf("evento: %v tipo %v (vistos %v)", err, typ, seen)
		}
		var ev api.Event
		if json.Unmarshal(data, &ev) != nil || ev.Type == "" || ev.At == "" || ev.Data == nil {
			t.Fatalf("envelope de evento inválido: %s", data)
		}
		seen[ev.Type] = true
	}
	wg.Wait()
}

// Defeito nomeado: CORS aberto a qualquer origem deixaria um site qualquer falar com o daemon do dono.
func TestCORSListaFechada(t *testing.T) {
	ts, _ := newTestServer(t)
	for origem, quer := range map[string]string{"http://127.0.0.1:5173": "http://127.0.0.1:5173", "https://malicioso.example": ""} {
		req, _ := http.NewRequest("OPTIONS", ts.URL+"/v1/sessions", nil)
		req.Header.Set("Origin", origem)
		req.Header.Set("Access-Control-Request-Method", "GET")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if got := r.Header.Get("Access-Control-Allow-Origin"); got != quer || r.StatusCode != 204 {
			t.Errorf("origem %q: allow-origin %q status %d, esperado %q e 204", origem, got, r.StatusCode, quer)
		}
	}
}

// --- docs/API.md e docs/types.ts batem com o Go ---

func readDoc(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../../../docs/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Toda rota de api.Rotas/RotasForaDaTabela está no API.md e toda rota da tabela do §4 está na lista.
func TestAPIMdListaAsRotas(t *testing.T) {
	doc := readDoc(t, "API.md")
	// plano 71: a lista vem de api.Rotas/RotasForaDaTabela (a mesma que gera a tabela do §4); o teste não a repete mais à mão.
	rotas := append(append([]string{}, api.Rotas...), api.RotasForaDaTabela...)
	for _, r := range rotas {
		if !strings.Contains(doc, "`"+r+"`") {
			t.Errorf("API.md não documenta `%s`", r)
		}
	}
	// A seção 4 não pode ter rota que o teste não conhece.
	linha := regexp.MustCompile("(?m)^\\| `((?:GET|POST|DELETE|PUT|PATCH) [^`]+)` \\|")
	conhecida := map[string]bool{}
	for _, r := range rotas {
		conhecida[r] = true
	}
	for _, m := range linha.FindAllStringSubmatch(doc, -1) {
		if !conhecida[m[1]] {
			t.Errorf("API.md documenta `%s`, mas o contrato do teste não a conhece (atualize os dois)", m[1])
		}
	}
	for _, k := range []string{"0001–0099", "0600–0699", "Bearer", "has_active_children", "rate_limited"} {
		if !strings.Contains(doc, k) {
			t.Errorf("API.md sem %q", k)
		}
	}
}

func TestTypesTsEspelhaGo(t *testing.T) {
	ts := readDoc(t, "types.ts")
	tipos := map[string]any{
		"Session": api.Session{}, "SessionList": api.SessionList{}, "CreateSessionRequest": api.CreateSessionRequest{},
		"InputRequest": api.InputRequest{}, "RenameRequest": api.RenameRequest{}, "UpdateSessionRequest": api.UpdateSessionRequest{}, "ResumeRequest": api.ResumeRequest{}, "ForkRequest": api.ForkRequest{}, "ReparentRequest": api.ReparentRequest{},
		"Accepted": api.Accepted{}, "OrchestratorRequest": api.OrchestratorRequest{}, "SessionOutput": api.SessionOutput{}, "TreeNode": api.TreeNode{}, "QueueItem": api.QueueItem{}, "QueueList": api.QueueList{},
		"DecideRequest": api.DecideRequest{}, "QueuePedidoRequest": api.QueuePedidoRequest{}, "QuotaWindow": api.QuotaWindow{}, "Account": api.Account{}, "AccountList": api.AccountList{},
		"CreateAccountRequest": api.CreateAccountRequest{}, "RenameAccountRequest": api.RenameAccountRequest{}, "AccountSuggestion": api.AccountSuggestion{}, "AccountSuggestionList": api.AccountSuggestionList{}, "AccountLoginFlow": api.AccountLoginFlow{}, "AccountLoginCodeRequest": api.AccountLoginCodeRequest{},
		"CostRow": api.CostRow{}, "CostDay": api.CostDay{}, "CostTotals": api.CostTotals{}, "CostAlert": api.CostAlert{},
		"CostSummary": api.CostSummary{}, "CostTokenSeries": api.CostTokenSeries{}, "CostTokenPoint": api.CostTokenPoint{}, "CostTokenTypes": api.CostTokenTypes{}, "SessionCost": api.SessionCost{}, "HistoryItem": api.HistoryItem{}, "HistoryList": api.HistoryList{},
		"Health": api.Health{}, "ErrorBody": api.ErrorBody{}, "ErrorEnvelope": api.ErrorEnvelope{},
		"GitState": api.GitState{}, "GitWorktree": api.GitWorktree{}, "GitPR": api.GitPR{}, "GitChecks": api.GitChecks{},
		"WorktreeRemoveRequest": api.WorktreeRemoveRequest{}, "WorktreeRemoved": api.WorktreeRemoved{},
		"SessionStatusData": api.SessionStatusData{}, "CostUpdatedData": api.CostUpdatedData{},
		"PreviewResponse": api.PreviewResponse{}, "RenewRequest": api.RenewRequest{}, "SearchHit": api.SearchHit{}, "SearchList": api.SearchList{},
		"TimelineItem": api.TimelineItem{}, "TimelineList": api.TimelineList{},
		"AwakeDisplay": api.AwakeDisplay{}, "AwakeDisplayRequest": api.AwakeDisplayRequest{},
		"OrchestrationAuto": api.OrchestrationAuto{}, "OrchestrationAutoRequest": api.OrchestrationAutoRequest{}, "BecomeOrchestratorRequest": api.BecomeOrchestratorRequest{},
		"AutoResume": api.AutoResume{}, "AutoResumeRequest": api.AutoResumeRequest{}, "SessionAutoResumeData": api.SessionAutoResumeData{}, "AnexoSalvo": api.AnexoSalvo{},
		"Conector": api.Conector{}, "ConectorLigarRequest": api.ConectorLigarRequest{}, "ConectorLigarResponse": api.ConectorLigarResponse{}, "ConectorAutenticarResponse": api.ConectorAutenticarResponse{}, "Skill": api.Skill{}, // plano 25
		"ModelInfo": api.ModelInfo{}, "ModelList": api.ModelList{}, "ConsumoAjustes": api.ConsumoAjustes{}, "ConsumoAjustesRequest": api.ConsumoAjustesRequest{},
		"SessionBudget": api.SessionBudget{}, "BudgetRequest": api.BudgetRequest{}, "RotationInfo": api.RotationInfo{}, "SessionBudgetData": api.SessionBudgetData{}, "SessionRotationData": api.SessionRotationData{}, "RotateResult": api.RotateResult{}, "SessionRotatedData": api.SessionRotatedData{},
		"Device": api.Device{}, "DeviceList": api.DeviceList{}, "CreateDeviceRequest": api.CreateDeviceRequest{}, "DevicePairing": api.DevicePairing{},
		"PairRequest": api.PairRequest{}, "PairResult": api.PairResult{}, "VapidKey": api.VapidKey{}, "PushKeys": api.PushKeys{},
		"PushSubscribeRequest": api.PushSubscribeRequest{}, "PushUnsubscribeRequest": api.PushUnsubscribeRequest{},
		// plano 67a: chat
		"ChatEvent": api.ChatEvent{}, "ChatBlock": api.ChatBlock{}, "ChatToolEvent": api.ChatToolEvent{}, "ChatSuggestion": api.ChatSuggestion{},
		"ChatOption": api.ChatOption{}, "ChatQuestion": api.ChatQuestion{}, "ChatAskEvent": api.ChatAskEvent{}, "ChatResolved": api.ChatResolved{},
		"ChatArtifactEvent": api.ChatArtifactEvent{}, "ChatBgTask": api.ChatBgTask{}, "ChatCompactEvent": api.ChatCompactEvent{},
		"ChatTurnEndEvent": api.ChatTurnEndEvent{}, "ChatErrorEvent": api.ChatErrorEvent{}, "ChatGapEvent": api.ChatGapEvent{}, "ChatAnexo": api.ChatAnexo{},
		"ChatMessageRequest": api.ChatMessageRequest{}, "ChatMessageResponse": api.ChatMessageResponse{}, "ChatInterruptResponse": api.ChatInterruptResponse{},
		"ModeRequest": api.ModeRequest{}, "ChatHistory": api.ChatHistory{},
		"ApprovedFolder": api.ApprovedFolder{}, "ApprovedFolders": api.ApprovedFolders{}, "Automations": api.Automations{}, "AutomationsRequest": api.AutomationsRequest{}, "AutomationDoneData": api.AutomationDoneData{},
		"DaemonStatus": api.DaemonStatus{}, "DaemonRestart": api.DaemonRestart{}, // plano 93
		// plano 65: funcionários
		"Funcionario": api.Funcionario{}, "FuncionarioLista": api.FuncionarioLista{}, "FuncionarioEntrada": api.FuncionarioEntrada{}, "FuncionarioEstadoRequest": api.FuncionarioEstadoRequest{},
		"FuncionarioExecutarRequest": api.FuncionarioExecutarRequest{}, "FuncionarioExecucao": api.FuncionarioExecucao{}, "FuncionarioExecucoes": api.FuncionarioExecucoes{},
		"FuncionarioCadernoItem": api.FuncionarioCadernoItem{}, "FuncionarioCaderno": api.FuncionarioCaderno{}, "FuncionarioNotasRequest": api.FuncionarioNotasRequest{},
		"FuncionarioConversa": api.FuncionarioConversa{}, "FuncionariosResumo": api.FuncionariosResumo{}, "FuncionarioTetoGlobalRequest": api.FuncionarioTetoGlobalRequest{},
		"FuncionarioEvento": api.FuncionarioEvento{}, "FuncionarioErro": api.FuncionarioErro{},
	}
	for nome, v := range tipos {
		m := regexp.MustCompile(`(?s)export interface ` + nome + ` \{(.*?)\n\}`).FindStringSubmatch(ts)
		if m == nil {
			t.Errorf("types.ts não tem `export interface %s`", nome)
			continue
		}
		rt := reflect.TypeOf(v)
		campos := map[string]bool{}
		for i := 0; i < rt.NumField(); i++ {
			tag := strings.Split(rt.Field(i).Tag.Get("json"), ",")[0]
			if tag == "-" { // campo interno do daemon: nunca vai nem volta pela API, então não está no types.ts
				continue
			}
			campos[tag] = true
			if !regexp.MustCompile(`(?m)^\s+` + tag + `\??: `).MatchString(m[1]) {
				t.Errorf("types.ts: %s não tem o campo %q do Go", nome, tag)
			}
		}
		for _, l := range regexp.MustCompile(`(?m)^\s+(\w+)\??: `).FindAllStringSubmatch(m[1], -1) {
			if !campos[l[1]] {
				t.Errorf("types.ts: %s tem o campo %q que o Go não tem", nome, l[1])
			}
		}
	}
	// Todo valor de enum do Go existe no TS e no API.md.
	enums := []string{
		api.StatusAtiva, api.StatusPrecisaVoce, api.StatusParada, api.StatusEncerrada, api.AgentClaude, api.AgentCodex, api.AreaPessoal, api.AreaTrabalho,
		api.EffortLow, api.EffortMedium, api.EffortHigh, api.EffortXHigh, api.RiscoBaixo, api.RiscoMedio, api.RiscoAlto,
		api.QueueAprovacao, api.QueuePergunta, api.QueuePedidoOrquestradora, api.QueueVirarOrquestradora, api.QueueAutomacao, api.QueuePastaExterna, api.QueuePendente, api.QueueAprovado, api.QueueNegado,
		api.DecisaoAprovar, api.DecisaoNegar, api.ProviderAnthropic, api.ProviderOpenAI, api.QuotaOK, api.QuotaDegradada,
		api.LoginOK, api.LoginOut, api.LoginUnknown, api.FolderDefault, api.FolderOwn, api.FolderCustom, api.CodeConflict,
		api.QuotaReasonRenewing, api.QuotaReasonLoginExpired, api.QuotaReasonLoginInvalid, api.QuotaReasonNoLogin, api.QuotaReasonRateLimited,
		api.QuotaReasonUnavailable, api.QuotaReasonNoReading, api.QuotaReasonStale, api.LoginFlowIdle, api.LoginFlowWaiting, api.LoginFlowOK,
		api.LoginFlowFailed, api.LoginFlowCanceled, api.CodeAgentNotFound,
		api.CodeInvalidRequest, api.CodeUnauthorized, api.CodeNotFound, api.CodeActiveChildren, api.CodeSessionEnded, api.CodeSessionNotEnded,
		api.CodeAlreadyDecided, api.CodeRateLimited, api.CodeIdemConflict, api.CodeInternal, api.CodeNotImplemented, api.CodeWorktreeBlocked,
		api.CodeForbidden, api.CodeSessionBusy, api.CodeGone, api.CodeMisdirected, api.SummaryAgent, api.SummaryMechanical,
		api.PRAberto, api.PRMergeado, api.PRFechado, api.ChecksOK, api.ChecksFalhando, api.ChecksPendente, api.ChecksNenhum,
		api.EventSessionCreated, api.EventSessionUpdated, api.EventSessionStatus, api.EventQueueAdded, api.EventQueueDecided, api.EventCostUpdated, api.EventAccountUpdated,
		api.WSProtocol, api.WSTokenPrefix, api.StreamResize, api.StreamExit,
		// plano 67a
		api.ModeTerminal, api.ModeChat, api.QueuePlano, api.CodeSessionChat, api.CodeChatUnsupported,
		api.ChatTurnStart, api.ChatTextDelta, api.ChatThinking, api.ChatMessage, api.ChatTool, api.ChatAsk, api.ChatAskResolved, api.ChatArtifact,
		api.ChatBackground, api.ChatCompact, api.ChatTurnEnd, api.ChatError, api.ChatGap, api.AskPermission, api.AskQuestion, api.AskPlan,
		api.ToolRunning, api.ToolOK, api.ToolError, api.ToolWaiting, api.ArtifactInline, api.ArtifactPanel,
		// plano 25
		api.ConectorOrigemClaudeAI, api.ConectorOrigemUsuario, api.ConectorOrigemProjeto, api.ConectorOrigemPlugin,
		api.ConectorOK, api.ConectorErro, api.ConectorPrecisaLogin, api.AplicaAgora, api.AplicaProximoTurno,
		// plano 65
		api.FuncTipoScript, api.FuncTipoAnalista, api.FuncTipoLeitor, api.FuncEstadoRascunho, api.FuncEstadoAtivo, api.FuncEstadoPausado, api.FuncEstadoAposentado,
		api.FuncExecAgendada, api.FuncExecRodando, api.FuncExecEntregue, api.FuncExecSemNovidade, api.FuncExecFalhouTemp, api.FuncExecFalhouDef, api.FuncExecTetoEstourado,
		api.FuncExecPrazoEstourado, api.FuncExecPuladaSobrepos, api.FuncExecPuladaCota, api.FuncExecAdiadaReinicio, api.FuncExecInterrompida, api.FuncExecPerdida, api.FuncExecCancelada,
		api.FuncGatAgenda, api.FuncGatManual, api.FuncGatTeste, api.FuncGatRecuperacao,
		api.FuncErrCorpoInvalido, api.FuncErrInvalido, api.FuncErrInstrucoesGrandes, api.FuncErrTipoIndisponivel, api.FuncErrNaoEncontrado, api.FuncErrRodando, api.FuncErrIndisponivel, api.FuncErrInterno,
		api.EventFuncionarioAlterado, api.EventFuncionarioExecucaoIniciada, api.EventFuncionarioExecucaoTerminada, api.EventFuncionarioPausado, api.EventFuncionarioNaoRodou,
	}
	doc := readDoc(t, "API.md")
	for _, e := range enums {
		if !strings.Contains(ts, `"`+e+`"`) {
			t.Errorf("types.ts não tem o valor %q", e)
		}
		if !strings.Contains(doc, "`"+e+"`") {
			t.Errorf("API.md não menciona `%s` entre crases", e)
		}
	}
	// Uniões (StreamControl, Event) não são interfaces: confere os campos do Go dentro do bloco.
	for nome, v := range map[string]any{"StreamControl": api.StreamControl{}, "PodiumEvent": api.Event{}} {
		m := regexp.MustCompile(`(?s)export type ` + nome + ` =(.*?);\n`).FindStringSubmatch(ts)
		if m == nil {
			t.Errorf("types.ts não tem `export type %s`", nome)
			continue
		}
		rt := reflect.TypeOf(v)
		for i := 0; i < rt.NumField(); i++ {
			tag := strings.Split(rt.Field(i).Tag.Get("json"), ",")[0]
			if !regexp.MustCompile(`\b` + tag + `\b`).MatchString(m[1]) {
				t.Errorf("types.ts: %s não menciona o campo %q do Go", nome, tag)
			}
		}
	}
}

// Mesma chave com corpo diferente não pode devolver a sessão errada em silêncio.
func TestIdempotencyKeyComOutroCorpo(t *testing.T) {
	ts, _ := newTestServer(t)
	body := api.CreateSessionRequest{Area: api.AreaPessoal, Agent: api.AgentClaude, Model: "m", Effort: api.EffortLow, Account: "principal", Folder: "/tmp"}
	h := map[string]string{"Idempotency-Key": "chave-2"}
	if r := call(t, ts, "POST", "/v1/sessions", testToken, body, h); r.status != 201 {
		t.Fatalf("primeira chamada: %d %s", r.status, r.body)
	}
	body.Folder = "/outra"
	r := call(t, ts, "POST", "/v1/sessions", testToken, body, h)
	if r.status != 409 || !strings.Contains(string(r.body), api.CodeIdemConflict) {
		t.Errorf("corpo diferente: %d %s, esperado 409 %s", r.status, r.body, api.CodeIdemConflict)
	}
	h["Idempotency-Key"] = strings.Repeat("x", 201)
	if r := call(t, ts, "POST", "/v1/sessions", testToken, body, h); r.status != 400 {
		t.Errorf("chave de 201 caracteres: %d, esperado 400", r.status)
	}
}

// Decidir item de sessão encerrada não a ressuscita.
func TestDecideNaoReativaSessaoEncerrada(t *testing.T) {
	ts, _ := newTestServer(t)
	if r := call(t, ts, "DELETE", "/v1/sessions/"+IDSolo3, testToken, nil, nil); r.status != 204 {
		t.Fatalf("DELETE: %d %s", r.status, r.body)
	}
	if r := call(t, ts, "POST", "/v1/queue/"+IDQueueSolo3+"/decide", testToken, api.DecideRequest{Decision: api.DecisaoAprovar}, nil); r.status != 200 {
		t.Fatalf("decide: %d %s", r.status, r.body)
	}
	r := call(t, ts, "GET", "/v1/sessions/"+IDSolo3, testToken, nil, nil)
	if got := obj(t, r)["status"]; got != api.StatusEncerrada {
		t.Errorf("status depois do decide = %v, esperado %s", got, api.StatusEncerrada)
	}
}

// Encerrar a sessão fecha o stream com o controle "exit".
func TestStreamFechaAoEncerrar(t *testing.T) {
	ts, _ := newTestServer(t)
	c, _, err := wsDial(t, ts, "/v1/sessions/"+IDSolo1+"/stream", testToken)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := c.Read(ctx); err != nil { // banner
		t.Fatal(err)
	}
	if r := call(t, ts, "DELETE", "/v1/sessions/"+IDSolo1, testToken, nil, nil); r.status != 204 {
		t.Fatalf("DELETE: %d %s", r.status, r.body)
	}
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("o stream fechou sem o frame exit: %v", err)
		}
		if typ == websocket.MessageText {
			var ctl api.StreamControl
			if json.Unmarshal(data, &ctl) != nil || ctl.Type != api.StreamExit {
				t.Fatalf("frame de texto inesperado: %s", data)
			}
			return
		}
	}
}

// Origin fora da lista fechada não abre WebSocket; origem permitida abre.
func TestWebSocketOrigemHostil(t *testing.T) {
	ts, _ := newTestServer(t)
	dial := func(origin string) (*http.Response, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/v1/events", &websocket.DialOptions{
			Subprotocols: []string{api.WSProtocol, api.WSTokenPrefix + testToken},
			HTTPHeader:   http.Header{"Origin": []string{origin}},
		})
		if err == nil {
			c.CloseNow()
		}
		return resp, err
	}
	if resp, err := dial("http://evil.example"); err == nil || resp == nil || resp.StatusCode != 403 {
		t.Errorf("origem hostil: %v %v, esperado 403", resp, err)
	}
	if _, err := dial("http://localhost:5173"); err != nil {
		t.Errorf("origem permitida recusada: %v", err)
	}
}

// Mutações concorrentes com assinante de eventos (rodar com -race).
func TestEventosSemCorrida(t *testing.T) {
	ts, _ := newTestServer(t)
	c, _, err := wsDial(t, ts, "/v1/events", testToken)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				call(t, ts, "POST", "/v1/sessions/"+IDSolo1+"/rename", testToken, api.RenameRequest{Title: "T" + strings.Repeat("x", i)}, nil)
				call(t, ts, "GET", "/v1/sessions", testToken, nil, nil)
			}
		}(i)
	}
	wg.Wait()
}

// Plano 11: o fake segue o contrato do daemon real em /v1/cost/summary (?days=N, tipos de alerta).
func TestResumoDeCustoDias(t *testing.T) {
	ts, _ := newTestServer(t)
	for _, c := range []struct {
		q    string
		want int
	}{{"?days=1", 1}, {"?days=7", 7}, {"?days=90", 90}, {"", 30}} {
		var s api.CostSummary
		r := call(t, ts, "GET", "/v1/cost/summary"+c.q, testToken, nil, nil)
		_ = json.Unmarshal(r.body, &s)
		if r.status != 200 || len(s.ByDay) != c.want {
			t.Errorf("%q: status %d, by_day=%d, esperado %d", c.q, r.status, len(s.ByDay), c.want)
		}
		if n := len(s.ByDay); n > 0 && s.ByDay[n-1].CostUSD != s.Totals.TodayUSD {
			t.Errorf("%q: último dia %.2f != hoje %.2f", c.q, s.ByDay[n-1].CostUSD, s.Totals.TodayUSD)
		}
	}
	for _, q := range []string{"?days=0", "?days=91", "?days=abc"} {
		if r := call(t, ts, "GET", "/v1/cost/summary"+q, testToken, nil, nil); r.status != 400 {
			t.Errorf("%q: status %d, esperado 400", q, r.status)
		}
	}
	var s api.CostSummary
	_ = json.Unmarshal(call(t, ts, "GET", "/v1/cost/summary", testToken, nil, nil).body, &s)
	kinds := map[string]bool{}
	for _, a := range s.Alerts {
		kinds[a.Kind] = true
	}
	for _, k := range []string{"contexto_alto", "sessao_cara", "modelo_sem_preco"} {
		if !kinds[k] {
			t.Errorf("alerta %q ausente no fake: %v", k, kinds)
		}
	}
}

// Plano 66: o fake segue o contrato do daemon real: by_account sempre com todas as contas, ?account= filtra o resto,
// o dia vem dividido por conta só sem filtro e as fatias somam o dia.
func TestResumoDeCustoPorConta(t *testing.T) {
	ts, _ := newTestServer(t)
	get := func(q string) api.CostSummary {
		var s api.CostSummary
		r := call(t, ts, "GET", "/v1/cost/summary"+q, testToken, nil, nil)
		if r.status != 200 {
			t.Fatalf("%q: %d %s", q, r.status, r.body)
		}
		_ = json.Unmarshal(r.body, &s)
		return s
	}
	todas := get("")
	if len(todas.ByAccount) < 2 {
		t.Fatalf("o fake precisa de 2+ contas com uso para o e2e: %+v", todas.ByAccount)
	}
	var soma float64
	for _, a := range todas.ByAccount {
		soma += a.CostUSD
	}
	if d := soma - todas.Totals.TodayUSD; d > 1e-9 || d < -1e-9 {
		t.Errorf("by_account soma %.4f, hoje %.4f", soma, todas.Totals.TodayUSD)
	}
	for _, d := range todas.ByDay {
		var f float64
		for _, v := range d.ByAccount {
			f += v
		}
		if x := f - d.CostUSD; x > 1e-6 || x < -1e-6 {
			t.Errorf("dia %s: fatias %.4f != dia %.4f", d.Date, f, d.CostUSD)
		}
	}
	conta := todas.ByAccount[0].Key
	uma := get("?account=" + conta)
	if len(uma.ByAccount) != len(todas.ByAccount) {
		t.Errorf("filtrado deve manter o cartão Por conta inteiro: %d x %d", len(uma.ByAccount), len(todas.ByAccount))
	}
	if uma.Totals.TodayUSD != todas.ByAccount[0].CostUSD || len(uma.BySession) == 0 || len(uma.ByDay) != 30 {
		t.Errorf("?account=%s: hoje %.4f (quero %.4f), %d sessões", conta, uma.Totals.TodayUSD, todas.ByAccount[0].CostUSD, len(uma.BySession))
	}
	for _, r := range uma.BySession {
		if r.Account != conta {
			t.Errorf("sessão %s é da conta %q, filtro pedia %q", r.Key, r.Account, conta)
		}
	}
	for _, d := range uma.ByDay {
		if len(d.ByAccount) != 0 {
			t.Errorf("filtrado não divide o dia: %+v", d)
		}
	}
	if x := get("?account=fantasma"); x.Totals.TodayUSD != 0 || len(x.BySession) != 0 {
		t.Errorf("conta inexistente: %+v", x.Totals)
	}
}

// Plano 41: o fork cria uma sessão nova com os campos da origem e não mexe nela; Codex recusa; sem corpo vale.
func TestContratoFork(t *testing.T) {
	ts, _ := newTestServer(t)
	body := api.CreateSessionRequest{Title: "Origem", Area: api.AreaTrabalho, Agent: api.AgentClaude, Model: "opus", Effort: api.EffortHigh,
		Account: "principal", Folder: "/tmp/x", Lean: true}
	orig := obj(t, call(t, ts, "POST", "/v1/sessions", testToken, body, nil))
	id := orig["id"].(string)

	r := call(t, ts, "POST", "/v1/sessions/"+id+"/fork", testToken, nil, nil)
	if r.status != 201 {
		t.Fatalf("fork sem corpo = %d: %s", r.status, r.body)
	}
	f := obj(t, r)
	requireKeys(t, "fork", f, sessionFields)
	if f["id"] == id || f["forked_from"] != id || f["title"] != "Origem (fork)" || f["folder"] != "/tmp/x" || f["model"] != "opus" || f["lean"] != true {
		t.Errorf("fork não herdou/identificou a origem: %v", f)
	}
	w := obj(t, call(t, ts, "POST", "/v1/sessions/"+id+"/fork", testToken, api.ForkRequest{Title: "Ideia", Worktree: true}, nil))
	if w["folder"] != "/tmp/x/.claude/worktrees/ideia" {
		t.Errorf("fork em worktree abriu em %v", w["folder"])
	}
	again := obj(t, call(t, ts, "GET", "/v1/sessions/"+id, testToken, nil, nil))
	if again["forked_from"] != nil || again["title"] != "Origem" || again["folder"] != "/tmp/x" {
		t.Errorf("a origem mudou: %v", again)
	}

	body.Agent, body.Model = api.AgentCodex, "gpt-6.2-astra"
	cx := obj(t, call(t, ts, "POST", "/v1/sessions", testToken, body, nil))
	if r := call(t, ts, "POST", "/v1/sessions/"+cx["id"].(string)+"/fork", testToken, nil, nil); r.status != 400 || !strings.Contains(string(r.body), "Codex") {
		t.Errorf("fork de Codex = %d %s, quer 400 citando o Codex", r.status, r.body)
	}
	if r := call(t, ts, "POST", "/v1/sessions/nao-existe/fork", testToken, nil, nil); r.status != 404 {
		t.Errorf("fork de inexistente = %d, quer 404", r.status)
	}
	if r := call(t, ts, "POST", "/v1/sessions/"+id+"/fork", "errado", nil, nil); r.status != 401 {
		t.Errorf("fork sem token = %d, quer 401", r.status)
	}
}

// Plano 52: mover de conta com a sessão viva. 202 já com moving_to; o fim vem por session.updated.
func TestContratoMover(t *testing.T) {
	ts, _ := newTestServer(t)
	body := api.CreateSessionRequest{Title: "Mover", Area: api.AreaPessoal, Agent: api.AgentClaude, Model: "opus", Effort: api.EffortHigh, Account: "principal", Folder: "/tmp/x"}
	id := obj(t, call(t, ts, "POST", "/v1/sessions", testToken, body, nil))["id"].(string)
	url := "/v1/sessions/" + id + "/move"

	// recusas: sessão nova está ativa (trabalhando), então sem interrupt é 409; conta igual/vazia é 400; inexistente 404; sem token 401
	if r := call(t, ts, "POST", url, testToken, api.MoveRequest{Account: "pessoal"}, nil); r.status != 409 || !strings.Contains(string(r.body), "session_busy") {
		t.Errorf("sem interrupt = %d %s, quer 409 session_busy", r.status, r.body)
	}
	if r := call(t, ts, "POST", url, testToken, api.MoveRequest{Account: "principal", Interrupt: true}, nil); r.status != 400 {
		t.Errorf("mesma conta = %d, quer 400", r.status)
	}
	if r := call(t, ts, "POST", url, testToken, api.MoveRequest{Interrupt: true}, nil); r.status != 400 {
		t.Errorf("conta vazia = %d, quer 400", r.status)
	}
	if r := call(t, ts, "POST", "/v1/sessions/nao-existe/move", testToken, api.MoveRequest{Account: "pessoal", Interrupt: true}, nil); r.status != 404 {
		t.Errorf("inexistente = %d, quer 404", r.status)
	}
	if r := call(t, ts, "POST", url, "errado", api.MoveRequest{Account: "pessoal", Interrupt: true}, nil); r.status != 401 {
		t.Errorf("sem token = %d, quer 401", r.status)
	}

	r := call(t, ts, "POST", url, testToken, api.MoveRequest{Account: "pessoal", Interrupt: true}, nil)
	if r.status != 202 {
		t.Fatalf("mover = %d: %s", r.status, r.body)
	}
	m := obj(t, r)
	requireKeys(t, "mover", m, sessionFields)
	if m["moving_to"] != "pessoal" {
		t.Errorf("a resposta devia trazer moving_to=pessoal: %v", m)
	}
	// repetir o mesmo destino: aceito, sem segunda operação; outro destino: 409
	if r := call(t, ts, "POST", url, testToken, api.MoveRequest{Account: "pessoal", Interrupt: true}, nil); r.status != 202 {
		t.Errorf("repetição = %d, quer 202", r.status)
	}
	if r := call(t, ts, "POST", url, testToken, api.MoveRequest{Account: "trabalho", Interrupt: true}, nil); r.status != 409 {
		t.Errorf("outro destino no meio = %d, quer 409", r.status)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		g := obj(t, call(t, ts, "GET", "/v1/sessions/"+id, testToken, nil, nil))
		if g["moving_to"] == nil || g["moving_to"] == "" {
			if g["account"] != "pessoal" || g["status"] != api.StatusParada {
				t.Errorf("depois de mover: %v", g)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("o mover do fake não terminou")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Plano 59A: o fake serve o mesmo catálogo do daemon, com orçamento e ajustes em memória e os mesmos erros.
func TestFakeConsumo59A(t *testing.T) {
	ts, _ := newTestServer(t)
	chama := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, ts.URL+path, rd)
		req.Header.Set("Authorization", "Bearer "+testToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	st, m := chama("GET", "/v1/models", nil)
	lista, _ := m["models"].([]any)
	if st != 200 || len(lista) < 4 {
		t.Fatalf("models = %d %v", st, m)
	}
	for _, k := range []string{"id", "agent", "label", "context_window", "has_price"} {
		if _, ok := lista[0].(map[string]any)[k]; !ok {
			t.Errorf("modelo sem %s: %v", k, lista[0])
		}
	}
	if st, m = chama("PUT", "/v1/consumo", api.ConsumoAjustesRequest{BudgetTolerance: ptr(2.0)}); st != 400 {
		t.Errorf("tolerância 2 deveria dar 400: %d %v", st, m)
	}
	if st, m = chama("PUT", "/v1/consumo", api.ConsumoAjustesRequest{ContextCeiling: ptr(int64(50_000))}); st != 400 {
		t.Errorf("teto 50 mil deveria dar 400: %d %v", st, m)
	}
	if st, m = chama("PUT", "/v1/sessions/"+IDSolo1+"/budget", api.BudgetRequest{BudgetUSD: ptr(-1.0)}); st != 400 {
		t.Errorf("orçamento negativo deveria dar 400: %d %v", st, m)
	}
	if st, m = chama("GET", "/v1/sessions/nao-existe/budget", nil); st != 404 {
		t.Errorf("sessão inexistente deveria dar 404: %d %v", st, m)
	}
	if st, m = chama("GET", "/v1/sessions/"+IDSolo1+"/budget", nil); st != 200 || m["state"] != api.BudgetSem {
		t.Errorf("sem orçamento = %d %v", st, m)
	}
	if st, m = chama("PUT", "/v1/sessions/"+IDSolo1+"/budget", api.BudgetRequest{BudgetUSD: ptr(0.01)}); st != 200 || m["budget_usd"] != 0.01 || m["state"] == api.BudgetSem {
		t.Errorf("orçamento 0,01 = %d %v", st, m)
	}
}

// Plano 59B: as decisões do dono sobre o plano seguem as regras do daemon (versão velha e ajuste sem texto são recusados).
func TestFakeEsforcoDecisoes59B(t *testing.T) {
	ts, _ := newTestServer(t)
	chama := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, ts.URL+path, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+testToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	base := "/v1/efforts/" + IDEsforcoAprovar
	if st, m := chama("POST", base+"/approve", api.EffortDecideRequest{Version: 9}); st != 409 || m["error"].(map[string]any)["code"] != "stale_version" {
		t.Errorf("versão velha = %d %v, quer 409 stale_version", st, m)
	}
	if st, m := chama("POST", base+"/adjust", api.EffortDecideRequest{Version: 1}); st != 400 {
		t.Errorf("ajustar sem texto = %d %v, quer 400", st, m)
	}
	if st, m := chama("POST", base+"/approve", api.EffortDecideRequest{Version: 1}); st != 200 || m["state"] != api.EffortCortandoOrcamento {
		t.Errorf("aprovar = %d %v, quer cortando_orcamento", st, m)
	}
	if st, m := chama("POST", base+"/approve", api.EffortDecideRequest{Version: 1}); st != 409 {
		t.Errorf("aprovar de novo = %d %v, quer 409 (já não espera decisão)", st, m)
	}
	if st, m := chama("GET", "/v1/efforts/nao-existe", nil); st != 404 {
		t.Errorf("esforço inexistente = %d %v, quer 404", st, m)
	}
}
