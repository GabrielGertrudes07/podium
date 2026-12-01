package session

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 21: o daemon registra, para a mãe, quando a filha para; a mãe descobre pelo `esperar_filhas`.

func eventosDaMae(t *testing.T, m *Manager, mae string) []api.ChildEvent {
	t.Helper()
	evs, _, err := m.ChildEvents(context.Background(), mae, ChildEventsOpts{Peek: true, Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	return evs
}

func tipos(evs []api.ChildEvent, kind string) (out []api.ChildEvent) {
	for _, e := range evs {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return
}

// Item A: a filha vira parada → 1 evento child_state; repetir o mesmo evento de hook não duplica;
// precisa_voce e encerrada também geram um.
func TestTransicaoDaFilhaGeraUmEventoParaAMae(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)

	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt}) // ativa: não gera aviso
	if n := len(eventosDaMae(t, m, o.ID)); n != 0 {
		t.Fatalf("filha ativa gerou %d evento(s), quer 0", n)
	}
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop}) // hook repetido
	m.Apply(ctx, f.ID, status.Event{Kind: status.IdlePrompt})
	st := tipos(eventosDaMae(t, m, o.ID), "child_state")
	if len(st) != 1 {
		t.Fatalf("parada repetida gerou %d eventos, quer exatamente 1: %+v", len(st), st)
	}
	e := st[0]
	if e.ChildID != f.ID || e.Title != "teste" || e.From != "ativa" || e.To != "parada" || e.StoppedReason != "fim_do_turno" || e.At == "" {
		t.Errorf("campos do evento errados: %+v", e)
	}

	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, f.ID, status.Event{Kind: status.Permission})
	if err := m.End(ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	var tos []string
	for _, e := range tipos(eventosDaMae(t, m, o.ID), "child_state") {
		tos = append(tos, e.To)
	}
	if strings.Join(tos, ",") != "parada,precisa_voce,encerrada" {
		t.Errorf("sequência de avisos = %v, quer parada,precisa_voce,encerrada", tos)
	}
}

// Sessão sem mãe (ou a própria orquestradora raiz) não gera aviso para ninguém.
func TestSessaoSemMaeNaoGeraAviso(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop})
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM child_event`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("child_event = %d (%v), quer 0", n, err)
	}
}

// Item B: parada há mais de N min sem CONCLUIDO gera 1 child_stalled, uma vez por parada.
func TestParadaLongaGeraUmChildStalledSoUmaVez(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { o.StallAfter = 10 * time.Minute })
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})

	agora := time.Now()
	if n, err := m.ScanStalled(ctx, agora.Add(9*time.Minute)); err != nil || n != 0 {
		t.Fatalf("aos 9 min: n=%d err=%v, quer 0", n, err)
	}
	if n, err := m.ScanStalled(ctx, agora.Add(11*time.Minute)); err != nil || n != 1 {
		t.Fatalf("aos 11 min: n=%d err=%v, quer 1", n, err)
	}
	if n, _ := m.ScanStalled(ctx, agora.Add(40*time.Minute)); n != 0 {
		t.Fatalf("a mesma parada avisou de novo (n=%d)", n)
	}
	st := tipos(eventosDaMae(t, m, o.ID), "child_stalled")
	if len(st) != 1 || st[0].ChildID != f.ID || st[0].StoppedReason != "fim_do_turno" || st[0].StalledMin < 11 {
		t.Fatalf("child_stalled = %+v", st)
	}
}

// Filha que está ativa, ou que já foi encerrada, não "trava".
func TestFilhaAtivaOuEncerradaNaoGeraStalled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { o.StallAfter = time.Minute })
	o := novaOrq(t, m, dir)
	a := novaFilha(t, m, dir, o.ID)
	b := novaFilha(t, m, dir, o.ID)
	m.Apply(ctx, a.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, b.ID, status.Event{Kind: status.Stop})
	m.Apply(ctx, b.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, b.ID, status.Event{Kind: status.Stop})
	_ = m.End(ctx, b.ID)
	if n, _ := m.ScanStalled(ctx, time.Now().Add(time.Hour)); n != 0 {
		t.Fatalf("ativa/encerrada gerou %d child_stalled", n)
	}
}

// Item D: reportar_status concluida=true cancela o alerta; voltar a trabalhar o rearma.
func TestReportarConcluidaCancelaOAlertaDeParada(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { o.StallAfter = 10 * time.Minute })
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	if err := m.ReportStatus(ctx, f.ID, api.ReportRequest{Etapa: "tudo pronto", PR: "https://github.com/x/y/pull/9", Commit: "abc1234", Testes: "preflight verde", Concluida: true}); err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	if n, _ := m.ScanStalled(ctx, time.Now().Add(time.Hour)); n != 0 {
		t.Fatalf("filha que reportou concluida gerou child_stalled (n=%d)", n)
	}
	rp := tipos(eventosDaMae(t, m, o.ID), "child_report")
	if len(rp) != 1 || rp[0].Report == nil || rp[0].Report.Etapa != "tudo pronto" || !rp[0].Report.Concluida || rp[0].Report.Commit != "abc1234" {
		t.Fatalf("child_report = %+v", rp)
	}
	// a mãe manda mais trabalho (plano 53b: é a ORIGEM que reabre, não o hook) e a filha para de novo sem reportar: o alerta volta
	if err := m.InputDoDono(ctx, f.ID, "mais trabalho"); err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	if n, _ := m.ScanStalled(ctx, time.Now().Add(time.Hour)); n != 1 {
		t.Fatalf("nova parada sem concluida: n=%d, quer 1", n)
	}
}

// Relato idêntico repetido (retry do MCP) não duplica o aviso.
func TestReportarMesmoRelatoDuasVezesGravaUmAviso(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	r := api.ReportRequest{Etapa: "testes"}
	for i := 0; i < 3; i++ {
		if err := m.ReportStatus(ctx, f.ID, r); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(tipos(eventosDaMae(t, m, o.ID), "child_report")); n != 1 {
		t.Fatalf("relato repetido gerou %d avisos, quer 1", n)
	}
	if err := m.ReportStatus(ctx, f.ID, api.ReportRequest{Etapa: "PR aberto"}); err != nil {
		t.Fatal(err)
	}
	if n := len(tipos(eventosDaMae(t, m, o.ID), "child_report")); n != 2 {
		t.Fatalf("relato novo: %d avisos, quer 2", n)
	}
}

// Item D: limites e quem pode reportar.
func TestReportarStatusValida(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	solta, _, _ := m.Create(ctx, req(dir), "", "")

	var inv *InvalidError
	for nome, r := range map[string]api.ReportRequest{
		"vazio":         {},
		"etapa grande":  {Etapa: strings.Repeat("a", MaxReportEtapa+1)},
		"pr grande":     {Etapa: "x", PR: strings.Repeat("a", MaxReportPR+1)},
		"commit grande": {Etapa: "x", Commit: strings.Repeat("a", MaxReportCommit+1)},
		"testes grande": {Etapa: "x", Testes: strings.Repeat("a", MaxReportTestes+1)},
	} {
		if err := m.ReportStatus(ctx, f.ID, r); !errors.As(err, &inv) {
			t.Errorf("%s: err = %v, quer InvalidError", nome, err)
		}
	}
	if err := m.ReportStatus(ctx, solta.ID, api.ReportRequest{Etapa: "x"}); !errors.As(err, &inv) {
		t.Errorf("sessão sem mãe: err = %v, quer InvalidError", err)
	}
	if err := m.ReportStatus(ctx, "nao-existe", api.ReportRequest{Etapa: "x"}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("inexistente: err = %v, quer ErrNotFound", err)
	}
	_ = m.End(ctx, f.ID)
	if err := m.ReportStatus(ctx, f.ID, api.ReportRequest{Etapa: "x"}); !errors.Is(err, ErrEnded) {
		t.Errorf("encerrada: err = %v, quer ErrEnded", err)
	}
}

// Item C/G: o consumo devolve o que é novo e avança o cursor; a mãe de outra árvore não vê filha alheia.
func TestChildEventsConsomeComCursorESemVazarFilhaAlheia(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	o1 := novaOrq(t, m, dir)
	o2 := novaOrq(t, m, dir)
	f1 := novaFilha(t, m, dir, o1.ID)
	f2 := novaFilha(t, m, dir, o2.ID)
	m.Apply(ctx, f1.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, f1.ID, status.Event{Kind: status.Stop})
	m.Apply(ctx, f2.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, f2.ID, status.Event{Kind: status.Permission})

	evs, cur, err := m.ChildEvents(ctx, o1.ID, ChildEventsOpts{Limit: 50})
	if err != nil || len(evs) != 1 || evs[0].ChildID != f1.ID || cur != evs[0].ID {
		t.Fatalf("o1: evs=%+v cur=%d err=%v", evs, cur, err)
	}
	if evs, cur2, _ := m.ChildEvents(ctx, o1.ID, ChildEventsOpts{Limit: 50}); len(evs) != 0 || cur2 != cur {
		t.Fatalf("segunda leitura devolveu %+v (cursor %d→%d), quer vazio e mesmo cursor", evs, cur, cur2)
	}
	evs2, _, _ := m.ChildEvents(ctx, o2.ID, ChildEventsOpts{Limit: 50})
	if len(evs2) != 1 || evs2[0].ChildID != f2.ID || evs2[0].To != "precisa_voce" {
		t.Fatalf("o2 viu %+v", evs2)
	}
	// um evento novo só aparece uma vez
	m.Apply(ctx, f1.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, f1.ID, status.Event{Kind: status.Stop})
	if evs, _, _ := m.ChildEvents(ctx, o1.ID, ChildEventsOpts{Limit: 50}); len(evs) != 1 {
		t.Fatalf("evento novo: %+v", evs)
	}
	// reler desde o começo (cursor explícito) não mexe no cursor salvo
	if evs, _, _ := m.ChildEvents(ctx, o1.ID, ChildEventsOpts{Peek: true, After: 0, Limit: 50}); len(evs) != 2 {
		t.Fatalf("peek desde 0 devolveu %d, quer 2", len(evs))
	}
	if evs, _, _ := m.ChildEvents(ctx, o1.ID, ChildEventsOpts{Limit: 50}); len(evs) != 0 {
		t.Fatalf("peek mexeu no cursor: %+v", evs)
	}
}

// Item G: o reinício do daemon no meio não perde evento nem duplica (eventos e cursor estão no banco).
func TestReinicioDoDaemonNaoPerdeNemDuplicaAvisos(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", func(o *Options) { o.StallAfter = 10 * time.Minute })
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	g := novaFilha(t, m, dir, o.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	m.Apply(ctx, g.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, g.ID, status.Event{Kind: status.Stop})
	if n, _ := m.ScanStalled(ctx, time.Now().Add(time.Hour)); n != 2 {
		t.Fatalf("pré-condição: stalled = %d", n)
	}
	if evs, _, _ := m.ChildEvents(ctx, o.ID, ChildEventsOpts{Limit: 50}); len(evs) != 4 { // 2 estados + 2 travadas
		t.Fatalf("pré-condição: %d eventos", len(evs))
	}
	// 1 evento novo ainda não entregue no momento do reinício
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, f.ID, status.Event{Kind: status.Permission})

	m2, _ := reinicia(t, m, st)
	evs, _, err := m2.ChildEvents(ctx, o.ID, ChildEventsOpts{Limit: 50})
	if err != nil || len(evs) != 1 || evs[0].To != "precisa_voce" {
		t.Fatalf("após o reinício veio %+v (%v), quer só o que faltava entregar", evs, err)
	}
	if n, _ := m2.ScanStalled(ctx, time.Now().Add(2*time.Hour)); n != 0 {
		t.Fatalf("o reinício repetiu %d aviso(s) de parada", n)
	}
	if all := eventosDaMae(t, m2, o.ID); len(tipos(all, "child_stalled")) != 2 {
		t.Fatalf("child_stalled após o reinício: %+v", tipos(all, "child_stalled"))
	}
}

// Item E: children_stopped e stopped_at vêm prontos do daemon (lista, Get e árvore concordam).
func TestChildrenStoppedEStoppedAt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	o := novaOrq(t, m, dir)
	a := novaFilha(t, m, dir, o.ID)
	b := novaFilha(t, m, dir, o.ID)
	c := novaFilha(t, m, dir, o.ID)
	m.Apply(ctx, a.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, a.ID, status.Event{Kind: status.Stop})
	m.Apply(ctx, b.ID, status.Event{Kind: status.UserPrompt}) // ativa
	// c já nasce parada (sem turno) e reporta concluida: não conta como "parada sem terminar"
	_ = m.ReportStatus(ctx, c.ID, api.ReportRequest{Etapa: "feito", Concluida: true})

	g, _ := m.Get(ctx, o.ID)
	if g.ChildrenStopped != 1 {
		t.Fatalf("Get: children_stopped = %d, quer 1 (a parada sem concluida)", g.ChildrenStopped)
	}
	ga, _ := m.Get(ctx, a.ID)
	if ga.StoppedAt == "" {
		t.Errorf("filha parada sem stopped_at")
	}
	gb, _ := m.Get(ctx, b.ID)
	if gb.StoppedAt != "" {
		t.Errorf("filha ativa com stopped_at = %q", gb.StoppedAt)
	}
	lista, _ := m.List(ctx, Filter{})
	for _, x := range lista {
		if x.ID == o.ID && x.ChildrenStopped != 1 {
			t.Errorf("List: children_stopped = %d, quer 1", x.ChildrenStopped)
		}
	}
	tree, _ := m.Tree(ctx, o.ID)
	if tree.Session.ChildrenStopped != 1 {
		t.Errorf("Tree: children_stopped = %d, quer 1", tree.Session.ChildrenStopped)
	}
}
