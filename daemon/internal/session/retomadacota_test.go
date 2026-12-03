package session

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 144: sessão parada por limite_conta sem conta livre volta sozinha quando a janela de cota reabre.

var t0Cota = time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)

const folgaTeste = 20 * time.Millisecond

// reaberturaEm devolve o gancho ReaberturaConta que diz "a janela reabre daqui a d (pelo relógio injetado)".
func reaberturaEm(d time.Duration, chamadas *atomic.Int32) func(context.Context, string) (time.Time, bool) {
	return func(context.Context, string) (time.Time, bool) {
		if chamadas != nil {
			chamadas.Add(1)
		}
		return t0Cota.Add(d), true
	}
}

// mgrRetomadaCota: sem conta livre (o caso do plano), relógio parado em t0Cota, folga curta.
func mgrRetomadaCota(t *testing.T, a *autoFake, reabre func(context.Context, string) (time.Time, bool)) (*Manager, string, string) {
	t.Helper()
	m, _, _, dir, recebido := mgrMover(t, func(o *Options) {
		o.ContaLivre = contaLivre("", false, nil)
		o.ReaberturaConta = reabre
		o.Relogio = func() time.Time { return t0Cota }
		o.FolgaReabertura = folgaTeste
		o.PendingAfter = time.Minute
	})
	m.LigarAutomacao(a, nil)
	return m, dir, recebido
}

func continuesRecebidos(t *testing.T, recebido string) int {
	t.Helper()
	b, _ := os.ReadFile(recebido)
	return strings.Count(string(b), mensagemContinuar)
}

func agendadaPara(t *testing.T, m *Manager, id string) string {
	t.Helper()
	ev := eventosDoTipo(t, m.st, id, EventoRetomadaCotaAgendada)
	if len(ev) != 1 {
		t.Fatalf("eventos %s = %d, quer 1", EventoRetomadaCotaAgendada, len(ev))
	}
	var d struct{ At string }
	_ = json.Unmarshal([]byte(ev[0]), &d)
	return d.At
}

func TestRetomadaCotaAgendaNoHorarioDaReaberturaEDisparaUmaVez(t *testing.T) {
	t.Parallel()
	a := &autoFake{dec: automacao.Executar}
	m, dir, recebido := mgrRetomadaCota(t, a, reaberturaEm(150*time.Millisecond, nil))
	mae := parada(t, m, dir)
	m.SetOrchestrator(context.Background(), mae, true)
	f := novaFilha(t, m, dir, mae)
	limiteDaConta(t, m, f.ID)

	// relógio injetado: reabertura (t0+150ms) + folga, em UTC, calculada à mão
	waitFor(t, "o agendamento gravado", func() bool { return len(eventosDoTipo(t, m.st, f.ID, EventoRetomadaCotaAgendada)) == 1 })
	if got, quer := agendadaPara(t, m, f.ID), t0Cota.Add(150*time.Millisecond+folgaTeste).Format(time.RFC3339); got != quer {
		t.Errorf("at = %s, quer %s", got, quer)
	}
	waitFor(t, "o continue na reabertura", func() bool { return continuesRecebidos(t, recebido) == 1 })
	waitFor(t, "o registro do porquê", func() bool { _, r := a.n(); return r == 1 })
	time.Sleep(300 * time.Millisecond)
	if n := continuesRecebidos(t, recebido); n != 1 {
		t.Fatalf("continue = %d, quer 1", n)
	}
	if n := len(eventosDoTipo(t, m.st, f.ID, EventoRetomadaCota)); n != 1 {
		t.Fatalf("eventos %s = %d, quer 1", EventoRetomadaCota, n)
	}
	if p := a.pedidos[0]; p.Sessao != mae || p.Tipo != api.AutoTrocarConta || p.Alvo != AlvoRetomadaCota+f.ID {
		t.Errorf("pedido = %+v: o cartão da executora vai para a mãe, com alvo retomar:<sessão>", p)
	}
}

func TestRetomadaCotaComContaLivreMoveENaoAgenda(t *testing.T) {
	t.Parallel()
	a := &autoFake{dec: automacao.Executar}
	m, _, _, dir, _ := mgrMover(t, func(o *Options) {
		o.ContaLivre = contaLivre("secundaria", true, nil)
		o.ReaberturaConta = reaberturaEm(time.Millisecond, nil)
		o.Relogio = func() time.Time { return t0Cota }
	})
	m.LigarAutomacao(a, nil)
	mae := parada(t, m, dir)
	m.SetOrchestrator(context.Background(), mae, true)
	f := novaFilha(t, m, dir, mae)
	limiteDaConta(t, m, f.ID)
	esperaNaConta(t, m, "secundaria", f.ID)
	time.Sleep(200 * time.Millisecond)
	if n := len(eventosDoTipo(t, m.st, f.ID, EventoRetomadaCotaAgendada)); n != 0 {
		t.Fatalf("agendou a retomada tendo movido a sessão para conta livre (%d eventos)", n)
	}
}

func TestRetomadaCota429RepetidoNaoEntraEmLaco(t *testing.T) {
	t.Parallel()
	a := &autoFake{dec: automacao.Executar}
	m, dir, recebido := mgrRetomadaCota(t, a, reaberturaEm(50*time.Millisecond, nil))
	mae := parada(t, m, dir)
	m.SetOrchestrator(context.Background(), mae, true)
	f := novaFilha(t, m, dir, mae)
	limiteDaConta(t, m, f.ID)
	waitFor(t, "o primeiro continue", func() bool { return continuesRecebidos(t, recebido) == 1 })
	waitFor(t, "a sessão voltar a trabalhar", func() bool { return statusOf(m, f.ID) == api.StatusAtiva })
	// o continue bate no limite de novo (a janela não tinha reaberto de fato)
	limiteDaConta(t, m, f.ID)
	time.Sleep(400 * time.Millisecond)
	if n := continuesRecebidos(t, recebido); n != 1 {
		t.Fatalf("continue = %d, quer 1 (1 retomada por janela)", n)
	}
	if n := len(eventosDoTipo(t, m.st, f.ID, EventoRetomadaCotaAgendada)); n != 1 {
		t.Fatalf("agendamentos = %d, quer 1: o 429 repetido não agenda outra", n)
	}
	if s, _ := m.Get(context.Background(), f.ID); s.Status != api.StatusParada || s.StoppedReason != StopLimiteConta {
		t.Fatalf("sessão = %s/%s, quer parada por limite_conta esperando o dono", s.Status, s.StoppedReason)
	}
}

func TestRetomadaCotaDonoEscreveuAntesDaHoraCancela(t *testing.T) {
	t.Parallel()
	a := &autoFake{dec: automacao.Executar}
	m, dir, recebido := mgrRetomadaCota(t, a, reaberturaEm(500*time.Millisecond, nil))
	mae := parada(t, m, dir)
	m.SetOrchestrator(context.Background(), mae, true)
	f := novaFilha(t, m, dir, mae)
	limiteDaConta(t, m, f.ID)
	waitFor(t, "o agendamento", func() bool { return len(eventosDoTipo(t, m.st, f.ID, EventoRetomadaCotaAgendada)) == 1 })
	if err := m.InputDoDono(context.Background(), f.ID, "eu mesmo continuo"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "o cancelamento", func() bool { return len(eventosDoTipo(t, m.st, f.ID, EventoRetomadaCotaCancelada)) == 1 })
	if n := continuesRecebidos(t, recebido); n != 0 {
		t.Fatalf("mandou %d continue por cima do dono", n)
	}
	if n := len(eventosDoTipo(t, m.st, f.ID, EventoRetomadaCota)); n != 0 {
		t.Fatalf("eventos %s = %d, quer 0", EventoRetomadaCota, n)
	}
}

func TestRetomadaCotaAutomacaoNaoExecutaSemOkDoDono(t *testing.T) {
	t.Parallel()
	casos := []struct {
		nome       string
		dec        automacao.Decisao
		cancelaPor string
	}{
		{"nunca: dono desligou a automação", automacao.Nao, "automacao_desligada"},
		{"perguntar: vira cartão e não manda sozinha", automacao.Perguntar, "cartao_para_o_dono"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			t.Parallel()
			a := &autoFake{dec: c.dec}
			m, dir, recebido := mgrRetomadaCota(t, a, reaberturaEm(50*time.Millisecond, nil))
			mae := parada(t, m, dir)
			m.SetOrchestrator(context.Background(), mae, true)
			f := novaFilha(t, m, dir, mae)
			limiteDaConta(t, m, f.ID)
			waitFor(t, "o desfecho do agendamento", func() bool { return len(eventosDoTipo(t, m.st, f.ID, EventoRetomadaCotaCancelada)) == 1 })
			if ev := eventosDoTipo(t, m.st, f.ID, EventoRetomadaCotaCancelada)[0]; !strings.Contains(ev, c.cancelaPor) {
				t.Errorf("cancelamento = %s, quer motivo %s", ev, c.cancelaPor)
			}
			time.Sleep(200 * time.Millisecond)
			if n := continuesRecebidos(t, recebido); n != 0 {
				t.Fatalf("mandou %d continue sem a automação liberar", n)
			}
			if c.dec == automacao.Perguntar { // o dono aprova o cartão: o Executor manda o continue, uma vez
				if err := m.TrocarContaPorAutomacao(context.Background(), AlvoRetomadaCota+f.ID); err != nil {
					t.Fatal(err)
				}
				waitFor(t, "o continue do cartão aprovado", func() bool { return continuesRecebidos(t, recebido) == 1 })
				if err := m.TrocarContaPorAutomacao(context.Background(), AlvoRetomadaCota+f.ID); err == nil {
					t.Error("o mesmo cartão aprovado duas vezes retomou de novo")
				}
			}
		})
	}
}

func TestRetomadaCotaOrquestradoraRecebeSoOCartaoNaPropriaSessao(t *testing.T) {
	t.Parallel()
	a := &autoFake{dec: automacao.Perguntar}
	m, dir, recebido := mgrRetomadaCota(t, a, reaberturaEm(50*time.Millisecond, nil))
	mae := parada(t, m, dir)
	m.SetOrchestrator(context.Background(), mae, true)
	limiteDaConta(t, m, mae)
	waitFor(t, "o cartão", func() bool { n, _ := a.n(); return n == 1 })
	if p := a.pedidos[0]; p.Sessao != mae || p.Alvo != AlvoRetomadaCota+mae {
		t.Fatalf("pedido = %+v, quer cartão na própria orquestradora", p)
	}
	time.Sleep(200 * time.Millisecond)
	if n := continuesRecebidos(t, recebido); n != 0 {
		t.Fatalf("a orquestradora recebeu %d continue sem o dono aprovar", n)
	}
}

func TestRetomadaCotaSemHorarioDeReaberturaNaoAgenda(t *testing.T) {
	t.Parallel()
	a := &autoFake{dec: automacao.Executar}
	m, dir, recebido := mgrRetomadaCota(t, a, func(context.Context, string) (time.Time, bool) { return time.Time{}, false })
	mae := parada(t, m, dir)
	m.SetOrchestrator(context.Background(), mae, true)
	f := novaFilha(t, m, dir, mae)
	limiteDaConta(t, m, f.ID)
	time.Sleep(300 * time.Millisecond)
	if n := len(eventosDoTipo(t, m.st, f.ID, EventoRetomadaCotaAgendada)); n != 0 || continuesRecebidos(t, recebido) != 0 {
		t.Fatalf("inventou um horário: agendamentos=%d", n)
	}
}

// Reinício: o agendamento está no banco; o daemon novo refaz o timer e manda o continue uma vez, sem gravar outro agendamento.
func TestRetomadaCotaReinicioPreservaOAgendamento(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", func(o *Options) {
		o.ContaLivre = contaLivre("", false, nil)
		o.ReaberturaConta = reaberturaEm(time.Hour, nil) // o daemon antigo nunca chega a enviar
		o.Relogio = func() time.Time { return t0Cota }
		o.PendingAfter = time.Minute
	})
	m.LigarAutomacao(&autoFake{dec: automacao.Executar}, nil)
	id := novaSessao(t, m, dir)
	limiteDaConta(t, m, id)
	waitFor(t, "o agendamento", func() bool { return contaEventos(t, st, id, EventoRetomadaCotaAgendada) == 1 })
	m.Shutdown()

	a2 := &autoFake{dec: automacao.Executar}
	fl := &fakeLauncher{script: "cat"}
	m2 := New(st, Options{Launcher: fl, PendingAfter: time.Minute, EnterDelay: 10 * time.Millisecond, StopGrace: time.Second,
		RecuoRetomada: []time.Duration{recuoTeste}, ContaLivre: contaLivre("", false, nil), ReaberturaConta: reaberturaEm(time.Hour, nil),
		Relogio: func() time.Time { return t0Cota.Add(2 * time.Hour) }}) // já passou da reabertura
	m2.LigarAutomacao(a2, nil)
	t.Cleanup(m2.Shutdown)
	if _, errs := m2.RestoreOnStart(ctx); len(errs) != 0 {
		t.Fatal(errs)
	}
	waitFor(t, "o continue do daemon novo", func() bool { return continuesEnviados(t, m2, id) == 1 })
	time.Sleep(4 * recuoTeste)
	if n := continuesEnviados(t, m2, id); n != 1 {
		t.Fatalf("continue = %d, quer 1", n)
	}
	if n := contaEventos(t, st, id, EventoRetomadaCotaAgendada); n != 1 {
		t.Errorf("agendamentos = %d, quer 1 (o reinício não regrava)", n)
	}
	if n := contaEventos(t, st, id, EventoRetomadaCota); n != 1 {
		t.Errorf("%s = %d, quer 1", EventoRetomadaCota, n)
	}
}

// Sessão sem mãe e sem motor de automações (testes/embutido): a retomada sai sem pergunta.
func TestRetomadaCotaSemMotorDeAutomacaoEnviaDireto(t *testing.T) {
	t.Parallel()
	m, _, _, dir, recebido := mgrMover(t, func(o *Options) {
		o.ReaberturaConta = reaberturaEm(50*time.Millisecond, nil)
		o.Relogio = func() time.Time { return t0Cota }
		o.FolgaReabertura = folgaTeste
	})
	id := parada(t, m, dir)
	m.Apply(context.Background(), id, status.Event{Kind: status.UserPrompt})
	m.Apply(context.Background(), id, status.Event{Kind: status.Stop, Err: "rate_limit", ErrDetail: "usage limit"})
	waitFor(t, "o continue", func() bool { return continuesRecebidos(t, recebido) == 1 })
}
