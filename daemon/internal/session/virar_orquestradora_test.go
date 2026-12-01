package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 57 (A): virar/desvirar orquestradora a qualquer momento, sem esperar a sessão parar e sem beco sem saída.

const linhaDeInterrupcao = `{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}` + "\n"

// mgrVirar sobe um Manager cujo "agente" grava o que o terminal recebe e cujo arquivo de sessão é controlado pelo teste.
func mgrVirar(t *testing.T) (m *Manager, fl *fakeLauncher, dir, recebido, arq string) {
	t.Helper()
	dir = t.TempDir()
	recebido = filepath.Join(dir, "recebido.bin")
	arq = filepath.Join(dir, "sessao.jsonl")
	if err := os.WriteFile(arq, []byte(`{"type":"user"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, fl, _, _ = newMgr(t, "stty raw -echo; cat >> "+recebido, func(o *Options) {
		o.MoverEspera = 700 * time.Millisecond
		o.MoverPoll = 10 * time.Millisecond
		o.Transcript = func(store.Session) string { return arq }
	})
	return
}

func acrescenta(t *testing.T, arq, linha string) {
	t.Helper()
	f, err := os.OpenFile(arq, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(linha); err != nil {
		t.Fatal(err)
	}
}

// O fluxo do dono: sessão trabalhando → "Virar orquestradora" (confirmando a interrupção) → ela para, vira e volta com o MCP e a mensagem.
func TestVirarOrquestradoraEmTurnoInterrompeReabreComMCPEMensagem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, dir, recebido, arq := mgrVirar(t)
	id := ativaViva(t, m, dir)
	antes := nSpecs(fl)

	out, err := m.SetOrchestratorOpts(ctx, id, api.OrchestratorRequest{Orchestrator: true, Interrupt: true})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Orchestrator || !out.OrchestratorPending {
		t.Fatalf("a marca vale na hora e a reabertura fica pendente: orchestrator=%v pending=%v", out.Orchestrator, out.OrchestratorPending)
	}
	waitFor(t, "o Esc no terminal", func() bool { return strings.Contains(recebeu(recebido), "\x1b") })
	if n := strings.Count(recebeu(recebido), "\x1b"); n != 1 {
		t.Fatalf("Esc enviados = %d, quer 1", n)
	}
	if nSpecs(fl) != antes {
		t.Fatal("reabriu antes de a sessão parar")
	}
	acrescenta(t, arq, linhaDeInterrupcao) // o Claude real só grava isto no arquivo de sessão (sem hook Stop)

	waitFor(t, "reabrir como orquestradora", func() bool { return nSpecs(fl) == antes+1 })
	sp := fl.last()
	if !sp.Session.Orchestrator || !sp.Resume {
		t.Fatalf("a subida devia ser resume COM o MCP de orquestradora: %+v", sp)
	}
	if sp.Prompt != MensagemVirouOrquestradora {
		t.Fatalf("mensagem de retomada = %q", sp.Prompt)
	}
	s, _ := m.Get(ctx, id)
	if !s.Orchestrator || s.OrchestratorPending || s.EndedAt != nil {
		t.Fatalf("depois: orchestrator=%v pending=%v encerrada=%v", s.Orchestrator, s.OrchestratorPending, s.EndedAt)
	}
}

// Sessão parada: nada a interromper; reabre já e SEM a mensagem de "turno interrompido" (nada foi interrompido).
func TestVirarOrquestradoraParadaNaoInterrompeNemMandaMensagem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, dir, recebido, _ := mgrVirar(t)
	id := parada(t, m, dir)
	antes := nSpecs(fl)
	if _, err := m.SetOrchestratorOpts(ctx, id, api.OrchestratorRequest{Orchestrator: true, Interrupt: true}); err != nil {
		t.Fatal(err)
	}
	if nSpecs(fl) != antes+1 || !fl.last().Session.Orchestrator || fl.last().Prompt != "" {
		t.Fatalf("parada: reabre já, com MCP e sem mensagem: %+v (lançamentos %d→%d)", fl.last(), antes, nSpecs(fl))
	}
	if strings.Contains(recebeu(recebido), "\x1b") {
		t.Error("mandou Esc para uma sessão parada")
	}
}

// Esc que não faz a sessão parar: nada se perde, a pendência segue valendo e, na parada natural, reabre SEM a mensagem de interrompida.
func TestVirarOrquestradoraQueNaoParaDeixaPendenteSemMensagemFalsa(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, dir, _, _ := mgrVirar(t)
	st := m.st
	id := ativaViva(t, m, dir)
	antes := nSpecs(fl)
	if _, err := m.SetOrchestratorOpts(ctx, id, api.OrchestratorRequest{Orchestrator: true, Interrupt: true}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "o evento de interrupção que falhou", func() bool { return len(eventosDoTipo(t, st, id, "orchestrator_interrupt_failed")) == 1 })
	if s, _ := m.Get(ctx, id); !s.Orchestrator || !s.OrchestratorPending || nSpecs(fl) != antes {
		t.Fatalf("a pendência tem de continuar: orchestrator=%v pending=%v lançamentos %d→%d", s.Orchestrator, s.OrchestratorPending, antes, nSpecs(fl))
	}
	m.Apply(ctx, id, status.Event{Kind: status.Stop}) // o turno acabou sozinho
	waitFor(t, "reabrir na parada natural", func() bool { return nSpecs(fl) == antes+1 })
	if sp := fl.last(); !sp.Session.Orchestrator || sp.Prompt != "" {
		t.Fatalf("parada natural: com MCP e sem a mensagem de interrompida: %+v", sp)
	}
}

// Plano 71 (A): voltar a normal com executora viva é SEMPRE recusado no daemon (o front só esconde a ação); "end"/"keep" do plano 57
// viraram campo ignorado. Sem filhas, ou só com filhas encerradas, volta.
func TestDesvirarComExecutorasVivasERecusado(t *testing.T) {
	t.Parallel()
	for _, children := range []string{"", api.ChildrenKeep, api.ChildrenEnd, "talvez"} {
		t.Run("children="+children, func(t *testing.T) {
			ctx := context.Background()
			m, _, st, dir := newMgr(t, "cat", nil)
			mae := parada(t, m, dir)
			if _, err := m.SetOrchestrator(ctx, mae, true); err != nil {
				t.Fatal(err)
			}
			f1 := novaFilha(t, m, dir, mae)
			f2 := novaFilha(t, m, dir, mae)
			var ac *ActiveChildrenError
			_, err := m.SetOrchestratorOpts(ctx, mae, api.OrchestratorRequest{Orchestrator: false, Children: children})
			if !errors.As(err, &ac) || ac.N != 2 {
				t.Fatalf("erro = %v, quer ActiveChildrenError com 2", err)
			}
			s, _ := m.Get(ctx, mae)
			if !s.Orchestrator || s.EndedAt != nil {
				t.Errorf("a mãe tem de seguir orquestradora e viva: %+v", s)
			}
			for _, k := range []string{f1.ID, f2.ID} {
				if f, _ := m.Get(ctx, k); f.EndedAt != nil {
					t.Errorf("executora %s foi encerrada pela recusa", k)
				}
			}
			if n := len(eventosDoTipo(t, st, mae, "orchestrator_off")); n != 0 {
				t.Errorf("a recusa não pode gravar o evento de dono desmarcou (%d)", n)
			}
		})
	}
}

func TestDesvirarSemExecutorasVivasVolta(t *testing.T) {
	t.Parallel()
	for _, nome := range []string{"sem filhas", "só filhas encerradas"} {
		t.Run(nome, func(t *testing.T) {
			ctx := context.Background()
			m, _, _, dir := newMgr(t, "cat", nil)
			mae := parada(t, m, dir)
			if _, err := m.SetOrchestrator(ctx, mae, true); err != nil {
				t.Fatal(err)
			}
			if nome != "sem filhas" {
				f := novaFilha(t, m, dir, mae)
				if err := m.End(ctx, f.ID); err != nil {
					t.Fatal(err)
				}
			}
			out, err := m.SetOrchestratorOpts(ctx, mae, api.OrchestratorRequest{Orchestrator: false})
			if err != nil || out.Orchestrator {
				t.Fatalf("err=%v orchestrator=%v: devia voltar a normal", err, out.Orchestrator)
			}
		})
	}
}
