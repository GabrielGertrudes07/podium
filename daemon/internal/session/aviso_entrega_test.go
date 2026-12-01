package session

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 54: o aviso à mãe (e o pedido do dono) é entregue PELO MENOS UMA VEZ. Antes, o lote era esvaziado e gravado vazio ANTES de
// digitar; falha do Input, teto de 30/h ou um kill -9 no meio perdiam o aviso (incidente de 30/11: "8 executoras concluídas sem
// aviso"). O agente falso é `cat` (o texto digitado aparece duas vezes na saída: eco do PTY + o cat; por isso linhasDeAviso).

func optsEntrega(o *Options) {
	optsPush(o)
	o.AvisoRecuoBase = 40 * time.Millisecond
	o.AvisoConfirma = 50 * time.Millisecond
}

// Input falso que falha na 1ª chamada e depois aceita (delegando ao Input real): o aviso chega exatamente 1×.
func TestAvisoQueFalhouNaDigitacaoVoltaAoLoteEChegaExatamenteUmaVez(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", optsEntrega)
	var chamadas atomic.Int32
	m.entradaAviso = func(ctx context.Context, id, texto string) error {
		if chamadas.Add(1) == 1 {
			return errors.New("pty indisponível")
		}
		return m.Input(ctx, id, texto)
	}
	o := novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, o.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	waitFor(t, "o aviso chegar na 2ª tentativa", func() bool { return strings.Contains(saidaDaMae(t, m, o.ID), "[Podium]") })
	maeResponde(ctx, m, o.ID)
	time.Sleep(400 * time.Millisecond) // sobra de tempo para uma 3ª entrega indevida aparecer
	if n := linhasDeAviso(saidaDaMae(t, m, o.ID)); n != 1 {
		t.Fatalf("o aviso chegou %d vezes, quer exatamente 1", n)
	}
	if c := chamadas.Load(); c != 2 {
		t.Fatalf("%d tentativas de digitar, quer 2 (1 falha + 1 entrega)", c)
	}
	if m.push.temPendente(o.ID) {
		t.Fatal("o aviso entregue continua na fila")
	}
	if v, _ := m.st.GetMeta(ctx, chaveLote(o.ID)); v != "" {
		t.Fatalf("lote persistido depois da entrega devia estar vazio: %q", v)
	}
}

// Teto de PushCapHour estourado: o aviso NÃO some; fica na fila (e no banco) e sai quando a janela da hora abrir.
func TestAvisoQueBateuNoTetoPorHoraSaiNaJanelaSeguinte(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { optsEntrega(o); o.PushCapHour = 1 })
	o := novaOrq(t, m, dir)
	f1 := filhaTrabalhando(t, m, dir, o.ID)
	m.Apply(ctx, f1.ID, status.Event{Kind: status.Stop})
	waitFor(t, "o 1º aviso", func() bool { return strings.Contains(saidaDaMae(t, m, o.ID), "[Podium]") })
	maeResponde(ctx, m, o.ID)

	f2 := filhaTrabalhando(t, m, dir, o.ID)
	m.Apply(ctx, f2.ID, status.Event{Kind: status.Stop})
	time.Sleep(400 * time.Millisecond) // além do debounce: o teto segura o 2º
	if n := linhasDeAviso(saidaDaMae(t, m, o.ID)); n != 1 {
		t.Fatalf("%d avisos com o teto de 1/h, quer 1", n)
	}
	if !m.push.temPendente(o.ID) {
		t.Fatal("o aviso barrado pelo teto sumiu da fila")
	}
	if v, _ := m.st.GetMeta(ctx, chaveLote(o.ID)); !strings.Contains(v, f2.ID) {
		t.Fatalf("o aviso barrado pelo teto não está no lote persistido: %q", v)
	}
	// a janela da hora abre (a entrega antiga sai da contagem) e o lote é tentado de novo
	a := m.push
	a.mu.Lock()
	a.maes[o.ID].enviados = nil
	a.maes[o.ID].prazo = time.Time{}
	a.mu.Unlock()
	m.tentarAviso(o.ID)
	waitFor(t, "o 2º aviso na janela seguinte", func() bool { return linhasDeAviso(saidaDaMae(t, m, o.ID)) == 2 })
	if !strings.Contains(saidaDaMae(t, m, o.ID), "parada") {
		t.Fatal("a linha do 2º aviso não saiu")
	}
}

// O pedido do dono deixado antes do reinício (nada em memória, só a caixa no banco) chega à mãe depois da subida.
func TestPedidoDoDonoPendenteNoBancoChegaNaMaeDepoisDoReinicio(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, optsEntrega)
	o := novaOrq(t, m, dir)
	prontas(t, m, o.ID)
	vincularEsforco(t, st, "ef1", o.ID, "alfa")
	m.Apply(ctx, o.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, o.ID, status.Event{Kind: status.Stop}) // a mãe está parada ao reiniciar
	if _, _, err := st.AddPedidoDono(ctx, "ef1", "priorize o plano 7", "c1", store.Now()); err != nil {
		t.Fatal(err)
	}
	// o daemon morre antes de qualquer AvisarPedidoDono chegar à fila: só o banco sabe do pedido
	m.Shutdown()
	fl := &fakeLauncher{script: roteiroSemEco}
	m2 := New(st, Options{Launcher: fl, PendingAfter: time.Minute, EnterDelay: 10 * time.Millisecond, StopGrace: time.Second})
	optsEntrega(&m2.opt)
	t.Cleanup(m2.Shutdown)
	if _, errs := m2.RestoreOnStart(ctx); len(errs) != 0 {
		t.Fatalf("RestoreOnStart: %v", errs)
	}
	waitFor(t, "o pedido chegar na mãe", func() bool { return strings.Contains(saida(t, m2, o.ID), "priorize o plano 7") })
	maeResponde(ctx, m2, o.ID)
	waitFor(t, "o pedido ficar entregue", func() bool { return estadoDosPedidos(t, st, "ef1")[0].Estado == store.PedidoEntregue })
}

// Corte entre tirar o aviso da fila e digitar (o kill -9 do incidente): o item continua no lote persistido e um daemon novo o recarrega.
func TestAvisoSobreviveAoCorteEntreEsvaziarEDigitar(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", optsEntrega)
	digitando := make(chan struct{})
	soltar := make(chan struct{})
	var uma sync.Once
	m.entradaAviso = func(ctx context.Context, id, texto string) error {
		uma.Do(func() { close(digitando) })
		<-soltar // o daemon "morre" aqui: nada foi digitado
		return errors.New("daemon morreu")
	}
	t.Cleanup(func() { close(soltar) })
	o := novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, o.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	select {
	case <-digitando:
	case <-time.After(5 * time.Second):
		t.Fatal("o aviso nunca chegou à digitação")
	}
	v, _ := st.GetMeta(ctx, chaveLote(o.ID))
	if !strings.Contains(v, f.ID) {
		t.Fatalf("no meio da digitação o lote persistido perdeu o aviso (um kill -9 agora o perderia): %q", v)
	}
	// o daemon novo, sobre o mesmo banco, recarrega o aviso
	m2 := New(st, Options{Launcher: &fakeLauncher{script: "cat"}})
	t.Cleanup(m2.Shutdown)
	if !m2.push.temPendente(o.ID) {
		t.Fatal("o daemon novo não recarregou o aviso que estava no meio da digitação")
	}
}
