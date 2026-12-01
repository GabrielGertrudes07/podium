package session

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 10 (104): a orquestradora trocou de conta e as executoras ficaram na conta antiga, paradas por limite_conta, e o app
// as mostrou como "órfãs". O mover leva as executoras paradas junto, deixa as que trabalham em paz (avisando a mãe) e
// nunca marca executora como órfã enquanto a mãe só está sendo trocada de conta.

// paraPorLimite deixa a executora parada com stopped_reason=limite_conta (o que o daemon grava no 429 da conta).
func paraPorLimite(t *testing.T, m *Manager, st *store.Store, id string) {
	t.Helper()
	if err := st.SetStatus(context.Background(), id, api.StatusParada, StopLimiteConta, store.Now()); err != nil {
		t.Fatal(err)
	}
	if s, _ := m.Get(context.Background(), id); s.StoppedReason != StopLimiteConta {
		t.Fatalf("stopped_reason = %q, quer limite_conta", s.StoppedReason)
	}
}

// esperaNaConta espera a sessão chegar na conta e o "movendo" sumir (as executoras só começam a se mover depois da mãe: olhar só o
// moving_to vazio passaria antes de a troca começar).
func esperaNaConta(t *testing.T, m *Manager, conta string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		id := id
		waitFor(t, "a sessão chegar na conta "+conta, func() bool {
			s, err := m.Get(context.Background(), id)
			return err == nil && s.Account == conta && s.MovingTo == "" && s.EndedAt == nil
		})
	}
}

// Reprodução do relato: a janela do mover (mãe encerrada por instantes) marcava as executoras como órfãs, na lista, no Get e na árvore.
func TestExecutoraNaoViraOrfaEnquantoAMaeEstaSendoMovida(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir, _ := mgrMover(t, nil)
	mae := parada(t, m, dir)
	if _, err := m.SetOrchestrator(ctx, mae, true); err != nil {
		t.Fatal(err)
	}
	filha := novaFilha(t, m, dir, mae)

	// a janela exata do rodarMover: a mãe já foi encerrada e o "movendo" ainda está de pé
	if err := m.endAsSemGuarda(ctx, mae, endReasonDono, ""); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.moving = map[string]string{mae: "secundaria"}
	m.mu.Unlock()

	if f, _ := m.Get(ctx, filha.ID); f.Orphan {
		t.Error("Get: a executora apareceu como órfã com a mãe em troca de conta")
	}
	lista, err := m.List(ctx, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range lista {
		if s.ID == filha.ID && s.Orphan {
			t.Error("List: a executora apareceu como órfã com a mãe em troca de conta")
		}
	}
	arv, err := m.Tree(ctx, mae)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range arv.Children {
		if c.Session.Orphan {
			t.Error("Tree: a executora apareceu como órfã com a mãe em troca de conta")
		}
	}

	// sem o "movendo", a mãe de fato encerrada continua deixando órfã (o selo não some do caso real)
	m.mu.Lock()
	m.moving = nil
	m.mu.Unlock()
	if f, _ := m.Get(ctx, filha.ID); !f.Orphan {
		t.Error("mãe encerrada de verdade: a executora viva devia ser órfã")
	}
}

// Mesma coisa pelo caminho real, olhando de fora durante todo o mover.
func TestMoverMaeNuncaExpoeExecutoraComoOrfa(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir, _ := mgrMover(t, nil)
	mae := parada(t, m, dir)
	if _, err := m.SetOrchestrator(ctx, mae, true); err != nil {
		t.Fatal(err)
	}
	filha := novaFilha(t, m, dir, mae)

	var wg sync.WaitGroup
	parar := make(chan struct{})
	vistas := make(chan string, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-parar:
				return
			default:
			}
			time.Sleep(time.Millisecond)
			if f, err := m.Get(ctx, filha.ID); err == nil && f.Orphan {
				select {
				case vistas <- "Get":
				default:
				}
				return
			}
			if l, err := m.List(ctx, Filter{}); err == nil {
				for _, s := range l {
					if s.ID == filha.ID && s.Orphan {
						select {
						case vistas <- "List":
						default:
						}
						return
					}
				}
			}
		}
	}()
	if _, err := m.Mover(ctx, mae, api.MoveRequest{Account: "secundaria"}); err != nil {
		t.Fatal(err)
	}
	esperaMover(t, m, mae)
	close(parar)
	wg.Wait()
	select {
	case onde := <-vistas:
		t.Fatalf("%s mostrou a executora como órfã durante o mover da mãe", onde)
	default:
	}
}

// Mover a mãe leva as executoras paradas (sobretudo as paradas por limite) para a conta nova e as retoma; a que trabalha
// fica onde está, sem Esc, e a mãe recebe o aviso.
func TestMoverMaeLevaExecutorasParadasEPoupaAQueTrabalha(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, st, dir, recebido := mgrMover(t, nil)
	mae := parada(t, m, dir)
	if _, err := m.SetOrchestrator(ctx, mae, true); err != nil {
		t.Fatal(err)
	}
	limite := novaFilha(t, m, dir, mae)
	ociosa := novaFilha(t, m, dir, mae)
	ativa := novaFilha(t, m, dir, mae)
	concluida := novaFilha(t, m, dir, mae)
	outraConta := novaFilha(t, m, dir, mae)
	encerrada := novaFilha(t, m, dir, mae)
	for _, id := range []string{limite.ID, ociosa.ID, ativa.ID, concluida.ID, outraConta.ID, encerrada.ID} {
		id := id
		waitFor(t, "executora parada", func() bool { x, _ := m.Get(ctx, id); return x.Status == api.StatusParada })
	}
	paraPorLimite(t, m, st, limite.ID)
	m.Apply(ctx, ativa.ID, status.Event{Kind: status.UserPrompt})
	if err := st.SetConcluded(ctx, concluida.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccount(ctx, outraConta.ID, "terceira", store.Now()); err != nil {
		t.Fatal(err)
	}
	if err := m.End(ctx, encerrada.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := m.Mover(ctx, mae, api.MoveRequest{Account: "secundaria"}); err != nil {
		t.Fatal(err)
	}
	esperaNaConta(t, m, "secundaria", mae, limite.ID, ociosa.ID)

	for nome, c := range map[string]struct{ id, conta string }{
		"mãe":               {mae, "secundaria"},
		"parada por limite": {limite.ID, "secundaria"},
		"parada comum":      {ociosa.ID, "secundaria"},
		"trabalhando":       {ativa.ID, "principal"},
		"concluída":         {concluida.ID, "principal"},
		"de outra conta":    {outraConta.ID, "terceira"},
		"já encerrada":      {encerrada.ID, "principal"},
	} {
		if got := contaDe(m, c.id); got != c.conta {
			t.Errorf("%s: conta = %q, quer %q", nome, got, c.conta)
		}
	}
	if s, _ := m.Get(ctx, ativa.ID); s.EndedAt != nil || s.Status != api.StatusAtiva {
		t.Errorf("a executora que trabalha foi mexida: status %q encerrada %v", s.Status, s.EndedAt)
	}
	if strings.Contains(recebeu(recebido), "\x1b") {
		t.Error("mandou Esc: executora que trabalha nunca é interrompida pelo mover da mãe")
	}
	// só a parada por limite é retomada com a mensagem de continuar; a mãe e a parada comum voltam em silêncio
	msg := MensagemMovida("secundaria")
	fl.mu.Lock()
	var comMsg []string
	for _, sp := range fl.specs {
		if strings.Contains(sp.Prompt, msg) {
			comMsg = append(comMsg, sp.Session.ID)
		}
	}
	fl.mu.Unlock()
	if len(comMsg) != 1 || comMsg[0] != limite.ID {
		t.Errorf("mensagem de continuar enviada a %v, quer só a executora parada por limite %s", comMsg, limite.ID)
	}
	// a mãe é avisada de quem ficou para trás
	evs, _, err := m.ChildEvents(ctx, mae, ChildEventsOpts{Peek: true})
	if err != nil {
		t.Fatal(err)
	}
	var aviso *api.ChildEvent
	for i, e := range evs {
		if e.Kind == store.ChildState && e.StoppedReason == AvisoContaAntiga && e.ChildID == ativa.ID {
			aviso = &evs[i]
		}
		if e.Kind == store.ChildState && e.StoppedReason == AvisoContaAntiga && e.ChildID != ativa.ID {
			t.Errorf("aviso de conta indevido para %s", e.ChildID)
		}
	}
	if aviso == nil || aviso.Account != "principal" || aviso.ParentAccount != "secundaria" {
		t.Fatalf("faltou o aviso conta_antiga da executora que ficou na conta antiga: %+v", evs)
	}
	if e := eventosDoTipo(t, st, limite.ID, "move"); len(e) != 1 {
		t.Errorf("a executora movida devia ter o evento move na linha do tempo: %v", e)
	}
}

// Executora cai no limite da conta e a mãe está noutra conta (com cota): a mãe é avisada com o motivo e as duas contas,
// para poder mover.
func TestExecutoraParadaPorLimiteAvisaAMaeComAsContas(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir, _ := mgrMover(t, nil)
	mae := parada(t, m, dir)
	if _, err := m.SetOrchestrator(ctx, mae, true); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Mover(ctx, mae, api.MoveRequest{Account: "secundaria"}); err != nil {
		t.Fatal(err)
	}
	esperaMover(t, m, mae)
	filha := novaFilha(t, m, dir, mae) // nasce com a conta de criação (principal); a mãe já está em secundaria
	m.Apply(ctx, filha.ID, status.Event{Kind: status.UserPrompt})
	m.avisarMae(ctx, filha.ID, "limite", api.StatusAtiva, api.StatusParada, StopLimiteConta)
	evs, _, err := m.ChildEvents(ctx, mae, ChildEventsOpts{Peek: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		if e.Kind == store.ChildState && e.StoppedReason == StopLimiteConta {
			if e.Account != "principal" || e.ParentAccount != "secundaria" {
				t.Fatalf("aviso sem as contas: %+v", e)
			}
			return
		}
	}
	t.Fatalf("faltou o aviso de parada por limite: %+v", evs)
}

// A mãe move a executora dela (parada) para outra conta; a que trabalha é recusada (sem Esc) e a de outra mãe não é dela.
func TestMoverContaDaExecutoraParadaPorLimiteRetomaComMensagem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, st, dir, _ := mgrMover(t, nil)
	mae := parada(t, m, dir)
	if _, err := m.SetOrchestrator(ctx, mae, true); err != nil {
		t.Fatal(err)
	}
	filha := novaFilha(t, m, dir, mae)
	waitFor(t, "executora parada", func() bool { x, _ := m.Get(ctx, filha.ID); return x.Status == api.StatusParada })
	paraPorLimite(t, m, st, filha.ID)
	if _, err := m.Mover(ctx, filha.ID, api.MoveRequest{Account: "secundaria"}); err != nil {
		t.Fatal(err)
	}
	esperaMover(t, m, filha.ID)
	if sp := fl.last(); sp.Session.ID != filha.ID || !strings.Contains(sp.Prompt, MensagemMovida("secundaria")) {
		t.Fatalf("a parada por limite devia voltar com a mensagem de continuar: %+v", sp)
	}
}
