package fake

import (
	"fmt"
	"path/filepath"
	"sort"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// IDs fixos (UUID v7 válidos) para o cliente poder referenciar as amostras de exemplo.
const (
	IDOrqA  = "019357a0-0000-7000-8000-00000000a001" // Revisão pós-Core (orquestradora, ativa)
	IDOrqB  = "019357a0-0000-7000-8000-00000000b001" // Câmeras da Filial A (orquestradora, precisa de você)
	IDOrqC  = "019357a0-0000-7000-8000-00000000c001" // Plataforma de agentes (orquestradora, ativa)
	IDKidA1 = "019357a0-0000-7000-8000-00000000a101" // 04a · migrations
	IDKidA2 = "019357a0-0000-7000-8000-00000000a102" // 04b · testes de contrato
	IDKidA3 = "019357a0-0000-7000-8000-00000000a103" // 04c · deploy do Painel (precisa de você)
	IDKidA4 = "019357a0-0000-7000-8000-00000000a104" // 04d · documentação (Codex, encerrada)
	IDKidB1 = "019357a0-0000-7000-8000-00000000b101" // br1 · detector da loja 2
	IDKidB2 = "019357a0-0000-7000-8000-00000000b102" // br2 · calibração das câmeras
	IDSolo1 = "019357a0-0000-7000-8000-000000000101" // Login do contador-de-fluxo (parada)
	IDSolo2 = "019357a0-0000-7000-8000-000000000102" // Roteiro do vídeo curto (encerrada)
	IDSolo3 = "019357a0-0000-7000-8000-000000000103" // Importar clientes do ERP (pede para orquestrar)

	IDQueueKidA3 = "019357a0-0000-7000-8000-00000000f001"
	IDQueueOrqB  = "019357a0-0000-7000-8000-00000000f002"
	IDQueueSolo3 = "019357a0-0000-7000-8000-00000000f003"
	IDQueueBaixo = "019357a0-0000-7000-8000-00000000f004" // aprovação de risco baixo (só leitura)
	IDQueueAlto  = "019357a0-0000-7000-8000-00000000f005" // aprovação de risco alto (destrutiva)
	IDQueueExp   = "019357a0-0000-7000-8000-00000000f006" // pedido que expirou (negado)
)

// AccountEsgotada é uma conta de teste que só existe no fake: 5 h em 100 %, para exercitar o 429.
const AccountEsgotada = "esgotada"

type costInfo struct {
	tokens int64 // total em tokens
	tasks  []taskCost
}

type taskCost struct {
	label string
	usd   float64
}

type state struct {
	sessions []*api.Session // ordem de exibição
	costs    map[string]costInfo
	queue    []*api.QueueItem
	accounts []*api.Account
	history  []api.HistoryItem
	pastDays []api.CostDay
	summary  map[string]string              // resumo por sessão encerrada
	removed  map[string]api.WorktreeRemoved // worktrees já removidos (plano 08)
}

func ptr[T any](v T) *T { return &v }

func ts(ago time.Duration) string { return time.Now().UTC().Add(-ago).Format(time.RFC3339) }

// fut é um instante no futuro (prazo de expiração dos pedidos pendentes).
func fut(in time.Duration) *string { s := time.Now().UTC().Add(in).Format(time.RFC3339); return &s }

func seed() *state {
	st := &state{costs: map[string]costInfo{}, summary: map[string]string{}, removed: map[string]api.WorktreeRemoved{}}
	add := func(id, title, sub, area, agent, model, effort, acct, folder, status string, orq bool, parent *string, ctx int64, usd float64, tok int64, age time.Duration) {
		s := &api.Session{
			ID: id, Title: title, Subtitle: sub, Area: area, Agent: agent, Model: model, Effort: effort,
			Account: acct, Folder: folder, Status: status, Orchestrator: orq, Skills: true, ParentID: parent,
			ContextTokens: ctx, CostUSD: usd, CreatedAt: ts(age), UpdatedAt: ts(age / 4),
		}
		if status == api.StatusEncerrada {
			s.EndedAt = ptr(ts(12 * time.Minute))
		}
		st.sessions = append(st.sessions, s)
		st.costs[id] = costInfo{tokens: tok * 1000}
	}
	const (
		opus   = "claude-opus-5-5"
		sonnet = "claude-sonnet-5-5"
		haiku  = "claude-haiku-5-5"
		codex  = "gpt-6.2-astra"
	)
	core := "/Users/voce/projetos/api"
	cam := "/Users/voce/projetos/lojas"
	pessoal := "/Users/voce/projetos"

	add(IDOrqA, "Revisão pós-Core", "Plano 04, quatro frentes", api.AreaTrabalho, api.AgentClaude, opus, api.EffortHigh, "trabalho", core, api.StatusAtiva, true, nil, 128000, 3.92, 412, 3*time.Hour)
	add(IDOrqB, "Câmeras da Filial A", "Detector da loja 2", api.AreaTrabalho, api.AgentClaude, opus, api.EffortXHigh, "trabalho", cam, api.StatusPrecisaVoce, true, nil, 86000, 2.47, 268, 5*time.Hour)
	add(IDOrqC, "Plataforma de agentes", "Esta conversa", api.AreaPessoal, api.AgentClaude, sonnet, api.EffortHigh, "principal", pessoal+"/podium", api.StatusAtiva, true, nil, 142000, 2.10, 1240, 8*time.Hour)
	add(IDSolo3, "Importar clientes do ERP", "Pede para orquestrar", api.AreaPessoal, api.AgentClaude, sonnet, api.EffortMedium, "pessoal", pessoal+"/erp", api.StatusPrecisaVoce, false, nil, 52000, 0.38, 95, 40*time.Minute)
	add(IDSolo1, "Login do contador-de-fluxo", "Sessão normal", api.AreaPessoal, api.AgentClaude, haiku, api.EffortLow, "pessoal", pessoal+"/contador-de-fluxo", api.StatusParada, false, nil, 18000, 0.04, 42, 3*time.Hour)
	add(IDSolo2, "Roteiro do vídeo curto", "Terminou há 12 min", api.AreaPessoal, api.AgentClaude, sonnet, api.EffortMedium, "pessoal", pessoal+"/youtube", api.StatusEncerrada, false, nil, 31000, 0.29, 77, 2*time.Hour)

	a, b := ptr(IDOrqA), ptr(IDOrqB)
	add(IDKidA1, "04a · migrations", "Migration 0041", api.AreaTrabalho, api.AgentClaude, sonnet, api.EffortMedium, "trabalho", core, api.StatusAtiva, false, a, 64000, 0.84, 318, 14*time.Minute)
	add(IDKidA2, "04b · testes de contrato", "CI verde · PR #812", api.AreaTrabalho, api.AgentClaude, sonnet, api.EffortMedium, "trabalho", core, api.StatusAtiva, false, a, 40000, 0.31, 121, 9*time.Minute)
	add(IDKidA3, "04c · deploy do Painel", "Pede aprovação", api.AreaTrabalho, api.AgentClaude, sonnet, api.EffortLow, "trabalho", core, api.StatusPrecisaVoce, false, a, 22000, 0.12, 44, 4*time.Minute)
	add(IDKidA4, "04d · documentação", "CI verde · PR #813", api.AreaTrabalho, api.AgentCodex, codex, api.EffortMedium, "codex", core, api.StatusEncerrada, false, a, 12000, 0.05, 19, 6*time.Minute)
	add(IDKidB1, "br1 · detector da loja 2", "Rodando", api.AreaTrabalho, api.AgentClaude, sonnet, api.EffortMedium, "trabalho", cam, api.StatusAtiva, false, b, 14000, 0.09, 36, 30*time.Minute)
	add(IDKidB2, "br2 · calibração das câmeras", "Rodando", api.AreaTrabalho, api.AgentClaude, haiku, api.EffortLow, "trabalho", cam, api.StatusAtiva, false, b, 36000, 0.22, 88, 50*time.Minute)

	st.costs[IDOrqA] = costInfo{tokens: 412000, tasks: []taskCost{{"Ler README e montar o plano 04", 1.46}, {"Delegar e acompanhar as frentes", 1.88}, {"Revisar PRs #812 e #813", 0.58}}}
	st.costs[IDOrqB] = costInfo{tokens: 268000, tasks: []taskCost{{"Mapear as frentes de Filial A", 0.91}, {"Acompanhar br1 e br2", 1.56}}}

	st.queue = []*api.QueueItem{
		{ID: IDQueueKidA3, SessionID: IDKidA3, Kind: api.QueueAprovacao, Command: "docker compose up -d painel", Risk: api.RiscoMedio,
			Preview: "Sobe 1 container em homologação. Reversível com docker compose down.", Status: api.QueuePendente, CreatedAt: ts(3 * time.Minute), ExpiresAt: fut(27 * time.Minute)},
		{ID: IDQueueOrqB, SessionID: IDOrqB, Kind: api.QueuePergunta, Command: "Qual loja calibrar primeiro: loja 2 ou loja 3?", Risk: api.RiscoBaixo,
			Preview: "Pergunta aberta da orquestradora; a resposta define a ordem das executoras.", Status: api.QueuePendente, CreatedAt: ts(10 * time.Minute)},
		{ID: IDQueueSolo3, SessionID: IDSolo3, Kind: api.QueuePedidoOrquestradora, Command: "Preciso abrir 12 executoras para importar a base por lotes (o limite é 8). Posso passar do limite?", Risk: api.RiscoBaixo,
			Preview: "A orquestradora pede uma decisão sua. Aprovar não executa comando: só responde a ela, que decide o que fazer.", Status: api.QueuePendente, CreatedAt: ts(5 * time.Minute)},
		{ID: IDQueueBaixo, SessionID: IDKidA3, Kind: api.QueueAprovacao, Command: "git -C /Users/voce/projetos/api status", Risk: api.RiscoBaixo,
			Preview: "Só lê: mostra os arquivos alterados. Não muda nada.", Status: api.QueuePendente, CreatedAt: ts(2 * time.Minute), ExpiresAt: fut(28 * time.Minute)},
		{ID: IDQueueAlto, SessionID: IDKidA3, Kind: api.QueueAprovacao, Command: "rm -rf node_modules dist && git push --force origin feat/painel", Risk: api.RiscoAlto,
			Preview: "Apaga as pastas node_modules e dist e reescreve a branch feat/painel no servidor. Não dá para desfazer.", Status: api.QueuePendente, CreatedAt: ts(1 * time.Minute), ExpiresAt: fut(29 * time.Minute)},
		{ID: IDQueueExp, SessionID: IDSolo3, Kind: api.QueueAprovacao, Command: "curl -s https://api.erp.example.com/Api/v3/pedidos/vendas", Risk: api.RiscoMedio,
			Preview: "Consulta a API do ERP pela rede. Não grava nada local.", Status: api.QueueNegado, Reason: "expirou", CreatedAt: ts(50 * time.Minute), ExpiresAt: ptr(ts(20 * time.Minute)), DecidedAt: ptr(ts(20 * time.Minute))},
	}

	win := func(p float64, h time.Duration) api.QuotaWindow {
		r := time.Now().UTC().Add(h).Format(time.RFC3339)
		return api.QuotaWindow{UsedPct: p, ResetsAt: &r}
	}
	acc := func(id, name, provider string, p5, p7 float64) *api.Account {
		return &api.Account{ID: id, Name: name, Provider: provider, Window5h: win(p5, 90*time.Minute), Window7d: win(p7, 4*24*time.Hour),
			Quota: api.QuotaOK, UpdatedAt: ts(2 * time.Minute), Login: api.LoginOK, Folder: api.FolderDefault}
	}
	st.accounts = []*api.Account{
		acc("principal", "Principal", api.ProviderAnthropic, 62, 31),
		acc("pessoal", "Pessoal", api.ProviderAnthropic, 15, 8),
		acc("trabalho", "Trabalho", api.ProviderAnthropic, 40, 22),
		acc("codex", "Codex", api.ProviderOpenAI, 20, 10),
		acc(AccountEsgotada, "Conta de teste (esgotada)", api.ProviderAnthropic, 100, 55),
	}
	st.accounts[1].Quota = api.QuotaDegradada // exemplo de cota vinda do cache

	for i, v := range []float64{31.2, 44.8, 58.3, 39.1, 52.7, 47.4} {
		d := time.Now().In(localZone()).AddDate(0, 0, -(6 - i))
		st.pastDays = append(st.pastDays, api.CostDay{Date: d.Format("2006-01-02"), CostUSD: v})
	}

	seedGit(st)

	st.summary[IDSolo2] = "Roteiro do short fechado; falta só a narração. Decisão: título curto, até 40 caracteres."
	st.summary[IDKidA4] = "README e runbook do Core atualizados com a migration 0041; PR #813 aberto."
	st.history = []api.HistoryItem{
		{SessionID: "019357a0-0000-7000-8000-00000000d001", Title: "Importar planilha de produtos", Area: api.AreaPessoal, Agent: api.AgentClaude, Model: sonnet, Account: "pessoal",
			Summary: ptr("Cruzou fotos por SKU com o ERP; falta rodar o lote 3. Decisão: nome do arquivo = SKU."), ContextTokens: 96000, CostUSD: 1.12, EndedAt: ts(20 * time.Hour)},
		{SessionID: "019357a0-0000-7000-8000-00000000d002", Title: "Deploy do agente web", Area: api.AreaTrabalho, Agent: api.AgentClaude, Model: opus, Account: "trabalho",
			Summary: ptr("Deploy em produção concluído e verificado; rollback documentado."), ContextTokens: 118000, CostUSD: 2.31, EndedAt: ts(23 * time.Hour)},
	}
	return st
}

func localZone() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.UTC
}

func (st *state) account(id string) *api.Account {
	for _, a := range st.accounts {
		if a.ID == id {
			return a
		}
	}
	return nil
}

func (st *state) session(id string) *api.Session {
	for _, s := range st.sessions {
		if s.ID == id {
			return s
		}
	}
	return nil
}

func (st *state) item(id string) *api.QueueItem {
	for _, q := range st.queue {
		if q.ID == id {
			return q
		}
	}
	return nil
}

func (st *state) children(id string) []*api.Session {
	var out []*api.Session
	for _, s := range st.sessions {
		if s.ParentID != nil && *s.ParentID == id {
			out = append(out, s)
		}
	}
	return out
}

func (st *state) tree(s *api.Session) api.TreeNode {
	n := api.TreeNode{Session: *s, Children: []api.TreeNode{}}
	for _, c := range st.children(s.ID) {
		n.Children = append(n.Children, st.tree(c))
	}
	return n
}

// split reparte o total de tokens de uma sessão em entrada, saída e cache (20/10/70 %).
func split(total int64) (in, out, cache int64) {
	in, out = total*20/100, total*10/100
	return in, out, total - in - out
}

func (st *state) row(s *api.Session) api.CostRow {
	in, out, cache := split(st.costs[s.ID].tokens)
	return api.CostRow{Key: s.ID, Label: s.Title, Model: s.Model, Agent: s.Agent, SessionID: ptr(s.ID), Project: projeto(s.Folder),
		TokensIn: in, TokensOut: out, TokensCache: cache, CostUSD: s.CostUSD}
}

func (st *state) todayUSD() float64 {
	var t float64
	for _, s := range st.sessions {
		t += s.CostUSD
	}
	return t
}

func (st *state) tokensToday() int64 {
	var t int64
	for _, s := range st.sessions {
		t += st.costs[s.ID].tokens
	}
	return t
}

func modelRows(rows []api.CostRow) []api.CostRow {
	idx := map[string]int{}
	var out []api.CostRow
	for _, r := range rows {
		i, ok := idx[r.Model]
		if !ok {
			idx[r.Model] = len(out)
			out = append(out, api.CostRow{Key: r.Model, Label: r.Model, Model: r.Model, Agent: r.Agent})
			i = len(out) - 1
		}
		out[i].TokensIn += r.TokensIn
		out[i].TokensOut += r.TokensOut
		out[i].TokensCache += r.TokensCache
		out[i].CostUSD += r.CostUSD
	}
	return out
}

// dayRange devolve exatamente n dias (do mais antigo ao de hoje). Os 6 dias anteriores a hoje vêm de pastDays;
// os mais antigos, de uma fórmula fixa (determinística, para o teste comparar tela e API).
func (st *state) dayRange(n int, today float64) []api.CostDay {
	out := make([]api.CostDay, 0, n)
	now := time.Now().In(localZone())
	for i := n - 1; i >= 1; i-- {
		v := 20 + float64((i*37)%29) + float64(i%5)/10
		if i <= len(st.pastDays) {
			v = st.pastDays[len(st.pastDays)-i].CostUSD
		}
		out = append(out, api.CostDay{Date: now.AddDate(0, 0, -i).Format("2006-01-02"), CostUSD: v})
	}
	return append(out, api.CostDay{Date: now.Format("2006-01-02"), CostUSD: today})
}

// costSummary segue o contrato do daemon real (plano 66): account "" = todas, api.CostNoAccount = sem conta, senão o id.
// As sessões do fake sempre têm conta; os dias antigos são divididos entre as contas na proporção do gasto de hoje.
func (st *state) costSummary(n int, account string) api.CostSummary {
	// custo de hoje por conta, na ordem das sessões (determinístico)
	byAcc := map[string]float64{}
	tokAcc := map[string]int64{}
	var order []string
	for _, s := range st.sessions {
		k := s.Account
		if k == "" {
			k = api.CostNoAccount
		}
		if _, ok := byAcc[k]; !ok {
			order = append(order, k)
		}
		byAcc[k] += s.CostUSD
		tokAcc[k] += st.costs[s.ID].tokens
	}
	sort.SliceStable(order, func(i, j int) bool { return byAcc[order[i]] > byAcc[order[j]] })
	totalToday := st.todayUSD()
	share := func(k string) float64 {
		if totalToday <= 0 {
			return 1 / float64(max(1, len(order)))
		}
		return byAcc[k] / totalToday
	}
	keep := func(s *api.Session) bool {
		if account == "" {
			return true
		}
		k := s.Account
		if k == "" {
			k = api.CostNoAccount
		}
		return k == account
	}
	var sessions []*api.Session
	for _, s := range st.sessions {
		if keep(s) {
			sessions = append(sessions, s)
		}
	}
	var today float64
	var tokens int64
	for _, s := range sessions {
		today += s.CostUSD
		tokens += st.costs[s.ID].tokens
	}
	days := st.dayRange(n, totalToday)
	for i := range days {
		total := days[i].CostUSD
		if account == "" {
			days[i].ByAccount = map[string]float64{}
			for _, k := range order {
				if v := total * share(k); v > 0 {
					days[i].ByAccount[k] = v
				}
			}
		} else if _, ok := byAcc[account]; ok {
			days[i].CostUSD = total * share(account)
		} else {
			days[i].CostUSD = 0
		}
	}
	if account != "" {
		days[len(days)-1].CostUSD = today // hoje é exato (o fake soma as sessões)
	}
	var week float64
	for _, d := range days[max(0, len(days)-7):] {
		week += d.CostUSD
	}
	rows := []api.CostRow{}
	for _, s := range sessions {
		r := st.row(s)
		r.Account = s.Account
		rows = append(rows, r)
	}
	byAccount := []api.CostRow{}
	for _, k := range order {
		in, out, cache := split(tokAcc[k])
		label := k
		if k == api.CostNoAccount {
			label = "Sem conta"
		}
		byAccount = append(byAccount, api.CostRow{Key: k, Label: label, TokensIn: in, TokensOut: out, TokensCache: cache, CostUSD: byAcc[k]})
	}
	alerts := []api.CostAlert{}
	for _, s := range sessions {
		if s.ContextTokens >= 100000 && s.Status != api.StatusEncerrada {
			alerts = append(alerts, api.CostAlert{Kind: "contexto_alto", SessionID: ptr(s.ID),
				Message: fmt.Sprintf("A sessão “%s” está com %d mil tokens de contexto: renove antes de seguir.", s.Title, s.ContextTokens/1000)})
		}
		if s.CostUSD >= 3.5 {
			alerts = append(alerts, api.CostAlert{Kind: "sessao_cara", SessionID: ptr(s.ID),
				Message: fmt.Sprintf("A sessão “%s” já gastou US$ %.2f hoje.", s.Title, s.CostUSD)})
		}
	}
	alerts = append(alerts, api.CostAlert{Kind: "modelo_sem_preco",
		Message: "O modelo modelo-novo-x (3 mensagens) não tem preço em prices.json: o custo aparece como zero."})
	return api.CostSummary{
		Totals:       api.CostTotals{TodayUSD: today, Last7dUSD: week, MonthProjectionUSD: week / 7 * 30, TokensToday: tokens, ColdCacheUSD: round2(week * 0.18)},
		ByDay:        days,
		ByModel:      modelRows(rows),
		BySession:    rows,
		ByAccount:    byAccount,
		Alerts:       alerts,
		TokensSeries: tokensSeries(days, n, account, tokens),
	}
}

// tokensSeries (plano 39) monta a série de tokens do fake: por dia (US$ x 40 mil tokens por US$, dividido entre as contas
// pela conta do dia) ou, em "Hoje" (n=1), por hora até a hora atual. Tipos e modelos seguem proporções fixas.
func tokensSeries(days []api.CostDay, n int, account string, hoje int64) api.CostTokenSeries {
	now := time.Now().In(localZone())
	modelos := []struct {
		id string
		pc int64
	}{{"claude-opus-5-5", 55}, {"claude-sonnet-5-5", 35}, {"claude-haiku-5-5", 10}}
	ponto := func(t string, total int64, contas map[string]int64) api.CostTokenPoint {
		p := api.CostTokenPoint{T: t, ByAccount: map[string]int64{}, ByModel: map[string]int64{}}
		p.ByType = api.CostTokenTypes{Input: total * 6 / 100, CacheRead: total * 80 / 100, CacheWrite: total * 9 / 100}
		p.ByType.Output = total - p.ByType.Input - p.ByType.CacheRead - p.ByType.CacheWrite
		for k, v := range contas {
			if v > 0 {
				p.ByAccount[k] = v
			}
		}
		for _, m := range modelos {
			if v := total * m.pc / 100; v > 0 {
				p.ByModel[m.id] = v
			}
		}
		return p
	}
	if n == 1 {
		out := api.CostTokenSeries{Granularity: "hour", Points: []api.CostTokenPoint{}}
		var pesos int64
		for h := 0; h <= now.Hour(); h++ {
			pesos += int64(h%5 + 1)
		}
		for h := 0; h <= now.Hour(); h++ {
			total := hoje * int64(h%5+1) / pesos
			conta := account
			if conta == "" {
				conta = "principal"
			}
			out.Points = append(out.Points, ponto(now.Format("2006-01-02")+fmt.Sprintf("T%02d", h), total, map[string]int64{conta: total}))
		}
		return out
	}
	out := api.CostTokenSeries{Granularity: "day", Points: []api.CostTokenPoint{}}
	for _, d := range days {
		contas := map[string]int64{}
		var total int64
		if len(d.ByAccount) > 0 {
			for k, v := range d.ByAccount {
				contas[k] = int64(v * 40000)
				total += contas[k]
			}
		} else {
			total = int64(d.CostUSD * 40000)
			k := account
			if k == "" {
				k = "principal"
			}
			contas[k] = total
		}
		out.Points = append(out.Points, ponto(d.Date, total, contas))
	}
	return out
}

func (st *state) sessionCost(s *api.Session) api.SessionCost {
	all := []api.CostRow{st.row(s)}
	exec := []api.CostRow{}
	for _, c := range st.children(s.ID) {
		r := st.row(c)
		all = append(all, r)
		exec = append(exec, r)
	}
	var total float64
	for _, r := range all {
		total += r.CostUSD
	}
	tasks := []api.CostRow{}
	if info := st.costs[s.ID]; len(info.tasks) > 0 {
		for i, t := range info.tasks {
			tasks = append(tasks, api.CostRow{Key: fmt.Sprintf("tarefa-%d", i+1), Label: t.label, Model: s.Model, Agent: s.Agent, CostUSD: t.usd})
		}
	} else {
		tasks = append(tasks, api.CostRow{Key: "tarefa-1", Label: s.Title, Model: s.Model, Agent: s.Agent, CostUSD: s.CostUSD})
	}
	// Plano 110: cache frio e próximo turno fixos (determinísticos) no fake.
	return api.SessionCost{SessionID: s.ID, TotalUSD: total, ByModel: modelRows(all), ByExecutor: exec, ByTask: tasks,
		ColdCacheUSD: round2(total * 0.2), LastUse: time.Now().Add(-90 * time.Second).UTC().Format("2006-01-02T15:04:05.000Z"), CacheTTLSeconds: 300,
		NextTurn: &api.NextTurnEstimate{WarmUSD: 0.02, ColdUSD: 0.25}}
}

func (st *state) historyAll() []api.HistoryItem {
	var out []api.HistoryItem
	for _, s := range st.sessions {
		if s.Status == api.StatusEncerrada && s.EndedAt != nil {
			var sum *string
			if v := st.summary[s.ID]; v != "" {
				sum = ptr(v)
			}
			out = append(out, api.HistoryItem{SessionID: s.ID, Title: s.Title, Area: s.Area, Agent: s.Agent, Model: s.Model, Account: s.Account,
				Summary: sum, Orchestrator: s.Orchestrator, ContextTokens: s.ContextTokens, CostUSD: s.CostUSD, EndedAt: *s.EndedAt})
		}
	}
	return append(out, st.history...)
}

// seedGit dá estado de git às sessões de exemplo (plano 08): worktree sujo, com PR e checks, mergeado e removível,
// degradado (gh fora do ar) e sessões sem git. As demais ficam com git null, como pasta que não é repositório.
func seedGit(st *state) {
	pr := func(n int, state, checks string, total, failing, pending int) *api.GitPR {
		return &api.GitPR{Number: n, State: state, URL: fmt.Sprintf("https://github.com/exemplo/repo/pull/%d", n),
			Checks: api.GitChecks{State: checks, Total: total, Failing: failing, Pending: pending}}
	}
	set := func(id string, g *api.GitState) { st.session(id).Git = g }
	// dentro de worktree: a pasta da sessão é o próprio worktree
	for _, id := range []string{IDKidA1, IDKidA2, IDKidA4} {
		s := st.session(id)
		slug := map[string]string{IDKidA1: "04a-migrations", IDKidA2: "04b-testes-de-contrato", IDKidA4: "04d-documentacao"}[id]
		s.Folder = s.Folder + "/.claude/worktrees/" + slug
	}
	mk := func(id, slug string, g *api.GitState) {
		s := st.session(id)
		g.Branch = "podium/" + slug
		g.Worktree = &api.GitWorktree{Path: s.Folder, Branch: g.Branch, Blockers: []string{}}
		set(id, g)
	}
	mk(IDKidA1, "04a-migrations", &api.GitState{Ahead: 2, Dirty: 3})
	mk(IDKidA2, "04b-testes-de-contrato", &api.GitState{Ahead: 1, PR: pr(812, api.PRAberto, api.ChecksOK, 6, 0, 0)})
	mk(IDKidA4, "04d-documentacao", &api.GitState{PR: pr(813, api.PRMergeado, api.ChecksOK, 6, 0, 0)})
	set(IDKidA3, &api.GitState{Branch: "feat/deploy-painel", Ahead: 3, Behind: 1, PR: pr(814, api.PRAberto, api.ChecksFalhando, 6, 2, 1)})
	degr := "gh não respondeu (tempo esgotado); mostrando só o que o git local sabe"
	set(IDKidB1, &api.GitState{Branch: "feat/detector-loja-2", Ahead: 1, Dirty: 1, Degradado: &degr})
	set(IDOrqA, &api.GitState{Branch: "main"})
	set(IDOrqC, &api.GitState{Branch: "feat/plano-08-git", Ahead: 4, Dirty: 2, PR: pr(9, api.PRAberto, api.ChecksPendente, 4, 0, 2)})
	set(IDSolo1, &api.GitState{Branch: "main", Behind: 2, Dirty: 1})
	for _, x := range st.sessions {
		refreshWorktree(x)
	}
}

// refreshWorktree recalcula se o worktree pode ser removido e por quê (sessão encerrada, limpo e mergeado).
func refreshWorktree(x *api.Session) {
	if x.Git == nil || x.Git.Worktree == nil {
		return
	}
	g := x.Git
	b := []string{}
	if x.Status != api.StatusEncerrada {
		b = append(b, "a sessão ainda está ativa")
	}
	if g.Dirty > 0 {
		b = append(b, fmt.Sprintf("%d arquivo(s) com alterações não commitadas", g.Dirty))
	}
	switch {
	case g.PR != nil && g.PR.State != api.PRMergeado:
		b = append(b, fmt.Sprintf("o PR #%d ainda não foi mergeado", g.PR.Number))
	case g.PR == nil && g.Ahead > 0:
		b = append(b, fmt.Sprintf("%d commit(s) da branch ainda não estão na main", g.Ahead))
	}
	g.Worktree.Blockers = b
	g.Worktree.Removable = len(b) == 0
}

// decorate recalcula os campos derivados das sessões (plano 16): children_active das orquestradoras e
// cost_total_usd (própria + descendentes, uma vez cada), como o daemon real.
func (st *state) decorate() {
	filhas := map[string][]*api.Session{}
	for _, x := range st.sessions {
		if x.ParentID != nil {
			filhas[*x.ParentID] = append(filhas[*x.ParentID], x)
		}
	}
	for _, x := range st.sessions {
		if x.Mode == "" {
			x.Mode = api.ModeTerminal
		}
		x.ChildrenActive = 0
		if x.Orchestrator {
			for _, f := range filhas[x.ID] {
				if f.Status == api.StatusAtiva {
					x.ChildrenActive++
				}
			}
		}
		visto := map[string]bool{x.ID: true}
		soma, fila := x.CostUSD, []string{x.ID}
		for len(fila) > 0 {
			id := fila[0]
			fila = fila[1:]
			for _, f := range filhas[id] {
				if !visto[f.ID] {
					visto[f.ID] = true
					soma += f.CostUSD
					fila = append(fila, f.ID)
				}
			}
		}
		x.CostTotalUSD = soma
	}
}

// projeto é o nome da última pasta (vazio se a sessão não tem pasta).
func projeto(folder string) string {
	if folder == "" {
		return ""
	}
	return filepath.Base(folder)
}
