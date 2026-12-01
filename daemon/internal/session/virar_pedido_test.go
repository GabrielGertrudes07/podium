package session

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 71 (C): a sessão PEDE ao dono para virar orquestradora; só a aprovação dele marca.

// filaFalsa faz o papel do queue.Service: um pedido pendente por sessão, repetido devolve o mesmo.
type filaFalsa struct {
	mu    sync.Mutex
	itens map[string]api.QueueItem
	n     int
}

func (f *filaFalsa) pedir(_ context.Context, id, motivo string) (api.QueueItem, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if it, ok := f.itens[id]; ok && it.Status == api.QueuePendente {
		return it, false, nil
	}
	if f.itens == nil {
		f.itens = map[string]api.QueueItem{}
	}
	f.n++
	it := api.QueueItem{ID: "q" + string(rune('0'+f.n)), SessionID: id, Kind: api.QueueVirarOrquestradora, Command: motivo, Status: api.QueuePendente}
	f.itens[id] = it
	return it, true, nil
}

// fechar marca o item da sessão como decidido (a fila de verdade faz isso antes de chamar o gancho).
func (f *filaFalsa) fechar(id, st string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.itens[id]
	it.Status = st
	f.itens[id] = it
}

func (f *filaFalsa) pedidos() int { f.mu.Lock(); defer f.mu.Unlock(); return f.n }

func esperarMarca(t *testing.T, m *Manager, id string, quer bool) api.Session {
	t.Helper()
	var s api.Session
	for i := 0; i < 300; i++ {
		s, _ = m.Get(context.Background(), id)
		if s.Orchestrator == quer {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("orchestrator = %v, queria %v", s.Orchestrator, quer)
	return s
}

func TestPedirParaVirarCriaPedidoSemMarcar(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := &filaFalsa{}
	m, _, st, dir := newMgr(t, "cat", func(o *Options) { o.PedirVirar = f.pedir })
	id := ativaViva(t, m, dir)

	_, it, err := m.PedirParaVirar(ctx, id, api.BecomeOrchestratorRequest{Motivo: "  2 frentes: backend e app  ", Titulo: "ignorado"})
	if err != nil || it == nil || it.Kind != api.QueueVirarOrquestradora || it.Command != "2 frentes: backend e app" {
		t.Fatalf("pedido = %+v %v", it, err)
	}
	if s, _ := m.Get(ctx, id); s.Orchestrator || s.Title == "ignorado" {
		t.Fatalf("a sessão mudou antes da aprovação: %+v", s)
	}
	if ok, _ := st.HasEvent(ctx, id, "orchestrator_ask"); !ok {
		t.Error("o pedido não deixou evento orchestrator_ask na linha do tempo")
	}
	// repetido: o mesmo item, sem novo pedido
	_, again, err := m.PedirParaVirar(ctx, id, api.BecomeOrchestratorRequest{Motivo: "outra redação"})
	if err != nil || again == nil || again.ID != it.ID || f.pedidos() != 1 {
		t.Fatalf("repetido = %+v %v, pedidos %d (queria o mesmo item e 1 pedido)", again, err, f.pedidos())
	}
}

func TestPedirParaVirarRecusasNaoCriamPedido(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := &filaFalsa{}
	m, _, st, dir := newMgr(t, "cat", func(o *Options) { o.PedirVirar = f.pedir })
	id := ativaViva(t, m, dir)

	var inv *InvalidError
	if _, _, err := m.PedirParaVirar(ctx, id, api.BecomeOrchestratorRequest{Motivo: "  "}); !errors.As(err, &inv) {
		t.Errorf("sem motivo = %v, queria InvalidError", err)
	}
	// chave desligada: nem pede
	_ = m.SetOrquestracaoAutomatica(ctx, api.OrchAutoDesligada)
	var c *ConflictError
	if _, _, err := m.PedirParaVirar(ctx, id, api.BecomeOrchestratorRequest{Motivo: "x"}); !errors.As(err, &c) {
		t.Errorf("chave desligada = %v, queria ConflictError", err)
	}
	_ = m.SetOrquestracaoAutomatica(ctx, api.OrchAutoLigada)
	// o dono desmarcou antes: não pede de novo
	_ = st.AddEvent(ctx, id, eventoDonoDesmarcou, "{}", store.Now())
	if _, _, err := m.PedirParaVirar(ctx, id, api.BecomeOrchestratorRequest{Motivo: "x"}); !errors.As(err, &c) {
		t.Errorf("dono desmarcou = %v, queria ConflictError", err)
	}
	if f.pedidos() != 0 {
		t.Errorf("%d pedidos criados, queria 0", f.pedidos())
	}
}

func TestAprovadoPeloDonoVira(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := &filaFalsa{}
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { o.PedirVirar = f.pedir })
	id := ativaViva(t, m, dir)
	_, it, _ := m.PedirParaVirar(ctx, id, api.BecomeOrchestratorRequest{Motivo: "duas frentes"})

	// vencido e decidido pela orquestradora não contam como "sim do dono"
	for _, x := range []api.QueueItem{
		{ID: it.ID, SessionID: id, Kind: api.QueueVirarOrquestradora, Status: api.QueueAprovado, DecidedBy: "orquestradora:x", Command: "duas frentes"},
		{ID: it.ID, SessionID: id, Kind: api.QueueAprovacao, Status: api.QueueAprovado, DecidedBy: "dono", Command: "duas frentes"},
	} {
		m.PedidoVirarDecidido(x)
	}
	time.Sleep(100 * time.Millisecond)
	if s, _ := m.Get(ctx, id); s.Orchestrator {
		t.Fatal("virou sem a aprovação do dono neste tipo de pedido")
	}

	m.PedidoVirarDecidido(api.QueueItem{ID: it.ID, SessionID: id, Kind: api.QueueVirarOrquestradora, Status: api.QueueAprovado, DecidedBy: "dono", Command: "duas frentes"})
	s := esperarMarca(t, m, id, true)
	if s.OrchestratorReason != "duas frentes" {
		t.Errorf("motivo = %q", s.OrchestratorReason)
	}
}

// A decisão do dono vale mais que a chave desligada nos Ajustes e que um "voltar a normal" anterior.
func TestAprovadoPeloDonoVenceChaveDesligadaEDesmarcacaoAnterior(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := &filaFalsa{}
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { o.PedirVirar = f.pedir })
	id := ativaViva(t, m, dir)
	_, it, _ := m.PedirParaVirar(ctx, id, api.BecomeOrchestratorRequest{Motivo: "duas frentes"})
	_ = m.SetOrquestracaoAutomatica(ctx, api.OrchAutoDesligada)
	m.PedidoVirarDecidido(api.QueueItem{ID: it.ID, SessionID: id, Kind: api.QueueVirarOrquestradora, Status: api.QueueAprovado, DecidedBy: "dono", Command: "duas frentes"})
	esperarMarca(t, m, id, true)
}

func TestRecusadoPeloDonoNaoViraENaoPedeDeNovoAteOProximoPrompt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := &filaFalsa{}
	m, _, st, dir := newMgr(t, "cat", func(o *Options) { o.PedirVirar = f.pedir })
	id := ativaViva(t, m, dir)
	_, it, _ := m.PedirParaVirar(ctx, id, api.BecomeOrchestratorRequest{Motivo: "duas frentes"})
	f.fechar(id, api.QueueNegado)
	m.PedidoVirarDecidido(api.QueueItem{ID: it.ID, SessionID: id, Kind: api.QueueVirarOrquestradora, Status: api.QueueNegado, DecidedBy: "dono", Command: "duas frentes"})

	// o gancho da fila grava a recusa em goroutine: espera o evento (sem chamar PedirParaVirar, que criaria um pedido novo
	// se a recusa ainda não estivesse registrada e quebraria a contagem de pedidos abaixo)
	for i := 0; i < 300; i++ {
		if ok, _ := st.HasEvent(ctx, id, "orchestrator_declined"); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	var c *ConflictError
	if _, _, err := m.PedirParaVirar(ctx, id, api.BecomeOrchestratorRequest{Motivo: "duas frentes"}); !errors.As(err, &c) {
		t.Fatal("depois de recusar, pedir de novo na mesma tarefa devia dar ConflictError")
	}
	if s, _ := m.Get(ctx, id); s.Orchestrator {
		t.Fatal("virou apesar da recusa")
	}
	if ok, _ := st.HasEvent(ctx, id, "orchestrator_declined"); !ok {
		t.Error("a recusa não ficou na linha do tempo (orchestrator_declined)")
	}
	n := f.pedidos()
	// o dono escreve um prompt novo: é outra tarefa, o pedido volta a valer
	m.Apply(ctx, id, status.Event{Kind: status.UserPrompt})
	if _, it2, err := m.PedirParaVirar(ctx, id, api.BecomeOrchestratorRequest{Motivo: "tarefa nova"}); err != nil || it2 == nil {
		t.Fatalf("depois do prompt novo = %+v %v, queria um pedido novo", it2, err)
	}
	if f.pedidos() != n+1 {
		t.Errorf("pedidos = %d, queria %d", f.pedidos(), n+1)
	}
}

func TestSemPedirVirarConfiguradoRecusaEmVezDeMarcar(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	id := ativaViva(t, m, dir)
	var c *ConflictError
	if _, _, err := m.PedirParaVirar(ctx, id, api.BecomeOrchestratorRequest{Motivo: "x"}); !errors.As(err, &c) {
		t.Fatalf("sem fila = %v, queria ConflictError (nunca marcar sem o dono)", err)
	}
	if s, _ := m.Get(ctx, id); s.Orchestrator {
		t.Fatal("virou sem fila nem dono")
	}
}
