package session

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 91.4: trocar a orquestradora de uma executora viva.

func paiDe(t *testing.T, m *Manager, id string) string {
	t.Helper()
	s, err := m.Get(context.Background(), id)
	if err != nil || s.ParentID == nil {
		t.Fatalf("get %s: %v %+v", id, err, s)
	}
	return *s.ParentID
}

func TestTrocarMaeFilhaSegueVivaComOMesmoPID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", optsPush)
	a, b := novaOrq(t, m, dir), novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, a.ID)
	m.mu.Lock()
	pid := m.live[f.ID].proc.PID()
	m.mu.Unlock()
	out, err := m.TrocarMae(ctx, f.ID, b.ID)
	if err != nil || out.ParentID == nil || *out.ParentID != b.ID {
		t.Fatalf("troca = %+v %v", out, err)
	}
	m.mu.Lock()
	l := m.live[f.ID]
	m.mu.Unlock()
	if l == nil || l.proc.Exited() || l.proc.PID() != pid {
		t.Fatalf("a executora não seguiu viva com o mesmo PID (%d)", pid)
	}
	if s, _ := m.Get(ctx, f.ID); s.Status == api.StatusEncerrada {
		t.Fatal("a executora foi encerrada")
	}
	for _, sid := range []string{f.ID, a.ID, b.ID} {
		if ok, _ := m.st.HasEvent(ctx, sid, EventoMaeTrocada); !ok {
			t.Errorf("o evento parent_changed não ficou no histórico de %s", sid)
		}
	}
	// repetir (já é filha do destino) é idempotente
	if _, err := m.TrocarMae(ctx, f.ID, b.ID); err != nil {
		t.Fatalf("repetir a troca = %v", err)
	}
}

func TestTrocarMaeAvisosDaFilhaSoChegamANovaMae(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { optsPush(o); o.PushDebounce = 300e6 })
	a, b := novaOrq(t, m, dir), novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, a.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop}) // aviso pendente na fila da antiga (debounce)
	if !m.push.temPendente(a.ID) {
		t.Fatal("pré-condição: a antiga devia ter um aviso pendente")
	}
	if _, err := m.TrocarMae(ctx, f.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	if m.push.temPendente(a.ID) {
		t.Fatal("o aviso pendente continuou na fila da antiga")
	}
	waitFor(t, "a linha da troca na nova mãe", func() bool { return strings.Contains(saidaDaMae(t, m, b.ID), "agora está no seu comando") })
	out := saidaDaMae(t, m, b.ID)
	for _, quer := range []string{f.ID, "Veio de:", a.ID} {
		if !strings.Contains(out, quer) {
			t.Errorf("a linha da nova mãe não tem %q: %q", quer, out)
		}
	}
	if strings.Contains(saidaDaMae(t, m, a.ID), "[Podium]") {
		t.Error("a antiga recebeu aviso da filha que saiu")
	}
}

func TestTrocarMaeEventoSeguinteVaiParaANovaMae(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", optsPush)
	a, b := novaOrq(t, m, dir), novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, a.ID)
	if _, err := m.TrocarMae(ctx, f.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.ReportStatus(ctx, f.ID, api.ReportRequest{Etapa: "depois da troca"}); err != nil {
		t.Fatal(err)
	}
	if n := len(tipos(eventosDaMae(t, m, b.ID), "child_report")); n != 1 {
		t.Fatalf("a nova mãe viu %d relatos, quer 1", n)
	}
	if n := len(tipos(eventosDaMae(t, m, a.ID), "child_report")); n != 0 {
		t.Fatalf("a antiga viu %d relatos depois da troca, quer 0", n)
	}
	if ok, _ := m.IsChildOf(ctx, a.ID, f.ID); ok {
		t.Fatal("a antiga ainda é mãe (o Guard daria 200 em vez de 404)")
	}
}

func TestTrocarMaeDestinoInvalidoEEncerradaEMaxFilhas(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { optsPush(o); o.MaxChildren = 8 })
	a, b := novaOrq(t, m, dir), novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, a.ID)

	var inv *InvalidError
	outra := novaFilha(t, m, dir, a.ID)
	if _, err := m.TrocarMae(ctx, f.ID, outra.ID); !errors.As(err, &inv) {
		t.Fatalf("destino que não é orquestradora = %v, quer InvalidError (400)", err)
	}
	if _, err := m.TrocarMae(ctx, f.ID, "nao-existe"); !errors.As(err, &inv) {
		t.Fatalf("destino inexistente = %v, quer 400", err)
	}
	if _, err := m.TrocarMae(ctx, a.ID, b.ID); !errors.As(err, &inv) {
		t.Fatalf("mover orquestradora = %v, quer 400", err)
	}
	if paiDe(t, m, f.ID) != a.ID {
		t.Fatal("troca recusada mexeu na árvore")
	}

	// encerrada = 409
	if err := m.End(ctx, outra.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.TrocarMae(ctx, outra.ID, b.ID); !errors.Is(err, ErrEnded) {
		t.Fatalf("executora encerrada = %v, quer ErrEnded (409)", err)
	}

	// 9ª filha = 409
	for range 8 {
		novaFilha(t, m, dir, b.ID)
	}
	var cf *ConflictError
	if _, err := m.TrocarMae(ctx, f.ID, b.ID); !errors.As(err, &cf) {
		t.Fatalf("9ª executora = %v, quer ConflictError (409)", err)
	}
	if paiDe(t, m, f.ID) != a.ID {
		t.Fatal("troca recusada mexeu na árvore")
	}
}

func TestTrocarMaeEsforcoVaiJuntoComAsExecutorasVivas(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", optsPush)
	a, b := novaOrq(t, m, dir), novaOrq(t, m, dir)
	f1, f2, solta := novaFilha(t, m, dir, a.ID), novaFilha(t, m, dir, a.ID), novaFilha(t, m, dir, a.ID)
	now := store.Now()
	e, _, err := st.InsertEffort(ctx, store.Effort{ID: "ef1", OrchestratorID: a.ID, Slug: "x", Title: "X", State: "executando", CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{f1.ID, f2.ID} {
		if err := st.LinkEffortSession(ctx, store.EffortSession{SessionID: id, EffortID: e.ID, Papel: "executora", PlanN: i + 1, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.TrocarMae(ctx, f1.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	if paiDe(t, m, f2.ID) != b.ID || paiDe(t, m, solta.ID) != a.ID {
		t.Fatal("o esforço devia levar f2 junto e deixar a executora solta na antiga")
	}
	if g, _ := st.GetEffort(ctx, e.ID); g.OrchestratorID != b.ID {
		t.Fatalf("o esforço continuou da antiga: %s", g.OrchestratorID)
	}
}
