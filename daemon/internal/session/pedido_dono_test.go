package session

import (
	"context"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 19: item de fila pendente do dono que bloqueia uma ferramenta da sessão (tornar_orquestradora,
// pedir_credencial, pasta externa…) deixa a sessão em precisa_voce; ao decidir, expirar ou fechar, volta ao status por evento.
func TestPedidoPendenteAoDonoMarcaPrecisaVoce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	fila := queue.New(st.DB(), queue.Options{Timeout: 300 * time.Millisecond, OnChanged: func(sessionID string) { m.SincronizarAprovacao(ctx, sessionID) }})
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt}) // o turno segue enquanto a ferramenta espera o dono

	pede := func(kind, chave string) api.QueueItem {
		t.Helper()
		it, _, err := fila.Enqueue(ctx, s.ID, queue.Request{Kind: kind, Command: chave, Risk: api.RiscoMedio, Key: kind + ":" + chave})
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
	quer := func(nome, want string) {
		t.Helper()
		if got := statusOf(m, s.ID); got != want {
			t.Fatalf("%s: status = %q, quer %q", nome, got, want)
		}
	}

	quer("antes do pedido", api.StatusAtiva)
	for _, kind := range []string{api.QueueVirarOrquestradora, api.QueuePedidoOrquestradora, api.QueuePastaExterna, api.QueueCredencial} {
		t.Run(kind+"/aprovado e negado", func(t *testing.T) {
			it := pede(kind, "x")
			quer("pendente", api.StatusPrecisaVoce)
			dec := api.DecisaoNegar
			if kind != api.QueueCredencial {
				dec = api.DecisaoAprovar // credencial só se aprova pelo cartão (grava o valor)
			}
			if _, err := fila.Decide(ctx, it.ID, dec); err != nil {
				t.Fatal(err)
			}
			quer("decidido", api.StatusAtiva)
		})
	}

	t.Run("Continuar aqui (negar) volta a ativa", func(t *testing.T) {
		it := pede(api.QueueVirarOrquestradora, "y")
		quer("pendente", api.StatusPrecisaVoce)
		if _, err := fila.Decide(ctx, it.ID, api.DecisaoNegar); err != nil {
			t.Fatal(err)
		}
		quer("negado", api.StatusAtiva)
	})

	t.Run("dois pedidos e um decidido continua precisa_voce", func(t *testing.T) {
		a := pede(api.QueueVirarOrquestradora, "a")
		b := pede(api.QueuePastaExterna, "b")
		quer("dois pendentes", api.StatusPrecisaVoce)
		if _, err := fila.Decide(ctx, a.ID, api.DecisaoNegar); err != nil {
			t.Fatal(err)
		}
		quer("um decidido", api.StatusPrecisaVoce)
		if _, err := fila.Decide(ctx, b.ID, api.DecisaoNegar); err != nil {
			t.Fatal(err)
		}
		quer("os dois decididos", api.StatusAtiva)
	})

	t.Run("prazo vencido volta a ativa", func(t *testing.T) {
		pede(api.QueueVirarOrquestradora, "z")
		quer("pendente", api.StatusPrecisaVoce)
		waitFor(t, "expirar", func() bool { return statusOf(m, s.ID) == api.StatusAtiva })
	})

	t.Run("fim do turno com pedido pendente não vira parada; ao decidir, parada", func(t *testing.T) {
		it := pede(api.QueueVirarOrquestradora, "w")
		m.Apply(ctx, s.ID, status.Event{Kind: status.Stop})
		quer("Stop com pedido", api.StatusPrecisaVoce)
		if _, err := fila.Decide(ctx, it.ID, api.DecisaoNegar); err != nil {
			t.Fatal(err)
		}
		quer("decidido depois do Stop", api.StatusParada)
	})

	t.Run("reinício do processo mantém o pedido pendente do banco", func(t *testing.T) {
		m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
		it := pede(api.QueueVirarOrquestradora, "r")
		m.Apply(ctx, s.ID, status.Event{Kind: status.ProcessStarted})
		quer("depois do reinício", api.StatusPrecisaVoce)
		if _, err := fila.Decide(ctx, it.ID, api.DecisaoNegar); err != nil {
			t.Fatal(err)
		}
		quer("decidido", api.StatusParada)
	})

	t.Run("pedido de automação não prende a sessão", func(t *testing.T) {
		m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
		pede(api.QueueAutomacao, "a")
		quer("automação pendente", api.StatusAtiva)
	})
}
