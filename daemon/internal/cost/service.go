package cost

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// ErrNotFound: sessão desconhecida do custo (a API responde 404).
var ErrNotFound = errors.New("sessão não encontrada")

// Service responde /v1/cost com os números do mesa.db.
type Service struct {
	Store *Store
	Loc   *time.Location // fuso da tela e de by_day (padrão America/Sao_Paulo)
	Now   func() time.Time
	// Prices: tabela de preços do cache frio e do próximo turno (plano 110); nil = tabela embutida.
	Prices *Prices

	// Exists diz se uma sessão do Podium existe (o plano 01 liga à tabela de sessões). Padrão: existe se
	// houver vínculo em cost_link. Sessão que existe e não tem mensagens devolve zeros, não erro.
	Exists func(ctx context.Context, sessionID string) (bool, error)

	LimitDayUSD     float64 // alerta de dia acima do teto (padrão 600)
	LimitSessionUSD float64 // alerta de sessão cara no dia (padrão 80)
	ContextHigh     int64   // alerta de contexto alto, em tokens (padrão 150 mil)

	// Importing diz se o coletor está lendo transcrições agora (vira o campo "importing" da resposta).
	Importing func() bool
	// SummaryTimeout é o tempo máximo de GET /v1/cost/summary antes da resposta parcial (padrão 1,5 s).
	SummaryTimeout time.Duration
	// ComputeTimeout limita o cálculo em segundo plano (padrão 60 s); não depende da requisição.
	ComputeTimeout time.Duration
	// CacheTTL é por quanto tempo o último resumo bom responde sozinho, sem recalcular (padrão 10 s).
	CacheTTL time.Duration

	summaryFn func(ctx context.Context, days int) (api.CostSummary, error) // só para teste
	mu        sync.Mutex
	last      map[ckey]api.CostSummary // último resumo bom por janela de dias e conta
	lastAt    map[ckey]time.Time       // quando cada last foi calculado
	flights   map[ckey]*flight         // cálculos em andamento por janela de dias e conta
}

// ckey é a chave do cache do resumo: janela de dias e filtro de conta ("" = todas).
type ckey struct {
	days    int
	account string
}

func (s *Service) importing() bool { return s.Importing != nil && s.Importing() }

// SummaryFast é o que a rota usa: nunca passa de SummaryTimeout. Se a consulta não termina a tempo
// (banco ocupado, disco lento), devolve o último resumo bom — ou um resumo vazio — com importing=true,
// em vez de deixar o cliente esperando sem fim. O cliente refaz a chamada e vê os números aparecerem.
func (s *Service) SummaryFast(ctx context.Context, days int) api.CostSummary {
	return s.SummaryFastFor(ctx, days, "")
}

// SummaryFastFor é SummaryFast filtrado por conta (id da conta, NoAccount para o que não tem conta; "" = todas).
func (s *Service) SummaryFastFor(ctx context.Context, days int, account string) api.CostSummary {
	days = clampDays(days)
	k := ckey{days, account}
	limit := s.SummaryTimeout
	if limit <= 0 {
		limit = 1500 * time.Millisecond
	}
	ttl := s.CacheTTL
	if ttl <= 0 {
		ttl = 10 * time.Second
	}
	s.mu.Lock()
	cached, ok := s.last[k]
	fresh := ok && time.Since(s.lastAt[k]) < ttl
	s.mu.Unlock()
	if fresh { // cache recente: responde na hora, sem tocar no banco
		cached.Importing = s.importing()
		return cached
	}
	f := s.startCompute(k)
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-f.done:
		if f.err == nil {
			sum := f.sum
			sum.Importing = s.importing()
			return sum
		}
	case <-timer.C:
	case <-ctx.Done():
	}
	s.mu.Lock()
	prev, ok := s.last[k]
	s.mu.Unlock()
	if ok {
		prev.Importing = true
		return prev
	}
	out := api.CostSummary{ByDay: []api.CostDay{}, ByModel: []api.CostRow{}, BySession: []api.CostRow{}, ByAccount: []api.CostRow{}, Alerts: []api.CostAlert{}, TokensSeries: api.CostTokenSeries{Granularity: granularidade(days), Points: []api.CostTokenPoint{}}, Importing: true}
	now := s.now()
	for i := days - 1; i >= 0; i-- {
		out.ByDay = append(out.ByDay, api.CostDay{Date: s.dayStart(now, i).Format("2006-01-02")})
	}
	return out
}

func clampDays(days int) int {
	if days < 1 {
		return 30
	}
	if days > 90 {
		return 90
	}
	return days
}

// flight é um cálculo de resumo em andamento (um por janela de dias). sum e err só valem depois de done fechar.
type flight struct {
	done chan struct{}
	sum  api.CostSummary
	err  error
}

// startCompute inicia (ou junta-se a) o cálculo do resumo de uma janela. O cálculo roda com contexto próprio,
// limitado por ComputeTimeout, e NÃO é cancelado quando a requisição desiste: se levasse mais que SummaryTimeout
// e fosse cancelado junto, o cache nunca esquentaria e o dashboard ficaria parcial para sempre. Ao terminar
// sem erro, o resultado vira o "último resumo bom" que as próximas chamadas devolvem.
func (s *Service) startCompute(k ckey) *flight {
	s.mu.Lock()
	if f, ok := s.flights[k]; ok {
		s.mu.Unlock()
		return f
	}
	if s.flights == nil {
		s.flights = map[ckey]*flight{}
	}
	f := &flight{done: make(chan struct{})}
	s.flights[k] = f
	s.mu.Unlock()

	fn := s.summaryFn
	if fn == nil || k.account != "" {
		fn = func(ctx context.Context, days int) (api.CostSummary, error) {
			return s.SummaryFor(ctx, days, k.account)
		}
	}
	limit := s.ComputeTimeout
	if limit <= 0 {
		limit = 60 * time.Second
	}
	go func() {
		cctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		sum, err := fn(cctx, k.days)
		s.mu.Lock()
		f.sum, f.err = sum, err
		if err == nil {
			if s.last == nil {
				s.last = map[ckey]api.CostSummary{}
			}
			s.last[k] = sum
			if s.lastAt == nil {
				s.lastAt = map[ckey]time.Time{}
			}
			s.lastAt[k] = time.Now()
		}
		delete(s.flights, k)
		s.mu.Unlock()
		close(f.done)
	}()
	return f
}

// Warm calcula o resumo da janela em segundo plano, sem esperar, para a próxima chamada já achar o cache
// pronto. O coletor chama depois de cada passada.
func (s *Service) Warm(days int) {
	s.startCompute(ckey{clampDays(days), ""})
}

func (s *Service) loc() *time.Location {
	if s.Loc != nil {
		return s.Loc
	}
	l, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return time.UTC
	}
	return l
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func tsStr(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func (s *Service) dayStart(t time.Time, back int) time.Time {
	l := t.In(s.loc())
	return time.Date(l.Year(), l.Month(), l.Day()-back, 0, 0, 0, 0, l.Location())
}

func projectOf(cwd string) string {
	if cwd == "" {
		return ""
	}
	return filepath.Base(cwd)
}

func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }

type agg struct {
	in, out, cache int64
	usd            float64
}

type foldRow struct {
	key, label, model, agent string
	project, account         string
	sessionID                *string
	a                        agg
	best                     float64
}

// fold junta linhas (chave, modelo) em uma linha por chave, ficando com o modelo mais caro.
type folder struct {
	order []string
	m     map[string]*foldRow
}

func newFolder() *folder { return &folder{m: map[string]*foldRow{}} }

func (f *folder) add(key, label string, sid *string, model, agent string, a agg) {
	f.addIn(key, label, "", sid, model, agent, a)
}

func (f *folder) addIn(key, label, project string, sid *string, model, agent string, a agg) {
	r := f.m[key]
	if r == nil {
		r = &foldRow{key: key, label: label, project: project, sessionID: sid, model: model, agent: agent, best: -1}
		f.m[key] = r
		f.order = append(f.order, key)
	}
	r.a.in += a.in
	r.a.out += a.out
	r.a.cache += a.cache
	r.a.usd += a.usd
	if a.usd > r.best || r.model == "" {
		r.best, r.model, r.agent = a.usd, model, agent
	}
}

// setAccount registra a conta (id) da linha por sessão; chave desconhecida não faz nada.
func (f *folder) setAccount(key, account string) {
	if r := f.m[key]; r != nil && account != "" {
		r.account = account
	}
}

func (f *folder) rows(limit int) []api.CostRow {
	rs := make([]*foldRow, 0, len(f.m))
	for _, k := range f.order {
		rs = append(rs, f.m[k])
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].a.usd > rs[j].a.usd })
	if limit > 0 && len(rs) > limit {
		rs = rs[:limit]
	}
	out := make([]api.CostRow, 0, len(rs))
	for _, r := range rs {
		out = append(out, api.CostRow{Key: r.key, Label: r.label, Model: r.model, Agent: r.agent, SessionID: r.sessionID, Project: r.project, Account: r.account,
			TokensIn: r.a.in, TokensOut: r.a.out, TokensCache: r.a.cache, CostUSD: round6(r.a.usd)})
	}
	return out
}

const sumCols = `SUM(m.tokens_in), SUM(m.tokens_out), SUM(m.cache_read+m.cache_write_5m+m.cache_write_1h), SUM(m.cost_usd)`

func scanAgg(sc interface{ Scan(...any) error }, pre ...any) (agg, error) {
	var a agg
	dest := append(pre, &a.in, &a.out, &a.cache, &a.usd)
	err := sc.Scan(dest...)
	return a, err
}

// nameSet são as fontes do nome de uma sessão do custo, da mais forte para a mais fraca (title é o do Podium).
type nameSet struct{ title, custom, ai, prompt string }

// labelFor: título do Podium → último customTitle do jsonl → último aiTitle → começo do 1º pedido → pasta → id.
func labelFor(n nameSet, cwd, ref string) string {
	for _, v := range []string{n.title, n.custom, n.ai, n.prompt} {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	if cwd != "" {
		return filepath.Base(cwd)
	}
	if len(ref) > 8 {
		return ref[:8]
	}
	return ref
}

// escopo monta o FROM e o filtro de conta das consultas por mensagem (alias m, com cost_link l e cost_file cf).
// A conta da mensagem é derivada na consulta: vínculo do Podium (l.account) → conta dona da pasta do arquivo de
// origem (cf.account) → sem conta (plano 66).
type escopo struct {
	from string
	and  string // " AND ..." do filtro de conta ("" = todas)
	arg  []any
}

const acctExpr = `COALESCE(l.account, cf.account)`

func escopoConta(account string) escopo {
	e := escopo{from: `cost_message m LEFT JOIN cost_link l ON l.session_ref=m.session_ref LEFT JOIN cost_file cf ON cf.path=m.src`}
	switch account {
	case "":
	case NoAccount:
		e.and = ` AND ` + acctExpr + ` IS NULL`
	default:
		e.and = ` AND ` + acctExpr + `=?`
		e.arg = []any{account}
	}
	return e
}

// args junta os argumentos da consulta com o do filtro de conta (que vem por último, depois do WHERE).
func (e escopo) args(a ...any) []any { return append(a, e.arg...) }

func accountKey(a sql.NullString) string {
	if a.Valid && a.String != "" {
		return a.String
	}
	return NoAccount
}

func accountLabel(key string) string {
	if key == NoAccount {
		return "Sem conta"
	}
	return key
}

// Summary é GET /v1/cost/summary de todas as contas. days (1–90) define a janela de by_day, by_model e by_session.
func (s *Service) Summary(ctx context.Context, days int) (api.CostSummary, error) {
	return s.SummaryFor(ctx, days, "")
}

// SummaryFor é o resumo filtrado por conta: account = id da conta, NoAccount para o que não tem conta, "" para todas.
// Filtra totais, por dia, por modelo, por sessão e os alertas de sessão; by_account lista sempre todas as contas e o
// alerta de teto do dia segue global (o teto diário é um só). Só sem filtro o dia vem dividido por conta (by_day[].by_account).
func (s *Service) SummaryFor(ctx context.Context, days int, account string) (api.CostSummary, error) {
	days = clampDays(days)
	now := s.now()
	loc := s.loc()
	todayStart := s.dayStart(now, 0)
	winStart := s.dayStart(now, days-1)
	e := escopoConta(account)
	sum := api.CostSummary{ByDay: []api.CostDay{}, ByModel: []api.CostRow{}, BySession: []api.CostRow{}, ByAccount: []api.CostRow{}, Alerts: []api.CostAlert{}, TokensSeries: api.CostTokenSeries{Granularity: "day", Points: []api.CostTokenPoint{}}}

	// por dia (hora UTC -> dia local), e por conta dentro do dia quando são todas as contas
	byDay := map[string]float64{}
	byDayAcc := map[string]map[string]float64{}
	rows, err := s.Store.reader().QueryContext(ctx, `SELECT substr(m.ts,1,13), `+acctExpr+`, SUM(m.cost_usd) FROM `+e.from+` WHERE m.ts>=?`+e.and+` GROUP BY 1, 2`,
		e.args(tsStr(winStart))...)
	if err != nil {
		return sum, err
	}
	for rows.Next() {
		var h string
		var ac sql.NullString
		var v float64
		if err := rows.Scan(&h, &ac, &v); err != nil {
			rows.Close()
			return sum, err
		}
		t, err := time.Parse("2006-01-02T15", h)
		if err != nil {
			continue
		}
		d := t.In(loc).Format("2006-01-02")
		byDay[d] += v
		if account == "" {
			if byDayAcc[d] == nil {
				byDayAcc[d] = map[string]float64{}
			}
			byDayAcc[d][accountKey(ac)] += v
		}
	}
	rows.Close()
	for i := days - 1; i >= 0; i-- {
		d := s.dayStart(now, i).Format("2006-01-02")
		day := api.CostDay{Date: d, CostUSD: round6(byDay[d])}
		if m := byDayAcc[d]; len(m) > 0 {
			day.ByAccount = make(map[string]float64, len(m))
			for k, v := range m {
				day.ByAccount[k] = round6(v)
			}
		}
		sum.ByDay = append(sum.ByDay, day)
	}
	if sum.TokensSeries, err = s.tokensSeries(ctx, days, winStart, now, e); err != nil {
		return sum, err
	}
	var tokToday sql.NullInt64
	var todayUSD float64
	if err := s.Store.reader().QueryRowContext(ctx, `SELECT COALESCE(SUM(m.cost_usd),0), SUM(m.tokens_in+m.tokens_out+m.cache_read+m.cache_write_5m+m.cache_write_1h) FROM `+e.from+` WHERE m.ts>=?`+e.and,
		e.args(tsStr(todayStart))...).Scan(&todayUSD, &tokToday); err != nil {
		return sum, err
	}
	cold, err := s.coldSum(ctx, `SELECT m.model, SUM(m.cache_write_5m), SUM(m.cache_write_1h) FROM `+e.from+` WHERE m.ts>=? AND`+coldWhere+e.and+` GROUP BY m.model`, e.args(tsStr(winStart))...)
	if err != nil {
		return sum, err
	}
	sum.Totals.ColdCacheUSD = cold
	var last7 float64
	if err := s.Store.reader().QueryRowContext(ctx, `SELECT COALESCE(SUM(m.cost_usd),0) FROM `+e.from+` WHERE m.ts>=?`+e.and, e.args(tsStr(s.dayStart(now, 6)))...).Scan(&last7); err != nil {
		return sum, err
	}
	// projeção do mês: média diária do mês até agora x dias do mês
	l := now.In(loc)
	monthStart := time.Date(l.Year(), l.Month(), 1, 0, 0, 0, 0, loc)
	var mtd float64
	if err := s.Store.reader().QueryRowContext(ctx, `SELECT COALESCE(SUM(m.cost_usd),0) FROM `+e.from+` WHERE m.ts>=?`+e.and, e.args(tsStr(monthStart))...).Scan(&mtd); err != nil {
		return sum, err
	}
	daysInMonth := time.Date(l.Year(), l.Month()+1, 0, 0, 0, 0, 0, loc).Day()
	elapsed := float64(l.Sub(monthStart)) / float64(24*time.Hour)
	if elapsed < 1 {
		elapsed = 1
	}
	proj := mtd / elapsed * float64(daysInMonth)
	sum.Totals = api.CostTotals{TodayUSD: round6(todayUSD), Last7dUSD: round6(last7), MonthProjectionUSD: round6(proj), TokensToday: tokToday.Int64, ColdCacheUSD: cold}

	// por modelo
	mrows, err := s.Store.reader().QueryContext(ctx, `SELECT m.model, m.agent, `+sumCols+` FROM `+e.from+` WHERE m.ts>=?`+e.and+` GROUP BY m.model, m.agent ORDER BY 6 DESC`, e.args(tsStr(winStart))...)
	if err != nil {
		return sum, err
	}
	for mrows.Next() {
		var model, agent string
		a, err := scanAgg(mrows, &model, &agent)
		if err != nil {
			mrows.Close()
			return sum, err
		}
		sum.ByModel = append(sum.ByModel, api.CostRow{Key: model, Label: model, Model: model, Agent: agent,
			TokensIn: a.in, TokensOut: a.out, TokensCache: a.cache, CostUSD: round6(a.usd)})
	}
	mrows.Close()

	// por conta (sempre todas as contas do período: é o cartão "Por conta")
	all := escopoConta("")
	arows, err := s.Store.reader().QueryContext(ctx, `SELECT `+acctExpr+`, `+sumCols+` FROM `+all.from+` WHERE m.ts>=? GROUP BY 1 ORDER BY 5 DESC`, tsStr(winStart))
	if err != nil {
		return sum, err
	}
	for arows.Next() {
		var ac sql.NullString
		a, err := scanAgg(arows, &ac)
		if err != nil {
			arows.Close()
			return sum, err
		}
		k := accountKey(ac)
		sum.ByAccount = append(sum.ByAccount, api.CostRow{Key: k, Label: accountLabel(k),
			TokensIn: a.in, TokensOut: a.out, TokensCache: a.cache, CostUSD: round6(a.usd)})
	}
	arows.Close()

	// por sessão
	f := newFolder()
	srows, err := s.Store.reader().QueryContext(ctx, `SELECT COALESCE(l.session_id, m.session_ref), l.session_id, COALESCE(l.title,''), MAX(COALESCE(m.cwd,'')),
		MAX(COALESCE(n.custom,'')), MAX(COALESCE(n.ai,'')), MAX(COALESCE(n.prompt,'')), MAX(COALESCE(`+acctExpr+`,'')), m.model, m.agent, `+sumCols+`
		FROM `+e.from+` LEFT JOIN cost_name n ON n.session_ref=m.session_ref
		WHERE m.ts>=?`+e.and+` GROUP BY 1, m.model, m.agent`, e.args(tsStr(winStart))...)
	if err != nil {
		return sum, err
	}
	for srows.Next() {
		var key, title, cwd, custom, ai, prompt, acct, model, agent string
		var sid sql.NullString
		a, err := scanAgg(srows, &key, &sid, &title, &cwd, &custom, &ai, &prompt, &acct, &model, &agent)
		if err != nil {
			srows.Close()
			return sum, err
		}
		var sp *string
		if sid.Valid {
			v := sid.String
			sp = &v
		}
		f.addIn(key, labelFor(nameSet{title, custom, ai, prompt}, cwd, key), projectOf(cwd), sp, model, agent, a)
		f.setAccount(key, acct)
	}
	srows.Close()
	sum.BySession = f.rows(50)

	// o teto diário é global: com filtro de conta, o alerta usa o gasto de hoje de todas as contas
	global := todayUSD
	if account != "" {
		if err := s.Store.reader().QueryRowContext(ctx, `SELECT COALESCE(SUM(cost_usd),0) FROM cost_message WHERE ts>=?`, tsStr(todayStart)).Scan(&global); err != nil {
			return sum, err
		}
	}
	sum.Alerts, err = s.alerts(ctx, now, todayStart, global, winStart, e)
	return sum, err
}

func (s *Service) alerts(ctx context.Context, now, todayStart time.Time, todayUSD float64, winStart time.Time, e escopo) ([]api.CostAlert, error) {
	out := []api.CostAlert{}
	limDay, limSess, ctxHigh := s.LimitDayUSD, s.LimitSessionUSD, s.ContextHigh
	if limDay <= 0 {
		limDay = 600
	}
	if limSess <= 0 {
		limSess = 80
	}
	if ctxHigh <= 0 {
		ctxHigh = 150_000
	}
	if todayUSD > limDay {
		out = append(out, api.CostAlert{Kind: "dia_acima_do_teto", Message: fmt.Sprintf("Gasto de hoje US$ %.2f passou do teto de US$ %.0f.", todayUSD, limDay)})
	}
	// sessão cara hoje
	rows, err := s.Store.reader().QueryContext(ctx, `SELECT COALESCE(l.session_id, m.session_ref), l.session_id, COALESCE(l.title,''), MAX(COALESCE(m.cwd,'')),
		MAX(COALESCE(n.custom,'')), MAX(COALESCE(n.ai,'')), MAX(COALESCE(n.prompt,'')), SUM(m.cost_usd)
		FROM `+e.from+` LEFT JOIN cost_name n ON n.session_ref=m.session_ref
		WHERE m.ts>=?`+e.and+` GROUP BY 1 HAVING SUM(m.cost_usd) > ? ORDER BY 8 DESC LIMIT 10`, append(e.args(tsStr(todayStart)), limSess)...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var key, title, cwd, custom, ai, prompt string
		var sid sql.NullString
		var v float64
		if err := rows.Scan(&key, &sid, &title, &cwd, &custom, &ai, &prompt, &v); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, api.CostAlert{Kind: "sessao_cara", SessionID: nullPtr(sid),
			Message: fmt.Sprintf("A sessão “%s” já gastou US$ %.2f hoje (teto por sessão: US$ %.0f).", labelFor(nameSet{title, custom, ai, prompt}, cwd, key), v, limSess)})
	}
	rows.Close()
	// contexto alto nas sessões ativas nas últimas 6 h
	refs, err := s.Store.reader().QueryContext(ctx, `SELECT DISTINCT m.session_ref FROM `+e.from+` WHERE m.ts>=?`+e.and, e.args(tsStr(now.Add(-6*time.Hour)))...)
	if err != nil {
		return nil, err
	}
	var list []string
	for refs.Next() {
		var r string
		if err := refs.Scan(&r); err != nil {
			refs.Close()
			return nil, err
		}
		list = append(list, r)
	}
	refs.Close()
	for _, ref := range list {
		var ctxTok int64
		var sid sql.NullString
		var title, custom, ai, prompt string
		err := s.Store.reader().QueryRowContext(ctx, `SELECT m.tokens_in+m.cache_read+m.cache_write_5m+m.cache_write_1h, l.session_id, COALESCE(l.title,''),
			COALESCE(n.custom,''), COALESCE(n.ai,''), COALESCE(n.prompt,'')
			FROM cost_message m LEFT JOIN cost_link l ON l.session_ref=m.session_ref LEFT JOIN cost_name n ON n.session_ref=m.session_ref
			WHERE m.session_ref=? AND m.sidechain=0 ORDER BY m.ts DESC LIMIT 1`, ref).Scan(&ctxTok, &sid, &title, &custom, &ai, &prompt)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return nil, err
		}
		if ctxTok > ctxHigh {
			out = append(out, api.CostAlert{Kind: "contexto_alto", SessionID: nullPtr(sid),
				Message: fmt.Sprintf("A sessão “%s” está com %d mil tokens de contexto: renove antes de seguir.", labelFor(nameSet{title, custom, ai, prompt}, "", ref), ctxTok/1000)})
		}
	}
	// modelo sem preço na tabela
	um, err := s.Store.reader().QueryContext(ctx, `SELECT m.model, COUNT(*) FROM `+e.from+` WHERE m.priced=0 AND m.ts>=?`+e.and+` GROUP BY m.model`, e.args(tsStr(winStart))...)
	if err != nil {
		return nil, err
	}
	for um.Next() {
		var m string
		var n int
		if err := um.Scan(&m, &n); err != nil {
			um.Close()
			return nil, err
		}
		out = append(out, api.CostAlert{Kind: "modelo_sem_preco", Message: fmt.Sprintf("O modelo %s (%d mensagens) não tem preço em prices.json: o custo aparece como zero.", m, n)})
	}
	um.Close()
	return out, nil
}

func nullPtr(n sql.NullString) *string {
	if !n.Valid {
		return nil
	}
	v := n.String
	return &v
}

func (s *Service) exists(ctx context.Context, id string) (bool, error) {
	if s.Exists != nil {
		return s.Exists(ctx, id)
	}
	var n int
	err := s.Store.reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM cost_link WHERE session_id=?`, id).Scan(&n)
	return n > 0, err
}

const treeCTE = `WITH RECURSIVE tree(sid) AS (SELECT ? UNION SELECT l.session_id FROM cost_link l JOIN tree t ON l.parent_id=t.sid WHERE l.session_id IS NOT NULL)`

// SessionCost é GET /v1/cost/sessions/{id}: a sessão e suas executoras, por modelo, executora e tarefa.
func (s *Service) SessionCost(ctx context.Context, id string) (api.SessionCost, error) {
	res := api.SessionCost{SessionID: id, ByModel: []api.CostRow{}, ByExecutor: []api.CostRow{}, ByTask: []api.CostRow{}}
	ok, err := s.exists(ctx, id)
	if err != nil {
		return res, err
	}
	if !ok {
		return res, ErrNotFound
	}
	// executoras (todas as sessões da árvore, mesmo sem mensagens: aparecem com zeros)
	exec := newFolder()
	lrows, err := s.Store.reader().QueryContext(ctx, treeCTE+` SELECT l.session_id, MAX(COALESCE(l.title,'')), MAX(COALESCE(n.custom,'')), MAX(COALESCE(n.ai,'')), MAX(COALESCE(n.prompt,''))
		FROM cost_link l LEFT JOIN cost_name n ON n.session_ref=l.session_ref WHERE l.session_id IN (SELECT sid FROM tree) GROUP BY l.session_id`, id)
	if err != nil {
		return res, err
	}
	titles := map[string]nameSet{}
	for lrows.Next() {
		var sid string
		var ns nameSet
		if err := lrows.Scan(&sid, &ns.title, &ns.custom, &ns.ai, &ns.prompt); err != nil {
			lrows.Close()
			return res, err
		}
		titles[sid] = ns
	}
	lrows.Close()
	for sid, t := range titles {
		v := sid
		exec.add(sid, labelFor(t, "", sid), &v, "", "", agg{})
	}
	erows, err := s.Store.reader().QueryContext(ctx, treeCTE+` SELECT l.session_id, m.model, m.agent, `+sumCols+`
		FROM cost_message m JOIN cost_link l ON l.session_ref=m.session_ref WHERE l.session_id IN (SELECT sid FROM tree) GROUP BY 1, 2, 3`, id)
	if err != nil {
		return res, err
	}
	models := map[string]*agg{}
	modelAgent := map[string]string{}
	for erows.Next() {
		var sid, model, agent string
		a, err := scanAgg(erows, &sid, &model, &agent)
		if err != nil {
			erows.Close()
			return res, err
		}
		v := sid
		exec.add(sid, labelFor(titles[sid], "", sid), &v, model, agent, a)
		m := models[model]
		if m == nil {
			m = &agg{}
			models[model] = m
			modelAgent[model] = agent
		}
		m.in += a.in
		m.out += a.out
		m.cache += a.cache
		m.usd += a.usd
		res.TotalUSD += a.usd
	}
	erows.Close()
	res.TotalUSD = round6(res.TotalUSD)
	res.ByExecutor = exec.rows(0)
	mf := newFolder()
	for m, a := range models {
		mf.add(m, m, nil, m, modelAgent[m], *a)
	}
	res.ByModel = mf.rows(0)

	// por tarefa: o título que a sessão tinha quando a mensagem foi gerada
	tf := newFolder()
	trows, err := s.Store.reader().QueryContext(ctx, treeCTE+` SELECT COALESCE(
		  (SELECT t.title FROM cost_title t WHERE t.session_ref=m.session_ref AND t.seen_at<=m.ts ORDER BY t.seen_at DESC LIMIT 1),
		  (SELECT t.title FROM cost_title t WHERE t.session_ref=m.session_ref ORDER BY t.seen_at ASC LIMIT 1),
		  NULLIF(l.title,''), '(sem título)') AS task, m.model, m.agent, `+sumCols+`
		FROM cost_message m JOIN cost_link l ON l.session_ref=m.session_ref WHERE l.session_id IN (SELECT sid FROM tree) GROUP BY 1, 2, 3`, id)
	if err != nil {
		return res, err
	}
	for trows.Next() {
		var task, model, agent string
		a, err := scanAgg(trows, &task, &model, &agent)
		if err != nil {
			trows.Close()
			return res, err
		}
		tf.add(task, task, nil, model, agent, a)
	}
	trows.Close()
	res.ByTask = tf.rows(0)
	if err := s.sessionCold(ctx, id, &res); err != nil {
		return res, err
	}
	return res, nil
}

// SessionStats traz, para o objeto Session do plano 01, o custo só da sessão (sem executoras) e o
// contexto atual (tokens da última mensagem da sessão principal).
func (s *Service) SessionStats(ctx context.Context, sessionID string) (costUSD float64, contextTokens int64, err error) {
	err = s.Store.reader().QueryRowContext(ctx, `SELECT COALESCE(SUM(m.cost_usd),0) FROM cost_message m JOIN cost_link l ON l.session_ref=m.session_ref WHERE l.session_id=?`, sessionID).Scan(&costUSD)
	if err != nil {
		return
	}
	var c sql.NullInt64
	err = s.Store.reader().QueryRowContext(ctx, `SELECT m.tokens_in+m.cache_read+m.cache_write_5m+m.cache_write_1h FROM cost_message m JOIN cost_link l ON l.session_ref=m.session_ref
		WHERE l.session_id=? AND m.sidechain=0 ORDER BY m.ts DESC LIMIT 1`, sessionID).Scan(&c)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return round6(costUSD), c.Int64, err
}

// UpdateEvent monta o evento cost.updated de uma sessão da transcrição (ok=false se não é sessão do Podium).
func (s *Service) UpdateEvent(ctx context.Context, sessionRef string) (api.CostUpdatedData, bool, error) {
	var sid sql.NullString
	err := s.Store.reader().QueryRowContext(ctx, `SELECT session_id FROM cost_link WHERE session_ref=?`, sessionRef).Scan(&sid)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !sid.Valid) {
		return api.CostUpdatedData{}, false, nil
	}
	if err != nil {
		return api.CostUpdatedData{}, false, err
	}
	c, _, err := s.SessionStats(ctx, sid.String)
	if err != nil {
		return api.CostUpdatedData{}, false, err
	}
	var today float64
	if err := s.Store.reader().QueryRowContext(ctx, `SELECT COALESCE(SUM(cost_usd),0) FROM cost_message WHERE ts>=?`, tsStr(s.dayStart(s.now(), 0))).Scan(&today); err != nil {
		return api.CostUpdatedData{}, false, err
	}
	return api.CostUpdatedData{SessionID: sid.String, CostUSD: c, TodayUSD: round6(today)}, true, nil
}

// LinkSession registra a ligação transcrição -> sessão do Podium (o gerenciador de sessões chama ao abrir,
// retomar ou renomear). parentID é a orquestradora (vazio = raiz).
func (s *Store) LinkSession(sessionRef, sessionID, parentID, account, title string) error {
	_, err := s.DB.Exec(`INSERT INTO cost_link(session_ref,session_id,parent_id,account,title) VALUES (?,?,NULLIF(?,''),NULLIF(?,''),NULLIF(?,''))
		ON CONFLICT(session_ref) DO UPDATE SET session_id=excluded.session_id, parent_id=COALESCE(excluded.parent_id, cost_link.parent_id),
		  account=COALESCE(excluded.account, cost_link.account), title=COALESCE(excluded.title, cost_link.title)`, sessionRef, sessionID, parentID, account, title)
	return err
}

// RecordTitle registra um título (tarefa) da sessão a partir de agora (igual ao anterior não repete).
func (s *Store) RecordTitle(sessionRef, title string, at time.Time) error {
	var last sql.NullString
	err := s.DB.QueryRow(`SELECT title FROM cost_title WHERE session_ref=? ORDER BY seen_at DESC LIMIT 1`, sessionRef).Scan(&last)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if strings.TrimSpace(title) == "" || (last.Valid && last.String == title) {
		return nil
	}
	_, err = s.DB.Exec(`INSERT OR IGNORE INTO cost_title(session_ref,title,seen_at) VALUES (?,?,?)`, sessionRef, title, tsStr(at))
	return err
}
