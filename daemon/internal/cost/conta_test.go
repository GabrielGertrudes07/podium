package cost

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 66: o Dashboard separa o uso por conta. Valores à mão: sonnet 1000 in + 500 out = US$ 0,007.
// "Agora" = 28/11/2026 12:00 em São Paulo (15:00Z).

type cenarioContas struct {
	svc    *Service
	col    *Collector
	roots  map[string][]string // conta -> pastas de transcrição (o que o accounts devolve)
	pa, pb string              // projects das contas "principal" e "trabalho"
	padrao string              // ~/.claude/projects (sem conta cadastrada apontando para ele)
	codex  string              // sessions da conta "codex"
}

func novoCenarioContas(t *testing.T) *cenarioContas {
	t.Helper()
	s := newStore(t)
	base := t.TempDir()
	c := &cenarioContas{
		pa:     filepath.Join(base, "conta-principal", "projects"),
		pb:     filepath.Join(base, "conta_trabalho", "projects"), // sublinhado no nome: nada de LIKE
		padrao: filepath.Join(base, "home", ".claude", "projects"),
		codex:  filepath.Join(base, "codex-conta", "sessions"),
	}
	// principal: 2 mensagens; trabalho: 1; padrão (sem conta): 1; codex: 1 resposta
	write(t, filepath.Join(c.pa, "-p-a", "sp.jsonl"),
		claudeMsg("p1", "sp", "2026-11-28T14:00:00.000Z", "claude-sonnet-5-5", 1000, 500, 0, 0, 0, false),
		claudeMsg("p2", "sp", "2026-11-27T14:00:00.000Z", "claude-sonnet-5-5", 1000, 500, 0, 0, 0, false))
	write(t, filepath.Join(c.pb, "-p-b", "st.jsonl"),
		claudeMsg("t1", "st", "2026-11-28T14:10:00.000Z", "claude-opus-5-5", 1000, 500, 0, 0, 0, false))
	write(t, filepath.Join(c.padrao, "-p-c", "sx.jsonl"),
		claudeMsg("x1", "sx", "2026-11-28T14:20:00.000Z", "claude-sonnet-5-5", 1000, 500, 0, 0, 0, false))
	write(t, filepath.Join(c.codex, "2026", "11", "28", "rollout-z.jsonl"),
		`{"type":"session_meta","payload":{"id":"cz","cwd":"/p/z"}}`,
		`{"timestamp":"2026-11-28T14:30:00.000Z","type":"turn_context","payload":{"model":"gpt-5.1-codex"}}`,
		`{"timestamp":"2026-11-28T14:30:01.000Z","type":"token_usage_record","payload":{"session_id":"cz","response_id":"r1","usage":{"input_tokens":1000,"cached_input_tokens":0,"output_tokens":500}}}`)
	c.roots = map[string][]string{}
	c.col = &Collector{Store: s, Prices: prices(t),
		RootsFn: func() ([]string, []string) {
			return uniqDirs([]string{c.pa, c.pb, c.padrao}), uniqDirs([]string{c.codex})
		},
		AccountRootsFn: func() map[string][]string { return c.roots }}
	c.svc = &Service{Store: s, Now: func() time.Time { return time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC) }}
	return c
}

func (c *cenarioContas) cadastraTodas() {
	c.roots = map[string][]string{"principal": {c.pa}, "trabalho": {c.pb}, "codex": {c.codex}}
}

func (c *cenarioContas) passada(t *testing.T) {
	t.Helper()
	if _, err := c.col.Run(); err != nil {
		t.Fatal(err)
	}
}

func porConta(t *testing.T, sum api.CostSummary) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	for _, r := range sum.ByAccount {
		out[r.Key] = r.CostUSD
	}
	return out
}

func TestContaAtribuidaPeloCaminhoDeCadaConta(t *testing.T) {
	c := novoCenarioContas(t)
	c.cadastraTodas()
	c.passada(t)
	sum, err := c.svc.Summary(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	got := porConta(t, sum)
	// principal 2 x 0,007; trabalho (opus) 0,014; codex: gpt-5.1-codex pode não ter preço (custo 0) — só confere presença abaixo
	want := map[string]float64{"principal": 0.014, "trabalho": 0.014, NoAccount: 0.007}
	for k, v := range want {
		if !near(got[k], v) {
			t.Errorf("by_account[%s] = %v, quero %v (tudo: %v)", k, got[k], v, got)
		}
	}
	// o arquivo do padrão não está em nenhuma conta cadastrada: "sem conta", com rótulo legível
	for _, r := range sum.ByAccount {
		if r.Key == NoAccount && r.Label != "Sem conta" {
			t.Errorf("rótulo do sem conta = %q", r.Label)
		}
	}
	// by_account soma o mesmo que o total do período (cada mensagem em uma conta só)
	var soma, todas float64
	for _, v := range got {
		soma += v
	}
	for _, d := range sum.ByDay {
		todas += d.CostUSD
	}
	if !near(soma, todas) {
		t.Errorf("by_account soma %v, by_day soma %v: devem bater", soma, todas)
	}
}

func TestContaCodexPelaPastaSessions(t *testing.T) {
	c := novoCenarioContas(t)
	c.cadastraTodas()
	c.passada(t)
	var acc string
	if err := c.col.Store.DB.QueryRow(`SELECT cf.account FROM cost_message m JOIN cost_file cf ON cf.path=m.src WHERE m.agent='codex'`).Scan(&acc); err != nil {
		t.Fatalf("mensagem do Codex sem origem/conta: %v", err)
	}
	if acc != "codex" {
		t.Errorf("conta do Codex = %q, quero codex", acc)
	}
	sum, _ := c.svc.SummaryFor(context.Background(), 30, "codex")
	if len(sum.BySession) != 1 || sum.BySession[0].Agent != "codex" {
		t.Errorf("filtro codex: %+v", sum.BySession)
	}
}

func TestContaVinculoDoPodiumVenceOCaminho(t *testing.T) {
	c := novoCenarioContas(t)
	c.cadastraTodas()
	c.passada(t)
	// a sessão "sp" está na pasta da conta principal, mas o Podium a abriu pela conta "trabalho" (ex.: foi movida)
	if err := c.col.Store.LinkSession("sp", "S-sp", "", "trabalho", "Sessão SP"); err != nil {
		t.Fatal(err)
	}
	// e a sessão "sx" (padrão, sem conta pelo caminho) foi aberta pela principal
	if err := c.col.Store.LinkSession("sx", "S-sx", "", "principal", "Sessão SX"); err != nil {
		t.Fatal(err)
	}
	sum, _ := c.svc.Summary(context.Background(), 30)
	got := porConta(t, sum)
	if !near(got["trabalho"], 0.014+0.014) || !near(got["principal"], 0.007) || got[NoAccount] != 0 {
		t.Errorf("vínculo deveria vencer o caminho: %v", got)
	}
}

func TestContaCadastradaDepoisRecalculaOHistorico(t *testing.T) {
	c := novoCenarioContas(t)
	c.passada(t) // nenhuma conta cadastrada ainda
	sum, _ := c.svc.Summary(context.Background(), 30)
	got := porConta(t, sum)
	if len(got) != 1 || got[NoAccount] == 0 {
		t.Fatalf("sem contas cadastradas tudo é sem conta: %v", got)
	}
	c.roots = map[string][]string{"principal": {c.pa}} // o dono cadastra a conta; nenhum arquivo muda
	c.passada(t)
	c.svc = &Service{Store: c.col.Store, Now: c.svc.Now} // sem o cache do resumo anterior
	sum, _ = c.svc.Summary(context.Background(), 30)
	got = porConta(t, sum)
	if !near(got["principal"], 0.014) {
		t.Errorf("conta cadastrada depois: principal = %v, quero 0,014 (%v)", got["principal"], got)
	}
	// renomear/remover: a conta some do mapa e o histórico volta a "sem conta" sem reler nada
	c.roots = map[string][]string{}
	c.passada(t)
	sum, _ = c.svc.Summary(context.Background(), 30)
	got = porConta(t, sum)
	if got["principal"] != 0 || len(got) != 1 {
		t.Errorf("conta removida: %v", got)
	}
	// outro id apontando para a mesma pasta (conta recadastrada com outro nome)
	c.roots = map[string][]string{"pessoal": {c.pa}}
	c.passada(t)
	sum, _ = c.svc.Summary(context.Background(), 30)
	if got = porConta(t, sum); !near(got["pessoal"], 0.014) {
		t.Errorf("conta recadastrada: %v", got)
	}
}

func TestContaPastaMaisEspecificaVence(t *testing.T) {
	c := novoCenarioContas(t)
	// "ampla" cobre toda a pasta pai; "trabalho" só a pasta dele: a mensagem do trabalho é do trabalho
	c.roots = map[string][]string{"ampla": {filepath.Dir(c.pb)}, "trabalho": {c.pb}}
	c.passada(t)
	sum, _ := c.svc.Summary(context.Background(), 30)
	got := porConta(t, sum)
	if !near(got["trabalho"], 0.014) || got["ampla"] != 0 {
		t.Errorf("a pasta mais específica deveria vencer: %v", got)
	}
}

func TestContaCaminhoNaoUsaPrefixoDeNome(t *testing.T) {
	// defeito nomeado: "conta-principal" não pode pegar arquivos de "conta-principal-2"
	c := novoCenarioContas(t)
	irma := filepath.Join(filepath.Dir(filepath.Dir(c.pa)), "conta-principal-2", "projects")
	write(t, filepath.Join(irma, "-p-i", "si.jsonl"),
		claudeMsg("i1", "si", "2026-11-28T14:40:00.000Z", "claude-sonnet-5-5", 1000, 500, 0, 0, 0, false))
	c.roots = map[string][]string{"principal": {filepath.Dir(c.pa)}}
	c.col.RootsFn = func() ([]string, []string) { return uniqDirs([]string{c.pa, irma}), nil }
	c.passada(t)
	sum, _ := c.svc.Summary(context.Background(), 30)
	got := porConta(t, sum)
	if !near(got["principal"], 0.014) || !near(got[NoAccount], 0.007) {
		t.Errorf("prefixo de nome vazou entre contas: %v", got)
	}
}

func TestSummaryFiltradoPorConta(t *testing.T) {
	c := novoCenarioContas(t)
	c.cadastraTodas()
	c.passada(t)
	ctx := context.Background()
	sum, err := c.svc.SummaryFor(ctx, 30, "principal")
	if err != nil {
		t.Fatal(err)
	}
	// hoje: só p1 (0,007); 7 dias: p1+p2 (0,014); sessões: só "sp"
	if !near(sum.Totals.TodayUSD, 0.007) || !near(sum.Totals.Last7dUSD, 0.014) || sum.Totals.TokensToday != 1500 {
		t.Errorf("totais da conta: %+v", sum.Totals)
	}
	if len(sum.BySession) != 1 || sum.BySession[0].Account != "principal" {
		t.Errorf("sessões da conta: %+v", sum.BySession)
	}
	if len(sum.ByModel) != 1 || sum.ByModel[0].Model != "claude-sonnet-5-5" {
		t.Errorf("modelos da conta: %+v", sum.ByModel)
	}
	var dias float64
	for _, d := range sum.ByDay {
		dias += d.CostUSD
		if len(d.ByAccount) != 0 {
			t.Errorf("com conta escolhida o dia não se divide por conta: %+v", d)
		}
	}
	if !near(dias, 0.014) {
		t.Errorf("by_day da conta soma %v, quero 0,014", dias)
	}
	// o cartão "Por conta" segue mostrando todas as contas
	if len(sum.ByAccount) < 3 {
		t.Errorf("by_account deveria listar todas as contas: %+v", sum.ByAccount)
	}
	// sem conta
	sem, _ := c.svc.SummaryFor(ctx, 30, NoAccount)
	if !near(sem.Totals.TodayUSD, 0.007) || len(sem.BySession) != 1 || sem.BySession[0].Key != "sx" {
		t.Errorf("filtro sem conta: %+v %+v", sem.Totals, sem.BySession)
	}
	// conta que não existe: zeros, sem erro
	nada, err := c.svc.SummaryFor(ctx, 30, "fantasma")
	if err != nil || nada.Totals.TodayUSD != 0 || len(nada.BySession) != 0 || len(nada.ByDay) != 30 {
		t.Errorf("conta inexistente: %v %+v", err, nada.Totals)
	}
}

func TestSummaryTodasEmpilhaODiaPorConta(t *testing.T) {
	c := novoCenarioContas(t)
	c.cadastraTodas()
	c.passada(t)
	sum, _ := c.svc.Summary(context.Background(), 30)
	var hoje, ontem api.CostDay
	for _, d := range sum.ByDay {
		switch d.Date {
		case "2026-11-28":
			hoje = d
		case "2026-11-27":
			ontem = d
		}
	}
	if !near(hoje.ByAccount["principal"], 0.007) || !near(hoje.ByAccount["trabalho"], 0.014) || !near(hoje.ByAccount[NoAccount], 0.007) {
		t.Errorf("hoje por conta: %+v", hoje.ByAccount)
	}
	if !near(ontem.ByAccount["principal"], 0.007) || len(ontem.ByAccount) != 1 {
		t.Errorf("ontem por conta: %+v", ontem.ByAccount)
	}
	var s float64
	for _, v := range hoje.ByAccount {
		s += v
	}
	if !near(s, hoje.CostUSD) {
		t.Errorf("as fatias (%v) devem somar o dia (%v)", s, hoje.CostUSD)
	}
}

func TestAlertaDeSessaoCaraSegueOFiltroEOTetoDoDiaEGlobal(t *testing.T) {
	c := novoCenarioContas(t)
	c.cadastraTodas()
	c.passada(t)
	c.svc.LimitSessionUSD = 0.01 // só a sessão do trabalho (0,014) passa
	c.svc.LimitDayUSD = 0.02     // hoje, global = 0,028 (passa); só da principal = 0,007 (não passaria)
	ctx := context.Background()
	todas, _ := c.svc.Summary(ctx, 30)
	prin, _ := c.svc.SummaryFor(ctx, 30, "principal")
	trab, _ := c.svc.SummaryFor(ctx, 30, "trabalho")
	cont := func(s api.CostSummary, kind string) int {
		n := 0
		for _, a := range s.Alerts {
			if a.Kind == kind {
				n++
			}
		}
		return n
	}
	if cont(todas, "sessao_cara") != 1 || cont(prin, "sessao_cara") != 0 || cont(trab, "sessao_cara") != 1 {
		t.Errorf("sessao_cara por conta: todas=%d principal=%d trabalho=%d", cont(todas, "sessao_cara"), cont(prin, "sessao_cara"), cont(trab, "sessao_cara"))
	}
	if cont(todas, "dia_acima_do_teto") != 1 || cont(prin, "dia_acima_do_teto") != 1 {
		t.Errorf("o teto diário é global: deve aparecer em todas as visões (todas=%d principal=%d)", cont(todas, "dia_acima_do_teto"), cont(prin, "dia_acima_do_teto"))
	}
}

func TestCacheDoResumoNaoMisturaContas(t *testing.T) {
	c := novoCenarioContas(t)
	c.cadastraTodas()
	c.passada(t)
	ctx := context.Background()
	a := c.svc.SummaryFastFor(ctx, 30, "principal")
	b := c.svc.SummaryFastFor(ctx, 30, "trabalho")
	if near(a.Totals.TodayUSD, b.Totals.TodayUSD) {
		t.Fatalf("principal e trabalho devolveram o mesmo (%v): cache sem a conta na chave", a.Totals.TodayUSD)
	}
	if todas := c.svc.SummaryFast(ctx, 30); todas.Totals.TodayUSD <= b.Totals.TodayUSD {
		t.Errorf("todas = %v deveria ser maior que só o trabalho (%v)", todas.Totals.TodayUSD, b.Totals.TodayUSD)
	}
}

func TestRotaSummaryAceitaAccount(t *testing.T) {
	c := novoCenarioContas(t)
	c.cadastraTodas()
	c.passada(t)
	mux := http.NewServeMux()
	RegisterRoutes(mux, c.svc)
	get := func(q string) api.CostSummary {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/cost/summary"+q, nil))
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", q, rec.Code, rec.Body)
		}
		var out api.CostSummary
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if g := get("?account=trabalho"); !near(g.Totals.TodayUSD, 0.014) {
		t.Errorf("?account=trabalho: hoje %v", g.Totals.TodayUSD)
	}
	if g := get("?days=7&account=principal"); !near(g.Totals.TodayUSD, 0.007) || len(g.ByDay) != 7 {
		t.Errorf("?days=7&account=principal: %v / %d dias", g.Totals.TodayUSD, len(g.ByDay))
	}
	// campos novos são opcionais: sem ?account o contrato antigo segue igual e by_account vem
	if g := get(""); len(g.ByAccount) == 0 {
		t.Errorf("sem filtro deveria trazer by_account")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/cost/summary?account="+strings.Repeat("a", 300), nil))
	if rec.Code != 400 {
		t.Errorf("account absurdo: %d, quero 400", rec.Code)
	}
}

func TestMensagemSemOrigemNoImportDoMonitorFicaSemConta(t *testing.T) {
	c := novoCenarioContas(t)
	c.cadastraTodas()
	c.passada(t)
	// linha antiga (import do monitor): sem arquivo de origem e sem vínculo
	if _, err := c.col.Store.DB.Exec(`INSERT INTO cost_message(id,agent,session_ref,ts,model,tokens_in,tokens_out,cache_read,cache_write_5m,cache_write_1h,cost_usd,priced,origin)
		VALUES ('mon:1','claude','velha','2026-11-28T10:00:00.000Z','claude-sonnet-5-5',1000,500,0,0,0,0.007,1,'monitor')`); err != nil {
		t.Fatal(err)
	}
	sum, _ := c.svc.Summary(context.Background(), 30)
	if got := porConta(t, sum); !near(got[NoAccount], 0.014) {
		t.Errorf("monitor sem conta: %v", got)
	}
}

func TestArquivoRelidoGravaAOrigemDaMensagemJaExistente(t *testing.T) {
	// defeito nomeado: base antiga (sem a coluna src) — a 1ª passada depois da migration tem de preencher a origem,
	// mesmo quando a mensagem já existe com os mesmos tokens (o upsert por "mais tokens" não a tocaria)
	c := novoCenarioContas(t)
	c.cadastraTodas()
	c.passada(t)
	if _, err := c.col.Store.DB.Exec(`UPDATE cost_message SET src=NULL; UPDATE cost_file SET offset=0, head=NULL, account=NULL`); err != nil {
		t.Fatal(err)
	}
	c.col.seen = nil // a migration roda antes de o coletor existir: cache de stat vazio
	c.passada(t)
	if n := one(t, c.col.Store, `SELECT COUNT(*) FROM cost_message WHERE src IS NULL AND origin='transcript'`); n != 0 {
		t.Errorf("%v mensagens ficaram sem origem depois da releitura", n)
	}
	sum, _ := c.svc.Summary(context.Background(), 30)
	if got := porConta(t, sum); !near(got["principal"], 0.014) {
		t.Errorf("depois da releitura: %v", got)
	}
}

func TestMigration6600ReverteEReaplica(t *testing.T) {
	s := newStore(t)
	if !hasColumn(t, s, "cost_message", "src") || !hasColumn(t, s, "cost_file", "account") {
		t.Fatal("a 6600 deveria criar cost_message.src e cost_file.account")
	}
	if err := s.MigrateDown(); err != nil { // desfaz a 7200 (plano 72), a mais recente
		t.Fatal(err)
	}
	if err := s.MigrateDown(); err != nil {
		t.Fatal(err)
	}
	if hasColumn(t, s, "cost_message", "src") || hasColumn(t, s, "cost_file", "account") {
		t.Fatal("down da 6600 não removeu as colunas")
	}
	if !hasTable(s.DB, "cost_name") {
		t.Fatal("o down da 6600 não pode mexer na 6000 (cost_name)")
	}
	if err := s.Migrate(); err != nil {
		t.Fatal(err)
	}
	if !hasColumn(t, s, "cost_message", "src") {
		t.Fatal("up depois do down não recriou")
	}
}

func hasColumn(t *testing.T, s *Store, table, col string) bool {
	t.Helper()
	rows, err := s.DB.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		_ = rows.Scan(&n)
		if n == col {
			return true
		}
	}
	return false
}
