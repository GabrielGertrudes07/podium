package session

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Integração do Manager com o ChatRunner (plano 67a). O claude é o helper de chatrunner_test.go.

type chatLauncher struct {
	mu    sync.Mutex
	specs []Spec
}

func (l *chatLauncher) Command(s Spec) (Command, error) {
	l.mu.Lock()
	l.specs = append(l.specs, s)
	l.mu.Unlock()
	return Command{Path: os.Args[0], Args: []string{"-test.run=TestHelperChatProcess"}, Dir: s.Session.Folder,
		Env: []string{"CHAT_HELPER=1", "CHAT_DIR=" + s.Session.Folder}}, nil
}

func newChatMgr(t *testing.T, mut func(*Options)) (*Manager, string) {
	t.Helper()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) {
		o.Launcher = &chatLauncher{}
		o.ChatEnabled = true
		o.ChatAsker = newFakeAsker()
		if mut != nil {
			mut(o)
		}
	})
	return m, dir
}

func chatReq(dir string) api.CreateSessionRequest {
	r := req(dir)
	r.Mode = api.ModeChat
	return r
}

func esperaEvento(t *testing.T, back []api.ChatEvent, sub *ChatSub, f func(api.ChatEvent) bool) api.ChatEvent {
	t.Helper()
	for _, e := range back {
		if f(e) {
			return e
		}
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case e, ok := <-sub.C:
			if !ok {
				t.Fatal("canal do chat fechou")
			}
			if f(e) {
				return e
			}
		case <-deadline:
			t.Fatal("tempo esgotado esperando evento do chat")
		}
	}
}

func TestChatDesligadoRecusaCriarComErroClaro(t *testing.T) {
	t.Parallel()
	m, _, _, dir := newMgr(t, "cat", nil)
	_, _, err := m.Create(context.Background(), chatReq(dir), "", "")
	var cu *ChatUnsupportedError
	if !errors.As(err, &cu) {
		t.Fatalf("quer ChatUnsupportedError, veio %v", err)
	}
}

func TestChatVersaoSemCapabilityRecusaSubirComErroClaro(t *testing.T) {
	t.Parallel()
	m, dir := newChatMgr(t, func(o *Options) {
		o.ChatCheck = func(string) error { return &ChatUnsupportedError{"claude 2.0.0 é velho demais"} }
	})
	_, _, err := m.Create(context.Background(), chatReq(dir), "", "")
	var cu *ChatUnsupportedError
	if !errors.As(err, &cu) || !strings.Contains(cu.Error(), "velho demais") {
		t.Fatalf("quer chat_unsupported com a causa, veio %v", err)
	}
}

func TestChatMensagemPeloManagerChegaAoAgenteERepetidaNaoDuplica(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, nil)
	s, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if s.Mode != api.ModeChat {
		t.Fatalf("mode = %q", s.Mode)
	}
	back, _, sub, err := m.ChatSubscribe(ctx, s.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	r1, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "c1", Text: "oi"})
	if err != nil || r1.Duplicate {
		t.Fatalf("1º envio: %+v %v", r1, err)
	}
	esperaEvento(t, back, sub, func(e api.ChatEvent) bool { return e.Kind == api.ChatMessage && e.Role == "assistant" })
	r2, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "c1", Text: "oi"})
	if err != nil || !r2.Duplicate {
		t.Fatalf("repetido deveria ser duplicate: %+v %v", r2, err)
	}
	if h, err := m.ChatHistory(ctx, s.ID); err != nil || len(h) == 0 {
		t.Fatalf("histórico vazio: %v %v", h, err)
	}
}

func TestChatPromptInicialEntraComoMensagem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, nil)
	r := chatReq(dir)
	r.Prompt = "faça X"
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	back, _, sub, err := m.ChatSubscribe(ctx, s.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	e := esperaEvento(t, back, sub, func(e api.ChatEvent) bool { return e.Kind == api.ChatMessage && e.Role == "user" })
	if len(e.Blocks) == 0 || e.Blocks[0].Text != "faça X" {
		t.Fatalf("prompt inicial = %+v", e.Blocks)
	}
}

func TestChatSessaoTerminalNaoAceitaOperacoesDeChat(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { o.ChatEnabled = true })
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "c", Text: "x"}); !errors.Is(err, ErrNotChat) {
		t.Fatalf("quer ErrNotChat, veio %v", err)
	}
	if _, _, _, err := m.ChatSubscribe(ctx, s.ID, 0); !errors.Is(err, ErrNotChat) {
		t.Fatalf("quer ErrNotChat, veio %v", err)
	}
}

func TestChatAttachEmChatDevolveSemTerminal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, nil)
	s, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Attach(ctx, s.ID); !errors.Is(err, ErrNoTerminal) {
		t.Fatalf("quer ErrNoTerminal, veio %v", err)
	}
}

func TestSetModeSessaoViva(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, nil)
	s, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetMode(ctx, s.ID, "inválido"); err == nil {
		t.Error("modo inválido deveria falhar")
	}
	if out, err := m.SetMode(ctx, s.ID, api.ModeChat); err != nil || out.Mode != api.ModeChat { // repetir é idempotente
		t.Fatalf("idempotente: %+v %v", out, err)
	}
	// sem conversa ainda (Transcript configurado e vazio): trocar de modo exigiria --resume que não existe
	m2, dir2 := newChatMgr(t, func(o *Options) { o.Transcript = func(store.Session) string { return "" } })
	s2, _, err := m2.Create(ctx, chatReq(dir2), "", "")
	if err != nil {
		t.Fatal(err)
	}
	var cf *ConflictError
	if _, err := m2.SetMode(ctx, s2.ID, api.ModeTerminal); !errors.As(err, &cf) {
		t.Fatalf("sem conversa quer ConflictError, veio %v", err)
	}
}

// ---- plano 67c (Q5): o chat é o padrão das sessões novas de Claude ----

func TestModoPadraoDeSessaoNovaEChat(t *testing.T) {
	t.Parallel()
	casos := []struct {
		nome string
		mut  func(*Options)
		mut2 func(*api.CreateSessionRequest)
		quer string
	}{
		{"claude sem mode, chat padrão", func(o *Options) { o.ChatPadrao = func() error { return nil } }, nil, api.ModeChat},
		{"claude pede terminal de propósito", func(o *Options) { o.ChatPadrao = func() error { return nil } }, func(r *api.CreateSessionRequest) { r.Mode = api.ModeTerminal }, api.ModeTerminal},
		{"codex nunca vai a chat", func(o *Options) { o.ChatPadrao = func() error { return nil } }, func(r *api.CreateSessionRequest) { r.Agent = api.AgentCodex }, api.ModeTerminal},
		{"sem ChatPadrao fica no terminal", nil, nil, api.ModeTerminal},
		{"claude velho demais: terminal, não erro", func(o *Options) { o.ChatPadrao = func() error { return errors.New("claude 2.0") } }, nil, api.ModeTerminal},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			m, dir := newChatMgr(t, c.mut)
			r := req(dir)
			if c.mut2 != nil {
				c.mut2(&r)
			}
			s, _, err := m.Create(context.Background(), r, "", "")
			if err != nil {
				t.Fatal(err)
			}
			if s.Mode != c.quer {
				t.Errorf("mode = %q, quer %q", s.Mode, c.quer)
			}
		})
	}
}

// Pedir chat de propósito num claude sem o protocolo continua sendo erro (só o PADRÃO cai para o terminal).
func TestChatPedidoDePropositoSemProtocoloContinuaErro(t *testing.T) {
	t.Parallel()
	m, dir := newChatMgr(t, func(o *Options) {
		o.ChatPadrao = func() error { return errors.New("claude 2.0") }
		o.ChatCheck = func(string) error { return &ChatUnsupportedError{Msg: "claude velho"} }
	})
	if _, _, err := m.Create(context.Background(), chatReq(dir), "", ""); err == nil {
		t.Fatal("criar mode=chat com claude velho devia falhar")
	}
}

func TestChatTrocarModoDePermissaoValidaValorEExpoeNaSessao(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, nil)
	s, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	var inv *InvalidError
	for _, ruim := range []string{"", "bypass", "dontAsk", "manual", "PLAN"} {
		if _, err := m.ChatSetPermissionMode(ctx, s.ID, ruim); !errors.As(err, &inv) {
			t.Fatalf("modo %q devia dar InvalidError, veio %v", ruim, err)
		}
	}
	back, _, sub, err := m.ChatSubscribe(ctx, s.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if _, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "c1", Text: "oi"}); err != nil {
		t.Fatal(err)
	}
	esperaEvento(t, back, sub, func(e api.ChatEvent) bool { return e.Kind == api.ChatTurnEnd })
	out, err := m.ChatSetPermissionMode(ctx, s.ID, "acceptEdits")
	if err != nil || out.PermissionMode != "acceptEdits" {
		t.Fatalf("troca: %+v %v", out, err)
	}
	if g, _ := m.Get(ctx, s.ID); g.PermissionMode != "acceptEdits" {
		t.Fatalf("GET devia refletir o modo: %+v", g)
	}
}

func TestChatTrocarModoDePermissaoEmSessaoTerminalDaNotChat(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { o.ChatEnabled = true })
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ChatSetPermissionMode(ctx, s.ID, "plan"); !errors.Is(err, ErrNotChat) {
		t.Fatalf("quer ErrNotChat, veio %v", err)
	}
}
