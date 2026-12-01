package session

import (
	"context"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 19 (ampliação): o fim de turno do chat também vem do `result` do stream-json, não só do hook Stop. Com o socket de hooks
// morto (outro podiumd o recriou e saiu), nenhum Stop chega e a sessão ficava "ativa" para sempre.
func TestChatFimDeTurnoSemHookVaiParaParada(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, func(o *Options) { o.ChatFimGrace = 150 * time.Millisecond })
	s, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	back, _, sub, err := m.ChatSubscribe(ctx, s.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	for turno := 1; turno <= 2; turno++ { // o segundo turno prova que a volta a "ativa" e o novo fim também funcionam
		if _, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "c" + string(rune('0'+turno)), Text: "oi"}); err != nil {
			t.Fatal(err)
		}
		if got := statusOf(m, s.ID); got != api.StatusAtiva {
			t.Fatalf("turno %d: logo após enviar: %q", turno, got)
		}
		esperaEvento(t, back, sub, func(e api.ChatEvent) bool { return e.Kind == api.ChatTurnEnd })
		back = nil
		waitFor(t, "parada depois do result, sem nenhum hook", func() bool { return statusOf(m, s.ID) == api.StatusParada })
	}
}

// Orquestradora em chat: o fim de turno grava "parada" nos dois casos; com filha viva o app mostra "acompanhando" (alive_children > 0),
// sem filha viva (e sem hook) ela precisa mesmo aparecer parada. Sessão comum: parada ao fim do turno.
func TestChatFimDeTurnoSemHookOrquestradoraComESemFilhaViva(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		nome          string
		orq, comFilha bool
		vivas         int
	}{
		{"sessão comum", false, false, 0},
		{"orquestradora sem filha viva", true, false, 0},
		{"orquestradora com filha viva", true, true, 1},
	} {
		t.Run(c.nome, func(t *testing.T) {
			ctx := context.Background()
			m, dir := newChatMgr(t, func(o *Options) { o.ChatFimGrace = 150 * time.Millisecond })
			r := chatReq(dir)
			r.Orchestrator = c.orq
			s, _, err := m.Create(ctx, r, "", "")
			if err != nil {
				t.Fatal(err)
			}
			if c.comFilha {
				novaFilha(t, m, dir, s.ID)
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
			waitFor(t, "parada", func() bool { return statusOf(m, s.ID) == api.StatusParada })
			got, _ := m.Get(ctx, s.ID)
			if got.AliveChildren != c.vivas {
				t.Fatalf("alive_children = %d, quer %d", got.AliveChildren, c.vivas)
			}
		})
	}
}

// O hook Stop continua sendo a fonte principal: se chegar dentro da graça, ele decide (inclusive o erro de API) e o fallback não age.
func TestChatFimDeTurnoComHookNaGracaNaoDuplicaParada(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, func(o *Options) { o.ChatFimGrace = 400 * time.Millisecond })
	evs, cancel := m.Events()
	defer cancel()
	s, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	back, _, sub, err := m.ChatSubscribe(ctx, s.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if _, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "c1", Text: "oi"}); err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt}) // o hook chegou: o turno é "confirmado"
	esperaEvento(t, back, sub, func(e api.ChatEvent) bool { return e.Kind == api.ChatTurnEnd })
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop}) // hook Stop dentro da graça
	time.Sleep(700 * time.Millisecond)
	n := 0
	for len(evs) > 0 {
		if e := <-evs; e.Type == api.EventSessionStatus && e.Data.(api.SessionStatusData).Status == api.StatusParada {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("transições para parada = %d, quer 1", n)
	}
	if got := statusOf(m, s.ID); got != api.StatusParada {
		t.Fatalf("status = %q", got)
	}
}
