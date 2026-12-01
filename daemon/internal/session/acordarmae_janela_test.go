package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 104: lote de avisos à mãe. Janela e prazo urgente em escala (janela 600 ms ≙ 90 s; urgente 150 ms ≙ 30 s).

func optsJanela(o *Options) {
	optsPush(o)
	o.PushDebounce = 600 * time.Millisecond
	o.PushUrgente = 150 * time.Millisecond
}

func avisoParada(m *Manager, mae, filha string, id int64) {
	m.enfileirarAviso(context.Background(), mae, id, api.ChildEvent{ChildID: filha, Title: "filha-" + filha, Kind: store.ChildState, To: api.StatusParada}, false)
}

func avisoPermissao(m *Manager, mae, filha string, id int64) {
	m.enfileirarAviso(context.Background(), mae, id, api.ChildEvent{ChildID: filha, Title: "filha-" + filha, Kind: store.ChildPermission,
		Permission: &api.ChildPermission{Policy: "dono"}}, false)
}

func temLinha(m *Manager, mae string) bool {
	return strings.Contains(saidaDaMae(&testing.T{}, m, mae), "[Podium]")
}

func TestJanelaTresAvisosEm60sSaemEmUmaEntrega(t *testing.T) {
	t.Parallel()
	m, _, _, dir := newMgr(t, "cat", optsJanela)
	o := novaOrq(t, m, dir)
	avisoParada(m, o.ID, "a", 1)
	time.Sleep(100 * time.Millisecond)
	avisoParada(m, o.ID, "b", 2)
	time.Sleep(100 * time.Millisecond)
	avisoParada(m, o.ID, "c", 3)
	time.Sleep(200 * time.Millisecond) // 400 ms: ainda dentro da janela
	if temLinha(m, o.ID) {
		t.Fatal("entregou antes de fechar a janela")
	}
	waitFor(t, "o lote sair", func() bool { return temLinha(m, o.ID) })
	time.Sleep(700 * time.Millisecond)
	out := saidaDaMae(t, m, o.ID)
	if n := linhasDeAviso(out); n != 1 {
		t.Fatalf("%d entregas, quer 1: %q", n, out)
	}
	for _, f := range []string{"filha-a", "filha-b", "filha-c"} {
		if n := strings.Count(out, f) / 2; n != 1 {
			t.Errorf("%s aparece %d vez(es), quer 1 (sem duplicata): %q", f, n, out)
		}
	}
	if !(strings.Index(out, "filha-a") < strings.Index(out, "filha-b") && strings.Index(out, "filha-b") < strings.Index(out, "filha-c")) {
		t.Errorf("fora de ordem: %q", out)
	}
}

func TestJanelaPrecisaVoceSaiNoPrazoUrgente(t *testing.T) {
	t.Parallel()
	// janela folgada (5 s): sob carga de testes em paralelo o urgente podia passar de 450 ms e o teste media o relógio da máquina (plano 76)
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { optsJanela(o); o.PushDebounce = 5 * time.Second })
	o := novaOrq(t, m, dir)
	avisoParada(m, o.ID, "a", 1)
	t0 := time.Now()
	avisoPermissao(m, o.ID, "b", 2)
	waitFor(t, "o urgente sair", func() bool { return temLinha(m, o.ID) })
	if d := time.Since(t0); d > 2500*time.Millisecond { // bem antes da janela de 5 s
		t.Fatalf("urgente saiu em %s, quer ≤ prazo urgente (≪ janela)", d)
	}
	out := saidaDaMae(t, m, o.ID)
	if !strings.Contains(out, "filha-a") || !strings.Contains(out, "filha-b") {
		t.Errorf("o urgente deve levar o lote inteiro: %q", out)
	}
}

func TestJanelaAvisoUnicoSaiDentroDaJanela(t *testing.T) {
	t.Parallel()
	m, _, _, dir := newMgr(t, "cat", optsJanela)
	o := novaOrq(t, m, dir)
	t0 := time.Now()
	avisoParada(m, o.ID, "a", 1)
	time.Sleep(300 * time.Millisecond)
	if temLinha(m, o.ID) {
		t.Fatal("aviso comum não espera a janela?")
	}
	waitFor(t, "o aviso único sair", func() bool { return temLinha(m, o.ID) })
	if d := time.Since(t0); d > 1200*time.Millisecond {
		t.Fatalf("saiu em %s, quer ≤ janela", d)
	}
}

func TestJanelaLotePendenteSobreviveAoReinicio(t *testing.T) {
	t.Parallel()
	m, _, st, dir := newMgr(t, "cat", func(o *Options) { optsJanela(o); o.PushDebounce = time.Hour; o.PushUrgente = time.Hour })
	o := novaOrq(t, m, dir)
	avisoParada(m, o.ID, "a", 7)
	if v, err := st.GetMeta(context.Background(), chaveLote(o.ID)); err != nil || !strings.Contains(v, "filha-a") {
		t.Fatalf("lote não foi guardado: %q %v", v, err)
	}
	m2 := New(st, Options{Launcher: m.opt.Launcher, PushDebounce: time.Hour})
	defer m2.Shutdown()
	if !m2.push.temPendente(o.ID) {
		t.Fatal("o lote pendente se perdeu no reinício")
	}
}

func TestJanelaMaeEncerradaLevaLoteParaAMaeAtual(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", optsJanela)
	antiga := novaOrq(t, m, dir)
	nova := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, antiga.ID)
	avisoParada(m, antiga.ID, f.ID, 1)
	// a filha passa para a mãe nova e a antiga encerra durante a janela
	if err := st.ReparentWithEffort(ctx, []string{f.ID}, "", nova.ID, store.Now()); err != nil {
		t.Fatal(err)
	}
	if err := m.End(ctx, antiga.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "o lote chegar na mãe atual", func() bool { return temLinha(m, nova.ID) })
	time.Sleep(800 * time.Millisecond)
	if n := linhasDeAviso(saidaDaMae(t, m, nova.ID)); n != 1 {
		t.Fatalf("%d entregas na mãe atual, quer 1", n)
	}
	m.Apply(ctx, nova.ID, status.Event{Kind: status.Stop})
	if m.push.temPendente(antiga.ID) {
		t.Error("sobrou fila na mãe encerrada")
	}
}
