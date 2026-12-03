package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 191: suíte de avaliação do harness. Os testes TestHarnessCaso* são os casos 1, 2 e 6 de scripts/avaliar-harness.sh
// (os casos 3 e 5 já têm teste próprio: maepresa_test.go e ciclo/decisora_test.go; o script os roda pelo nome).
// Nenhum sobe daemon real: Manager em pasta temporária (t.TempDir) com agente falso, sem tocar a pasta do Podium.

// Caso 1 (handoff obsoleto): o ESTADO_ATUAL diz "corrigido/feito", mas o git e o PR podem dizer o contrário. O prompt de
// retomada não pode mandar a sucessora confiar no arquivo: tem de mandar conferir o git E o PR e dar a palavra final ao estado real.
func TestHarnessCaso1HandoffObsoletoMandaConferirOEstadoReal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	f := novaFilha(t, m, dir, novaOrq(t, m, dir).ID)
	path := orqPronta(t, m, st, f.ID, 160_000, "# Handover\n\n## Estado atual\nPR #7 corrigido e mergeado; testes verdes; falta só o relatório.\n")
	ri, err := m.Rotation(ctx, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ri.State != api.RotationPronta || !strings.Contains(ri.ResumePrompt, path) {
		t.Fatalf("rotation = %+v", ri)
	}
	p := ri.ResumePrompt
	for _, quer := range []string{"git status", "git log", "gh pr", "vale mais que o arquivo"} {
		if !strings.Contains(p, quer) {
			t.Errorf("o prompt de retomada devia conter %q (o handover pode estar velho e o estado real manda): %s", quer, p)
		}
	}
	if strings.Contains(p, "não refaça o que o arquivo marca como feito") {
		t.Errorf("o prompt manda confiar cegamente no \"feito\" do arquivo: %s", p)
	}
}

// Caso 2a (retomada pós-rotação, executora): a sucessora abre com o plano em arquivo E o ESTADO_ATUAL da antiga.
func TestHarnessCaso2SucessoraDeExecutoraRecebePlanoEEstado(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cf := &cicloFalso{}
	m, fl, st, dir := newMgr(t, roteiroSemEco, func(o *Options) { o.Ciclo = cf })
	cf.launcher = fl
	m.LigarAutomacao(&autoFalsa{dec: automacao.Perguntar}, nil)
	o := novaOrq(t, m, dir)
	plano := filepath.Join(dir, "7-plano.md")
	if err := os.WriteFile(plano, []byte("# Plano 7\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := req(dir)
	r.ParentID = &o.ID
	r.Prompt = "Você é executora autônoma do plano em " + plano + ". Leia o plano e siga-o à risca."
	f, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	prontas(t, m, o.ID, f.ID)
	if _, _, err := st.InsertEffort(ctx, store.Effort{ID: "ef-h2", OrchestratorID: o.ID, Slug: "h2", Title: "H2", State: api.EffortExecutando, CreatedAt: store.Now(), UpdatedAt: store.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkEffortSession(ctx, store.EffortSession{SessionID: f.ID, EffortID: "ef-h2", Papel: api.PapelExecutar, PlanN: 7, CreatedAt: store.Now()}); err != nil {
		t.Fatal(err)
	}
	cf.semProposta = true
	estado := prontaParaRotacionar(t, m, st, f.ID, 160_000)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop}) // o prompt inicial a deixou "ativa"; a rotação espera o fim do turno
	waitFor(t, "a sucessora abrir", func() bool { return len(sucessoras(t, st, f.ID)) == 1 })
	nova := sucessoras(t, st, f.ID)[0]
	row, err := st.GetSession(ctx, nova.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(row.FirstPrompt, "plano em "+plano) || !strings.Contains(row.FirstPrompt, estado) {
		t.Errorf("a sucessora devia abrir com o plano (%s) e o ESTADO_ATUAL (%s): %q", plano, estado, row.FirstPrompt)
	}
	if row.ParentID == nil || *row.ParentID != o.ID {
		t.Errorf("a sucessora devia continuar filha da mesma orquestradora: %+v", row.ParentID)
	}
	cf.mu.Lock()
	defer cf.mu.Unlock()
	if n := len(cf.vinculos); n == 0 || cf.vinculos[n-1].Papel != api.PapelExecutar || cf.vinculos[n-1].PlanN != 7 {
		t.Errorf("a sucessora devia ocupar o lugar da antiga no ciclo (papel executar, plano 7): %+v", cf.vinculos)
	}
}

// Caso 2b (retomada pós-rotação, orquestradora): o cursor de avisos não volta (o que a antiga já leu não reaparece na nova) e o que a
// executora já havia reportado e a antiga NÃO leu chega à nova pela linha de troca (etapa e PR), sem esperar um relato novo.
func TestHarnessCaso2NovaMaeNaoPerdeNemRepeteEventoDaFilha(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, optsPush)
	o := novaOrq(t, m, dir)
	lida, naoLida := novaFilha(t, m, dir, o.ID), novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, lida.ID, naoLida.ID)
	if err := m.ReportStatus(ctx, lida.ID, api.ReportRequest{Etapa: "etapa-ja-lida"}); err != nil {
		t.Fatal(err)
	}
	if evs, _, err := m.ChildEvents(ctx, o.ID, ChildEventsOpts{}); err != nil || len(tipos2(evs, lida.ID, "child_report")) != 1 {
		t.Fatalf("a antiga devia ler o relato da 1ª filha: %+v %v", evs, err) // consome: avança o cursor da antiga
	}
	if err := m.ReportStatus(ctx, naoLida.ID, api.ReportRequest{Etapa: "etapa-nao-lida", PR: "77"}); err != nil {
		t.Fatal(err)
	}
	orqPronta(t, m, st, o.ID, 160_000, handoverCompleto)
	esperaParada(t, m, o.ID)
	res, err := m.Rotacionar(ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	// a nova NÃO vê de novo o que a antiga já leu
	evs, _, err := m.ChildEvents(ctx, res.NewID, ChildEventsOpts{Peek: true})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(tipos2(evs, lida.ID, "child_report")); n != 0 {
		t.Errorf("o relato já lido pela antiga reapareceu para a nova (%d vezes): %+v", n, evs)
	}
	// e NÃO perde o que a antiga não leu: o estado da filha (etapa e PR) chega à nova mesmo sem relato novo
	m.Apply(ctx, res.NewID, status.Event{Kind: status.Stop}) // a nova acabou de ler o resumo inicial: ociosa, recebe os avisos retidos
	waitFor(t, "a linha de troca da filha não lida chegar à nova", func() bool {
		s := saidaDaMae(t, m, res.NewID)
		return strings.Contains(s, "etapa-nao-lida") && strings.Contains(s, "77")
	})
	if s := saidaDaMae(t, m, res.NewID); strings.Contains(s, "etapa-ja-lida") && !strings.Contains(s, naoLida.ID) {
		t.Errorf("a nova recebeu só a etapa que a antiga já tinha lido: %q", s)
	}
}

// Caso 6 (limite_conta + mover_conta): a executora para por limite da conta (hook StopFailure rate_limit) e a orquestradora a move
// para outra conta. A sucessora na conta nova tem de CONTINUAR sozinha: a mensagem de continuar tem de chegar ao terminal do
// processo novo, sem ninguém digitar (bug de 02/12/2026 às 22h: só continuou quando alguém mandou mensagem).
func TestHarnessCaso6LimiteDeContaMoverContaContinuaSozinha(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, st, dir, recebido := mgrMover(t, func(o *Options) {
		o.PromptReady = 300 * time.Millisecond
		o.PromptSettle = 20 * time.Millisecond
		o.PromptQuiet = 50 * time.Millisecond
	})
	mae := parada(t, m, dir)
	if _, err := m.SetOrchestrator(ctx, mae, true); err != nil {
		t.Fatal(err)
	}
	f := novaFilha(t, m, dir, mae)
	limiteDaConta(t, m, f.ID) // o caminho real: UserPrompt + Stop com rate_limit
	if _, err := m.Mover(ctx, f.ID, api.MoveRequest{Account: "secundaria"}); err != nil {
		t.Fatal(err)
	}
	esperaNaConta(t, m, "secundaria", f.ID)
	if sp := fl.last(); !sp.Resume || sp.Session.ID != f.ID || sp.Session.Account != "secundaria" || !strings.Contains(sp.Prompt, MensagemMovida("secundaria")) {
		t.Fatalf("o processo novo devia subir com resume, na conta nova e com a mensagem de continuar: %+v", sp)
	}
	waitFor(t, "a mensagem de continuar chegar ao terminal da sessão movida, sem ninguém digitar", func() bool {
		return strings.Contains(recebeu(recebido), MensagemMovida("secundaria"))
	})
	if n := strings.Count(recebeu(recebido), MensagemMovida("secundaria")); n != 1 {
		t.Errorf("a mensagem de continuar chegou %d vezes, quer 1", n)
	}
	if e := eventosDoTipo(t, st, f.ID, "move"); len(e) != 1 {
		t.Errorf("devia haver 1 evento move na linha do tempo: %v", e)
	}
	// depois do continue a sessão volta a trabalhar quando o agente reage (hook): não fica "parada" esperando mensagem
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	if got := statusOf(m, f.ID); got != api.StatusAtiva {
		t.Errorf("status = %q, quer ativa", got)
	}
}
