package session

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 91.5 (H): rotação da orquestradora com pergunta ao dono e passagem das executoras e dos esforços.

const handoverCompleto = "# Handover\n\n## Estado atual\nx\n\n## Planos pendentes e vivos\n- plano 1\n\n## Feito e validado\nok\n\n## Decisões do dono\nnenhuma\n\n## Pendências do dono\nnenhuma\n"

// autoComPref é a automação falsa com preferência por tipo (a real tem Pref).
type autoComPref struct {
	autoFalsa
	pref string
}

func (a *autoComPref) Pref(context.Context, string) (string, error) { return a.pref, nil }

// orqPronta põe a orquestradora acima do teto, parada, com a ordem entregue (rot_self) e o handover gravado depois do aviso.
func orqPronta(t *testing.T, m *Manager, st *store.Store, id string, tokens int64, handover string) string {
	t.Helper()
	ctx := context.Background()
	ha := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	if err := st.SetFlag(ctx, id, flagRotSelf, ha); err != nil {
		t.Fatal(err)
	}
	path := prontaParaRotacionar(t, m, st, id, tokens)
	if handover == "" {
		_ = os.Remove(path)
	} else if err := os.WriteFile(path, []byte(handover), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func vincularEsforco(t *testing.T, st *store.Store, id, orq, slug string, filhas ...string) {
	t.Helper()
	now := store.Now()
	if _, _, err := st.InsertEffort(context.Background(), store.Effort{ID: id, OrchestratorID: orq, Slug: slug, Title: "T " + slug, State: "executando", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for i, f := range filhas {
		if err := st.LinkEffortSession(context.Background(), store.EffortSession{SessionID: f, EffortID: id, Papel: "executora", PlanN: i + 1, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSecoesFaltandoDoHandover(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	casos := []struct {
		nome, corpo string
		falta       int
	}{
		{"completo", handoverCompleto, 0},
		{"sem acento e outro nível", "### estado atual\n## planos pendentes e vivos\n## FEITO E VALIDADO\n## Decisoes do dono\n## Pendencias do dono — nada\n", 0},
		{"só texto", "feito: x\nfalta: y\n", 5},
		{"faltam duas", "## Estado atual\n## Planos pendentes e vivos\n## Feito e validado\n", 2},
		{"título só no meio da linha não vale", "texto com Estado atual no meio\n", 5},
	}
	for _, c := range casos {
		p := dir + "/" + strings.ReplaceAll(c.nome, " ", "_") + ".md"
		_ = os.WriteFile(p, []byte(c.corpo), 0o600)
		if got := secoesFaltando(p); len(got) != c.falta {
			t.Errorf("%s: faltam %v, quer %d", c.nome, got, c.falta)
		}
	}
	if got := secoesFaltando(dir + "/nao-existe.md"); len(got) != 5 {
		t.Errorf("arquivo ausente: faltam %v", got)
	}
}

// Filha viva reporta à nova; esperar_filhas da nova recebe os eventos; a antiga não recebe mais; esforços (com e sem executora viva)
// passam, com slug repetido na nova renomeado; a antiga encerra e o registro fica.
func TestTrocaDaOrquestradoraPassaFilhasEEsforcosEEncerraAAntiga(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	f1, f2, solta := novaFilha(t, m, dir, o.ID), novaFilha(t, m, dir, o.ID), novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f1.ID, f2.ID, solta.ID)
	vincularEsforco(t, st, "ef1", o.ID, "alfa", f1.ID, f2.ID)
	vincularEsforco(t, st, "ef2", o.ID, "x")                 // concluído, sem executora viva
	m.aposNovaMae = func(ctx context.Context, nova string) { // a nova já tem um esforço "x" de verdade (version>0; a casca version 0 sem sessão some, plano 52): o que vem de fora ganha sufixo
		now := store.Now()
		if _, _, err := st.InsertEffort(ctx, store.Effort{ID: "efn", OrchestratorID: nova, Slug: "x", Title: "da nova", State: "triagem", Version: 1, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Error(err)
		}
	}
	path := orqPronta(t, m, st, o.ID, 160_000, handoverCompleto)
	esperaParada(t, m, o.ID)
	ch, stop := m.Events()
	defer stop()

	res, err := m.Rotacionar(ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	nova, _ := m.Get(ctx, res.NewID)
	if !nova.Orchestrator || nova.Folder != o.Folder || nova.Model != o.Model || nova.Account != o.Account || nova.Mode != o.Mode || nova.ParentID != nil {
		t.Errorf("a nova devia herdar papel, pasta, modelo, conta e modo: %+v (antiga %+v)", nova, o)
	}
	if row, _ := st.GetSession(ctx, res.NewID); !strings.Contains(row.FirstPrompt, path) || !strings.Contains(row.FirstPrompt, "orquestradora nova") {
		t.Errorf("a nova devia abrir do resumo (caminho do handover): %q", row.FirstPrompt)
	}
	if statusOf(m, o.ID) != api.StatusEncerrada {
		t.Errorf("a antiga devia estar encerrada, está %s", statusOf(m, o.ID))
	}
	for _, f := range []string{f1.ID, f2.ID, solta.ID} {
		if paiDe(t, m, f) != res.NewID {
			t.Errorf("a executora %s não passou para a nova", f)
		}
		if statusOf(m, f) == api.StatusEncerrada {
			t.Errorf("a executora %s foi encerrada", f)
		}
	}
	if len(res.MovedChildren) != 3 {
		t.Errorf("moved_children = %v", res.MovedChildren)
	}
	e1, _ := st.GetEffort(ctx, "ef1")
	e2, _ := st.GetEffort(ctx, "ef2")
	if e1.OrchestratorID != res.NewID || e1.Slug != "alfa" || e2.OrchestratorID != res.NewID || e2.Slug != "x-2" {
		t.Errorf("esforços: ef1=%+v ef2=%+v (o de slug repetido devia virar x-2)", e1, e2)
	}
	if efn, _ := st.GetEffort(ctx, "efn"); efn.Slug != "x" || efn.OrchestratorID != res.NewID {
		t.Errorf("o esforço da nova não pode mudar: %+v", efn)
	}

	// o relato seguinte da filha vai para a nova (esperar_filhas), nunca mais para a antiga
	if err := m.ReportStatus(ctx, f1.ID, api.ReportRequest{Etapa: "depois da troca"}); err != nil {
		t.Fatal(err)
	}
	evs, _, err := m.ChildEvents(ctx, res.NewID, ChildEventsOpts{Peek: true})
	if err != nil {
		t.Fatal(err)
	}
	var reportes int
	for _, e := range evs {
		if e.ChildID == f1.ID && e.Kind == "child_report" {
			reportes++
		}
	}
	if reportes != 1 {
		t.Errorf("a nova viu %d relatos da filha, quer 1 (%+v)", reportes, evs)
	}
	if antigos, _, _ := m.ChildEvents(ctx, o.ID, ChildEventsOpts{Peek: true}); len(tipos2(antigos, f1.ID, "child_report")) != 0 {
		t.Error("a antiga continuou recebendo relato da filha que saiu")
	}
	if d := eventosDe(ch, api.EventSessionRotated); len(d) != 1 || d[0].Data.(api.SessionRotatedData).NewID != res.NewID {
		t.Errorf("session.rotated = %+v", d)
	}
	// repetir devolve a mesma nova, sem abrir outra
	if r2, err := m.Rotacionar(ctx, o.ID); err != nil || r2.NewID != res.NewID || !r2.Replay {
		t.Errorf("repetir: %+v %v", r2, err)
	}
	if n := len(sucessoras(t, st, o.ID)); n != 1 {
		t.Errorf("sucessoras = %d, quer 1", n)
	}
}

func tipos2(evs []api.ChildEvent, filha, kind string) (out []api.ChildEvent) {
	for _, e := range evs {
		if e.ChildID == filha && e.Kind == kind {
			out = append(out, e)
		}
	}
	return
}

// Falha ao mover a 3ª executora (o esforço dela colide com um da nova): as duas primeiras ficam na nova, o resto na antiga, a antiga
// NÃO é encerrada, o dono é avisado; consertado o problema, repetir continua de onde parou e conclui.
func TestTrocaDaOrquestradoraFalhaNaTerceiraFilhaAAntigaFicaComOResto(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	f1, f2, f3, f4 := novaFilha(t, m, dir, o.ID), novaFilha(t, m, dir, o.ID), novaFilha(t, m, dir, o.ID), novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f1.ID, f2.ID, f3.ID, f4.ID)
	vincularEsforco(t, st, "ef3", o.ID, "pesado", f3.ID, f4.ID)
	armadilha := true
	m.aposNovaMae = func(ctx context.Context, nova string) {
		if !armadilha {
			return
		}
		now := store.Now() // o esforço "pesado" já existe na nova: mover a f3 (que leva o esforço) dá conflito
		_, _, _ = st.InsertEffort(ctx, store.Effort{ID: "efn", OrchestratorID: nova, Slug: "pesado", Title: "da nova", State: "triagem", CreatedAt: now, UpdatedAt: now})
	}
	orqPronta(t, m, st, o.ID, 160_000, handoverCompleto)
	esperaParada(t, m, o.ID)
	ch, stop := m.Events()
	defer stop()

	_, err := m.Rotacionar(ctx, o.ID)
	if err == nil || !strings.Contains(err.Error(), "a antiga continua viva") {
		t.Fatalf("devia falhar dizendo que a antiga continua viva: %v", err)
	}
	if statusOf(m, o.ID) == api.StatusEncerrada {
		t.Fatal("a antiga foi encerrada com a troca incompleta")
	}
	nova := sucessoras(t, st, o.ID)
	if len(nova) != 1 {
		t.Fatalf("sucessoras = %d", len(nova))
	}
	if paiDe(t, m, f1.ID) != nova[0].ID || paiDe(t, m, f2.ID) != nova[0].ID {
		t.Error("as duas primeiras executoras deviam ter ficado na nova")
	}
	if paiDe(t, m, f3.ID) != o.ID || paiDe(t, m, f4.ID) != o.ID {
		t.Error("a 3ª e a 4ª deviam ter ficado na antiga")
	}
	if d := eventosDe(ch, api.EventSessionRotation); len(d) != 1 || !strings.Contains(d[0].Data.(api.SessionRotationData).Message, "NÃO foi encerrada") {
		t.Errorf("o dono devia ser avisado da falha: %+v", d)
	}
	if evs, _ := st.Events(ctx, o.ID); !temEvento(evs, "rotacao_falhou") {
		t.Error("o motivo devia ficar em session_event rotacao_falhou")
	}
	if g, _ := st.Flags(ctx, o.ID); g[flagRotFalhou] == "" {
		t.Error("o daemon não pode tentar de novo sozinho depois de falhar no meio")
	}

	// o dono conserta (o esforço repetido some) e repete: continua de onde parou
	armadilha = false
	if _, err := st.DB().ExecContext(ctx, `DELETE FROM effort WHERE id = 'efn'`); err != nil {
		t.Fatal(err)
	}
	res, err := m.Rotacionar(ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.NewID != nova[0].ID || len(res.MovedChildren) != 2 || paiDe(t, m, f3.ID) != nova[0].ID || paiDe(t, m, f4.ID) != nova[0].ID || statusOf(m, o.ID) != api.StatusEncerrada {
		t.Errorf("repetir devia concluir na mesma nova: %+v", res)
	}
}

func temEvento(evs []store.SessionEvent, tipo string) bool {
	for _, e := range evs {
		if e.Type == tipo {
			return true
		}
	}
	return false
}

// "Depois" não troca e a pergunta volta no próximo marco (+25 mil), com nova ordem de handover; "Trocar agora" (o Executor) troca.
func TestOrquestradoraDeTopoTrocaSozinhaSemPerguntarEUmaVezSo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	au := &autoFalsa{dec: automacao.Perguntar} // mesmo com "perguntar" o daemon não pergunta mais (plano 22)
	m.LigarAutomacao(au, nil)
	o := novaOrq(t, m, dir)
	prontas(t, m, o.ID)
	orqPronta(t, m, st, o.ID, 160_000, handoverCompleto)
	esperaParada(t, m, o.ID)

	m.rotacaoAoParar(ctx, o.ID)
	m.rotacaoAoParar(ctx, o.ID) // avisos repetidos: uma troca só
	m.rotacaoAoParar(ctx, o.ID)
	if n, regs := au.n(); n != 0 || regs != 1 {
		t.Fatalf("pedidos = %d (quer 0), registros = %d (quer 1)", n, regs)
	}
	if n := len(sucessoras(t, st, o.ID)); n != 1 || statusOf(m, o.ID) != api.StatusEncerrada {
		t.Fatalf("devia trocar sozinha uma vez: %d sucessoras, antiga %s", n, statusOf(m, o.ID))
	}
	// o Executor antigo (item de fila que ainda estava pendente e o dono aprovou) é idempotente
	if err := m.RotacionarPorAutomacao(ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	if n := len(sucessoras(t, st, o.ID)); n != 1 {
		t.Errorf("aprovar depois da troca abriu outra: %d sucessoras", n)
	}
}

func TestSemHandoverNoPrazoODaemonGeraOMinimoAvisaESegue(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, func(o *Options) { o.PrazoHandover = 50 * time.Millisecond })
	au := &autoFalsa{dec: automacao.Perguntar}
	m.LigarAutomacao(au, nil)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	vincularEsforco(t, st, "ef1", o.ID, "alfa", f.ID)
	path := orqPronta(t, m, st, o.ID, 160_000, "") // ordem entregue há 1 h e nenhum arquivo
	esperaParada(t, m, o.ID)
	ch, stop := m.Events()
	defer stop()

	m.rotacaoAoParar(ctx, o.ID)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("o mínimo devia ter sido gerado em %s: %v", path, err)
	}
	for _, quer := range append([]string{f.ID, "alfa", "Gerado pelo Podium"}, secoesHandover...) {
		if !strings.Contains(string(b), quer) {
			t.Errorf("o handover mínimo não tem %q:\n%s", quer, b)
		}
	}
	if len(secoesFaltando(path)) != 0 {
		t.Errorf("o mínimo gerado tem de passar na conferência: %v", secoesFaltando(path))
	}
	if d := eventosDe(ch, api.EventSessionRotation); len(d) != 1 || !strings.Contains(d[0].Data.(api.SessionRotationData).Message, "resumo mínimo") {
		t.Errorf("o dono devia ser avisado: %+v", d)
	}
	if n, _ := au.n(); n != 0 || len(sucessoras(t, st, o.ID)) != 1 {
		t.Errorf("com o mínimo pronto o fluxo segue e troca sozinho, sem perguntar: pedidos = %d, sucessoras = %d", n, len(sucessoras(t, st, o.ID)))
	}
}

func TestHandoverIncompletoNoPrazoEComplementadoSemApagarOQueELaGravou(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, func(o *Options) { o.PrazoHandover = 90 * time.Minute })
	au := &autoFalsa{dec: automacao.Perguntar}
	m.LigarAutomacao(au, nil)
	o := novaOrq(t, m, dir)
	prontas(t, m, o.ID)
	path := orqPronta(t, m, st, o.ID, 160_000, "## Estado atual\nmeu texto único\n")
	esperaParada(t, m, o.ID)
	// dentro do prazo: lembra das seções uma vez e não pergunta
	_ = st.ClearFlags(ctx, o.ID, flagRotSelf)
	_ = st.SetFlag(ctx, o.ID, flagRotSelf, store.Now())
	m.rotacaoAoParar(ctx, o.ID)
	m.rotacaoAoParar(ctx, o.ID)
	if n, _ := au.n(); n != 0 {
		t.Fatalf("com seções faltando e no prazo não pergunta: %d", n)
	}
	if got := strings.Count(saida(t, m, o.ID), "não tem as seções"); got == 0 || got > 2 { // o PTY de teste mostra a linha 2x (eco)
		t.Errorf("o lembrete devia chegar uma vez (%d ocorrências na tela)", got)
	}
	m.Apply(ctx, o.ID, status.Event{Kind: status.Stop}) // ela leu o lembrete e parou sem completar
	waitFor(t, "orquestradora parada", func() bool { return statusOf(m, o.ID) == api.StatusParada })
	// vencido o prazo: completa o arquivo
	_ = st.ClearFlags(ctx, o.ID, flagRotSelf)
	_ = st.SetFlag(ctx, o.ID, flagRotSelf, time.Now().Add(-2*time.Hour).UTC().Format(time.RFC3339))
	m.rotacaoAoParar(ctx, o.ID)
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "meu texto único") || len(secoesFaltando(path)) != 0 {
		t.Errorf("devia manter o texto dela e completar as seções:\n%s", b)
	}
	// a troca abre a sucessora de forma assíncrona: esperar a condição, não conferir na hora (plano 76: falhava sob carga)
	waitFor(t, "a sucessora abrir sozinha", func() bool { return len(sucessoras(t, st, o.ID)) == 1 })
	if n, _ := au.n(); n != 0 {
		t.Errorf("completo o handover, troca sozinho: pedidos = %d", n)
	}
}

func TestPreferenciaDoTipoNaoDesligaATrocaAutomatica(t *testing.T) {
	t.Parallel()
	for _, pref := range []string{api.AutoSempre, api.AutoNunca, api.AutoPerguntar} {
		t.Run(pref, func(t *testing.T) {
			ctx := context.Background()
			m, _, st, dir := newMgr(t, roteiroSemEco, nil)
			au := &autoComPref{autoFalsa: autoFalsa{dec: automacao.Perguntar}, pref: pref}
			m.LigarAutomacao(au, nil)
			o := novaOrq(t, m, dir)
			prontas(t, m, o.ID)
			orqPronta(t, m, st, o.ID, 160_000, handoverCompleto)
			esperaParada(t, m, o.ID)
			m.rotacaoAoParar(ctx, o.ID)
			n, regs := au.n()
			if n != 0 || regs != 1 || len(sucessoras(t, st, o.ID)) != 1 || statusOf(m, o.ID) != api.StatusEncerrada {
				t.Errorf("pref %s: pedidos=%d registros=%d sucessoras=%d", pref, n, regs, len(sucessoras(t, st, o.ID)))
			}
		})
	}
}

func TestOrquestradoraRecebeAOrdemDeHandoverEmFormatoFixo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	prontas(t, m, o.ID)
	esperaParada(t, m, o.ID)
	custo(t, m, o.ID, 1, 160_000)
	m.avaliarLimites(ctx, o.ID)
	waitFor(t, "a ordem na tela", func() bool { return strings.Contains(saida(t, m, o.ID), "Pendências do dono") })
	tela := saida(t, m, o.ID)
	for _, quer := range append([]string{"ESTADO_ATUAL-"}, "## Estado atual", "## Planos pendentes e vivos", "## Feito e validado", "## Decisões do dono", "## Pendências do dono", "id, branch, PR, próximo passo") {
		if !strings.Contains(tela, quer) {
			t.Errorf("a ordem não tem %q", quer)
		}
	}
}
