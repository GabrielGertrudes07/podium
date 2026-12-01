package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 67f (fatia 2): o que já existia no terminal (mover 52, fork 41, Renovar, autoretomada 42, reinício 18, troca de modo)
// tem que continuar valendo com a sessão em chat: a sessão volta no MESMO modo, e as mensagens do Podium entram como
// mensagem do chat (não como tecla). O claude é o helper de chatrunner_test.go.

func chatSpecs(m *Manager) []Spec {
	l := m.opt.Launcher.(*chatLauncher)
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Spec(nil), l.specs...)
}

func chatMgrMover(t *testing.T, mut func(*Options)) (*Manager, string) {
	t.Helper()
	return newChatMgr(t, func(o *Options) {
		o.MoverEspera = 2 * time.Second
		o.MoverPoll = 10 * time.Millisecond
		if mut != nil {
			mut(o)
		}
	})
}

func chatHistoricoTem(t *testing.T, m *Manager, id string, f func(api.ChatEvent) bool) bool {
	t.Helper()
	h, err := m.ChatHistory(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range h {
		if f(e) {
			return true
		}
	}
	return false
}

func userDizContendo(sub string) func(api.ChatEvent) bool {
	return func(e api.ChatEvent) bool {
		if e.Kind != api.ChatMessage || e.Role != "user" {
			return false
		}
		for _, b := range e.Blocks {
			if strings.Contains(b.Text, sub) {
				return true
			}
		}
		return false
	}
}

// Mover (52) com a sessão em chat trabalhando: interrompe pelo protocolo (não por Esc), espera parar, encerra, retoma NO CHAT
// na conta nova e a mensagem de retomada entra como mensagem do chat.
func TestChatMoverTrabalhandoInterrompeEMoveMantendoOChat(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := chatMgrMover(t, nil)
	s, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "c1", Text: "lento"}); err != nil { // o helper fica no turno até interromper
		t.Fatal(err)
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt}) // o hook UserPromptSubmit
	if got := statusOf(m, s.ID); got != api.StatusAtiva {
		t.Fatalf("status = %q, quer ativa", got)
	}
	if _, err := m.Mover(ctx, s.ID, api.MoveRequest{Account: "secundaria", Interrupt: true}); err != nil {
		t.Fatal(err)
	}
	// o claude confirma a interrupção; o hook Stop é o que dá a parada por evento
	waitFor(t, "a interrupção chegar ao claude", func() bool {
		return chatHistoricoTem(t, m, s.ID, func(e api.ChatEvent) bool {
			return e.Kind == api.ChatTurnEnd && e.TurnEnd != nil && e.TurnEnd.Interrupted
		})
	})
	if got, _ := m.Get(ctx, s.ID); got.Account != "principal" || got.EndedAt != nil {
		t.Fatalf("nada muda antes de parar: conta %q encerrada %v", got.Account, got.EndedAt)
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop})

	got := esperaMover(t, m, s.ID)
	if got.Account != "secundaria" || got.EndedAt != nil || got.Mode != api.ModeChat {
		t.Fatalf("depois do mover: conta %q modo %q encerrada %v (quer secundaria, chat, viva)", got.Account, got.Mode, got.EndedAt)
	}
	sp := chatSpecs(m)
	if last := sp[len(sp)-1]; !last.Resume || last.Session.Account != "secundaria" || last.Session.Mode != api.ModeChat {
		t.Fatalf("a subida devia ser resume no chat, conta nova: %+v", last)
	}
	if _, err := m.chatOf(ctx, s.ID); err != nil {
		t.Fatalf("a sessão movida devia ter runner de chat vivo: %v", err)
	}
	back, _, sub, err := m.ChatSubscribe(ctx, s.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	esperaEvento(t, back, sub, userDizContendo("movida para a conta secundaria"))
}

// Mover sessão parada em chat: sem Esc e sem mensagem; sobe de novo no chat, na conta nova.
func TestChatMoverParadaRetomaNoChatSemMensagem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := chatMgrMover(t, nil)
	s, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Mover(ctx, s.ID, api.MoveRequest{Account: "secundaria"}); err != nil {
		t.Fatal(err)
	}
	got := esperaMover(t, m, s.ID)
	if got.Account != "secundaria" || got.Mode != api.ModeChat || got.EndedAt != nil {
		t.Fatalf("depois do mover: %+v", got)
	}
	if _, err := m.chatOf(ctx, s.ID); err != nil {
		t.Fatalf("sem runner de chat: %v", err)
	}
	if chatHistoricoTem(t, m, s.ID, userDizContendo("movida")) {
		t.Error("sessão parada não recebe mensagem de retomada")
	}
}

// Fork (41): o fork de uma conversa do chat nasce em chat; o de uma sessão em terminal segue em terminal.
func TestChatForkContinuaNoModoDaOrigem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tem := map[string]bool{}
	m, dir := newChatMgr(t, comTranscript(t.TempDir(), tem))
	chat, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	r := req(dir)
	r.Mode = api.ModeTerminal
	term, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	tem[chat.ID], tem[term.ID] = true, true

	fc, err := m.Fork(ctx, chat.ID, api.ForkRequest{})
	if err != nil || fc.Mode != api.ModeChat {
		t.Fatalf("fork do chat = %+v, %v (quer mode chat)", fc, err)
	}
	if sp := chatSpecs(m); sp[len(sp)-1].Session.ID != fc.ID || sp[len(sp)-1].ForkFrom == "" {
		t.Fatalf("o fork devia pedir ForkFrom: %+v", sp[len(sp)-1])
	}
	if _, err := m.chatOf(ctx, fc.ID); err != nil {
		t.Fatalf("o fork devia ter runner de chat: %v", err)
	}
	ft, err := m.Fork(ctx, term.ID, api.ForkRequest{})
	if err != nil || ft.Mode != api.ModeTerminal {
		t.Fatalf("fork do terminal = %+v, %v (quer mode terminal)", ft, err)
	}
}

// Renovar: a sessão nova fica no modo da antiga e o resumo entra como a 1ª mensagem do chat.
func TestChatRenovarContinuaNoChatERecebeOResumoComoMensagem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, nil)
	velha, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	nova, existed, err := m.Renew(ctx, velha.ID, api.RenewRequest{Summary: "Objetivo: continuar o plano."}, "k-67f", "h")
	if err != nil || existed {
		t.Fatalf("Renew = %+v %v %v", nova, existed, err)
	}
	if nova.Mode != api.ModeChat {
		t.Fatalf("renovada em %q, quer chat", nova.Mode)
	}
	back, _, sub, err := m.ChatSubscribe(ctx, nova.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	esperaEvento(t, back, sub, userDizContendo("Objetivo: continuar o plano."))
}

// Troca de modo ida e volta: chat → terminal → chat, sempre com --resume (a conversa é a mesma) e o runner certo em cada lado.
func TestChatTrocaDeModoIdaEVolta(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tem := map[string]bool{}
	m, dir := newChatMgr(t, comTranscript(t.TempDir(), tem))
	s, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	tem[s.ID] = true // o claude já gravou a conversa

	out, err := m.SetMode(ctx, s.ID, api.ModeTerminal)
	if err != nil || out.Mode != api.ModeTerminal || out.EndedAt != nil {
		t.Fatalf("chat → terminal: %+v %v", out, err)
	}
	if _, err := m.chatOf(ctx, s.ID); err == nil {
		t.Error("em terminal não pode haver runner de chat")
	}
	if p, err := m.Attach(ctx, s.ID); err != nil || p == nil {
		t.Fatalf("em terminal a aba Terminal precisa do PTY: %v", err)
	}
	if sp := chatSpecs(m); !sp[len(sp)-1].Resume || sp[len(sp)-1].Session.Mode != api.ModeTerminal {
		t.Fatalf("a ida devia ser resume em terminal: %+v", sp[len(sp)-1])
	}

	out, err = m.SetMode(ctx, s.ID, api.ModeChat)
	if err != nil || out.Mode != api.ModeChat || out.EndedAt != nil {
		t.Fatalf("terminal → chat: %+v %v", out, err)
	}
	if _, err := m.chatOf(ctx, s.ID); err != nil {
		t.Fatalf("na volta devia haver runner de chat: %v", err)
	}
	if sp := chatSpecs(m); !sp[len(sp)-1].Resume || sp[len(sp)-1].Session.Mode != api.ModeChat {
		t.Fatalf("a volta devia ser resume em chat: %+v", sp[len(sp)-1])
	}
	// e o chat voltou a responder
	back, _, sub, err := m.ChatSubscribe(ctx, s.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if _, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "c-volta", Text: "oi"}); err != nil {
		t.Fatal(err)
	}
	esperaEvento(t, back, sub, func(e api.ChatEvent) bool { return e.Kind == api.ChatMessage && e.Role == "assistant" })
}

// Autoretomada (42): o "continue" depois de erro de API entra como mensagem do chat, uma só, com o limite de sempre.
func TestChatAutoretomadaMandaOContinuePeloChat(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, func(o *Options) {
		o.RecuoRetomada = []time.Duration{recuoTeste, recuoTeste, recuoTeste}
		o.PendingAfter = time.Minute
	})
	s, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	falhaDeAPI(m, s.ID, "server_error", "")
	waitFor(t, "o continue no chat", func() bool {
		return chatHistoricoTem(t, m, s.ID, userDizContendo(mensagemContinuar))
	})
	time.Sleep(4 * recuoTeste)
	n := 0
	h, _ := m.ChatHistory(ctx, s.ID)
	for _, e := range h {
		if userDizContendo(mensagemContinuar)(e) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("mensagens de continue = %d, quer 1", n)
	}
}

// Reinício do daemon (18): a sessão em chat que estava no meio de um turno volta em chat, com --resume, e a mensagem de
// retomada entra como mensagem do chat; a sessão em terminal ao lado continua em terminal.
func TestChatReinicioDoDaemonVoltaEmChatComMensagemDeRetomada(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, nil)
	c, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	r := req(dir)
	r.Mode = api.ModeTerminal
	term, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, c.ID, status.Event{Kind: status.UserPrompt}) // estava no meio de um turno
	m.Shutdown()

	st := m.st
	m2 := New(st, Options{Launcher: &chatLauncher{}, ChatEnabled: true, ChatAsker: newFakeAsker(), PendingAfter: time.Minute,
		EnterDelay: 10 * time.Millisecond, StopGrace: time.Second})
	t.Cleanup(m2.Shutdown)
	n, errs := m2.RestoreOnStart(ctx)
	if n != 2 || len(errs) != 0 {
		t.Fatalf("restaurou %d, erros %v", n, errs)
	}
	for _, sp := range chatSpecs(m2) {
		if !sp.Resume {
			t.Errorf("a volta devia ser resume: %+v", sp)
		}
		if sp.Session.ID == c.ID && sp.Session.Mode != api.ModeChat {
			t.Errorf("a sessão do chat voltou em %q", sp.Session.Mode)
		}
		if sp.Session.ID == term.ID && sp.Session.Mode != api.ModeTerminal {
			t.Errorf("a sessão do terminal voltou em %q", sp.Session.Mode)
		}
	}
	if _, err := m2.chatOf(ctx, c.ID); err != nil {
		t.Fatalf("a sessão do chat devia ter runner de chat: %v", err)
	}
	if _, err := m2.chatOf(ctx, term.ID); err == nil {
		t.Error("a sessão do terminal não pode ter runner de chat")
	}
	back, _, sub, err := m2.ChatSubscribe(ctx, c.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	esperaEvento(t, back, sub, userDizContendo(MensagemRetomada))
}

// Plano 72: a conversa do funcionário nasce bifurcando o transcript do `claude -p` (ForkArquivo → Spec.ForkFrom), sem ser retomada.
func TestChatComForkArquivoPedeForkFromNaCriacao(t *testing.T) {
	ctx := context.Background()
	m, dir := newChatMgr(t, comTranscript(t.TempDir(), map[string]bool{}))
	r := chatReq(dir)
	r.ForkArquivo = "/tmp/transcript-do-claude-p.jsonl"
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var achou bool
	for _, sp := range chatSpecs(m) {
		if sp.Session.ID == s.ID {
			achou = true
			if sp.ForkFrom != r.ForkArquivo || sp.Resume {
				t.Fatalf("spec = ForkFrom %q Resume %v, quer ForkFrom %q sem resume", sp.ForkFrom, sp.Resume, r.ForkArquivo)
			}
		}
	}
	if !achou {
		t.Fatal("a sessão não foi lançada")
	}
	// sessão sem ForkArquivo nunca recebe ForkFrom
	o, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, sp := range chatSpecs(m) {
		if sp.Session.ID == o.ID && sp.ForkFrom != "" {
			t.Fatalf("sessão comum recebeu ForkFrom %q", sp.ForkFrom)
		}
	}
}
