package cost

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// cenário: orquestradora S-orq (sonnet) com uma executora S-exe (opus). Preços de teste à mão:
// sonnet 1000 in + 500 out = 0,007; opus idem = 0,014. "Agora" = 28/11/2026 12:00 em São Paulo.
func cenario(t *testing.T) *Service {
	t.Helper()
	s := newStore(t)
	root := t.TempDir()
	write(t, filepath.Join(root, "-p", "orq.jsonl"),
		claudeMsg("a1", "orq", "2026-11-28T14:00:00.000Z", "claude-sonnet-5-5", 1000, 500, 0, 0, 0, false),
		claudeMsg("a2", "orq", "2026-11-27T02:00:00.000Z", "claude-sonnet-5-5", 1000, 500, 0, 0, 0, false), // 26/11 23:00 em SP
		claudeMsg("a3", "orq", "2026-11-28T14:30:00.000Z", "claude-sonnet-5-5", 1000, 500, 0, 0, 0, false))
	write(t, filepath.Join(root, "-p", "exe.jsonl"),
		claudeMsg("e1", "exe", "2026-11-28T14:10:00.000Z", "claude-opus-5-5", 1000, 500, 0, 0, 0, false))
	if _, err := (&Collector{Store: s, Prices: prices(t), ClaudeRoots: []string{root}}).Run(); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.LinkSession("orq", "S-orq", "", "principal", "Orquestradora"))
	must(s.LinkSession("exe", "S-exe", "S-orq", "principal", "Exec 1"))
	must(s.LinkSession("vazia", "S-vazia", "", "principal", "Vazia"))
	must(s.RecordTitle("orq", "Tarefa A", time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)))
	must(s.RecordTitle("orq", "Tarefa B", time.Date(2026, 11, 28, 14, 0, 30, 0, time.UTC)))
	return &Service{Store: s, Now: func() time.Time { return time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC) }}
}

func row(t *testing.T, rows []api.CostRow, key string) api.CostRow {
	t.Helper()
	for _, r := range rows {
		if r.Key == key {
			return r
		}
	}
	t.Fatalf("linha %q não encontrada em %+v", key, rows)
	return api.CostRow{}
}

func TestSummaryValoresAMao(t *testing.T) {
	svc := cenario(t)
	sum, err := svc.Summary(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	// hoje (SP): a1 + a3 + e1 = 0,007 + 0,007 + 0,014
	if !near(sum.Totals.TodayUSD, 0.028) {
		t.Errorf("hoje = %v, quero 0,028", sum.Totals.TodayUSD)
	}
	if !near(sum.Totals.Last7dUSD, 0.035) {
		t.Errorf("7d = %v, quero 0,035", sum.Totals.Last7dUSD)
	}
	if sum.Totals.TokensToday != 4500 {
		t.Errorf("tokens hoje = %d, quero 4500", sum.Totals.TokensToday)
	}
	// mês: 0,035 em 27,5 dias decorridos -> x30 = 0,038182
	if !near(sum.Totals.MonthProjectionUSD, 0.038182) {
		t.Errorf("projeção = %v, quero 0,038182", sum.Totals.MonthProjectionUSD)
	}
	// by_day no fuso de São Paulo: a2 (02:00Z do dia 27) cai em 26/11
	if len(sum.ByDay) != 30 || sum.ByDay[29].Date != "2026-11-28" || sum.ByDay[0].Date != "2026-10-30" {
		t.Fatalf("by_day: %d dias, %v..%v", len(sum.ByDay), sum.ByDay[0].Date, sum.ByDay[len(sum.ByDay)-1].Date)
	}
	want := map[string]float64{"2026-11-26": 0.007, "2026-11-27": 0, "2026-11-28": 0.028}
	for _, d := range sum.ByDay {
		if w, ok := want[d.Date]; ok && !near(d.CostUSD, w) {
			t.Errorf("dia %s = %v, quero %v", d.Date, d.CostUSD, w)
		}
	}
	if m := row(t, sum.ByModel, "claude-sonnet-5-5"); !near(m.CostUSD, 0.021) || m.TokensIn != 3000 || m.TokensOut != 1500 {
		t.Errorf("sonnet: %+v", m)
	}
	if m := row(t, sum.ByModel, "claude-opus-5-5"); !near(m.CostUSD, 0.014) {
		t.Errorf("opus: %+v", m)
	}
	if s := row(t, sum.BySession, "S-exe"); !near(s.CostUSD, 0.014) || s.SessionID == nil || *s.SessionID != "S-exe" || s.Label != "Exec 1" {
		t.Errorf("sessão exe: %+v", s)
	}
}

func TestSessaoArvoreETarefa(t *testing.T) {
	svc := cenario(t)
	c, err := svc.SessionCost(context.Background(), "S-orq")
	if err != nil {
		t.Fatal(err)
	}
	if !near(c.TotalUSD, 0.035) {
		t.Errorf("total da árvore = %v, quero 0,035", c.TotalUSD)
	}
	// executoras: a própria orquestradora e a filha
	if !near(row(t, c.ByExecutor, "S-orq").CostUSD, 0.021) || !near(row(t, c.ByExecutor, "S-exe").CostUSD, 0.014) {
		t.Errorf("executoras: %+v", c.ByExecutor)
	}
	// tarefa = título vigente na hora da mensagem; a2 é anterior ao 1º título e herda o primeiro
	if !near(row(t, c.ByTask, "Tarefa A").CostUSD, 0.014) || !near(row(t, c.ByTask, "Tarefa B").CostUSD, 0.007) || !near(row(t, c.ByTask, "Exec 1").CostUSD, 0.014) {
		t.Errorf("tarefas: %+v", c.ByTask)
	}
	// a filha sozinha não inclui a mãe
	f, err := svc.SessionCost(context.Background(), "S-exe")
	if err != nil || !near(f.TotalUSD, 0.014) || len(f.ByExecutor) != 1 {
		t.Errorf("filha: %+v %v", f, err)
	}
	cost, ctxTok, err := svc.SessionStats(context.Background(), "S-orq")
	if err != nil || !near(cost, 0.021) || ctxTok != 1000 {
		t.Errorf("stats = %v %v %v", cost, ctxTok, err)
	}
}

// Sessão que existe e ainda não gastou nada: zeros, não erro. Desconhecida: ErrNotFound.
func TestSessaoSemDadosEDesconhecida(t *testing.T) {
	svc := cenario(t)
	c, err := svc.SessionCost(context.Background(), "S-vazia")
	if err != nil || c.TotalUSD != 0 || len(c.ByModel) != 0 {
		t.Fatalf("sem dados: %+v %v", c, err)
	}
	if b, _ := json.Marshal(c); string(b) == "" || c.ByModel == nil || c.ByTask == nil || c.ByExecutor == nil {
		t.Fatal("listas devem ser [] e não null")
	}
	if _, err := svc.SessionCost(context.Background(), "nao-existe"); err != ErrNotFound {
		t.Fatalf("esperava ErrNotFound: %v", err)
	}
}

func TestAlertaModeloSemPrecoEDiaAcimaDoTeto(t *testing.T) {
	svc := cenario(t)
	root := t.TempDir()
	write(t, filepath.Join(root, "x.jsonl"),
		claudeMsg("z1", "orq", "2026-11-28T14:40:00.000Z", "modelo-novo-x", 1000, 500, 0, 0, 0, false))
	if _, err := (&Collector{Store: svc.Store, Prices: prices(t), ClaudeRoots: []string{root}}).Run(); err != nil {
		t.Fatal(err)
	}
	svc.LimitDayUSD = 0.02
	sum, _ := svc.Summary(context.Background(), 7)
	kinds := map[string]bool{}
	for _, a := range sum.Alerts {
		kinds[a.Kind] = true
	}
	if !kinds["modelo_sem_preco"] || !kinds["dia_acima_do_teto"] {
		t.Fatalf("alertas: %+v", sum.Alerts)
	}
	if m := row(t, sum.ByModel, "modelo-novo-x"); m.CostUSD != 0 {
		t.Fatalf("modelo sem preço não pode ter custo inventado: %+v", m)
	}
}

func TestUpdateEvent(t *testing.T) {
	svc := cenario(t)
	ev, ok, err := svc.UpdateEvent(context.Background(), "exe")
	if err != nil || !ok || ev.SessionID != "S-exe" || !near(ev.CostUSD, 0.014) || !near(ev.TodayUSD, 0.028) {
		t.Fatalf("%+v %v %v", ev, ok, err)
	}
	if _, ok, _ := svc.UpdateEvent(context.Background(), "desconhecida"); ok {
		t.Fatal("ref sem vínculo não gera evento")
	}
}

func TestHTTP(t *testing.T) {
	svc := cenario(t)
	mux := http.NewServeMux()
	RegisterRoutes(mux, svc)
	get := func(p string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		return w
	}
	for p, want := range map[string]int{
		"/v1/cost/summary":             200,
		"/v1/cost/summary?days=7":      200,
		"/v1/cost/summary?days=0":      400,
		"/v1/cost/summary?days=91":     400,
		"/v1/cost/summary?days=abc":    400,
		"/v1/cost/sessions/S-orq":      200,
		"/v1/cost/sessions/S-vazia":    200,
		"/v1/cost/sessions/nao-existe": 404,
	} {
		if w := get(p); w.Code != want {
			t.Errorf("%s = %d, quero %d (%s)", p, w.Code, want, w.Body.String())
		}
	}
	var sum api.CostSummary
	if err := json.Unmarshal(get("/v1/cost/summary?days=7").Body.Bytes(), &sum); err != nil || len(sum.ByDay) != 7 {
		t.Fatalf("days=7: %v, %d dias", err, len(sum.ByDay))
	}
}
