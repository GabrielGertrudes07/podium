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

// K: GET /output em sessão de chat devolvia vazio (não há tela); agora vem a conversa do anel.
func TestPlano07OutputEmChatNaoVemVazio(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, nil)
	r := chatReq(dir)
	r.Prompt = "Objetivo: conferir o plano sete."
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	back, _, sub, err := m.ChatSubscribe(ctx, s.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	esperaEvento(t, back, sub, userDizContendo("conferir o plano sete"))
	out, err := m.Output(ctx, s.ID, 4096, false)
	if err != nil || !strings.Contains(out.Text, "conferir o plano sete") || out.Source != "transcript" {
		t.Fatalf("Output em chat = %+v, %v (quer o texto da conversa)", out, err)
	}
}

// M: Renovar sem mode mantém o modo; com mode=terminal abre em terminal; inválido = erro de validação.
func TestPlano07RenovarComMode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, nil)
	velha, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	mesmo, _, err := m.Renew(ctx, velha.ID, api.RenewRequest{Summary: "resumo um"}, "k-a", "h")
	if err != nil || mesmo.Mode != api.ModeChat {
		t.Fatalf("sem mode: %+v %v (quer chat, o da anterior)", mesmo, err)
	}
	velha2, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	term, _, err := m.Renew(ctx, velha2.ID, api.RenewRequest{Summary: "resumo dois", Mode: api.ModeTerminal}, "k-b", "h")
	if err != nil || term.Mode != api.ModeTerminal {
		t.Fatalf("mode=terminal: %+v %v", term, err)
	}
	var inv *InvalidError
	if _, _, err := m.Renew(ctx, velha.ID, api.RenewRequest{Summary: "resumo três", Mode: "tela"}, "k-c", "h"); !errorsAs(err, &inv) {
		t.Fatalf("mode inválido = %v, quer InvalidError", err)
	}
}

func errorsAs(err error, t **InvalidError) bool {
	e, ok := err.(*InvalidError)
	if ok {
		*t = e
	}
	return ok
}

// N: orquestradora parada com filha viva não gera child_stalled e informa alive_children; sem filha viva, gera.
func TestPlano07ParadaComFilhaVivaNaoAlarma(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { o.StallAfter = 10 * time.Minute })
	avo := novaOrq(t, m, dir)
	orq := novaFilha(t, m, dir, avo.ID) // orquestradora que é filha da avó
	if err := m.st.SetOrchestrator(ctx, orq.ID, true, store.Now()); err != nil {
		t.Fatal(err)
	}
	neta := novaFilha(t, m, dir, orq.ID)
	m.Apply(ctx, neta.ID, status.Event{Kind: status.UserPrompt}) // a neta trabalha: só a orquestradora está parada
	m.Apply(ctx, orq.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, orq.ID, status.Event{Kind: status.Stop})
	agora := time.Now()
	if n, _ := m.ScanStalled(ctx, agora.Add(11*time.Minute)); n != 0 {
		t.Fatalf("parada com filha viva gerou %d alarme(s)", n)
	}
	got, err := m.Get(ctx, orq.ID)
	if err != nil || got.AliveChildren != 1 || got.Status != api.StatusParada {
		t.Fatalf("sessão = status %s alive_children %d (%v), quer parada e 1", got.Status, got.AliveChildren, err)
	}
	if err := m.End(ctx, neta.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := m.ScanStalled(ctx, agora.Add(12*time.Minute)); n != 1 {
		t.Fatalf("sem filha viva: n=%d, quer 1 alarme", n)
	}
}
