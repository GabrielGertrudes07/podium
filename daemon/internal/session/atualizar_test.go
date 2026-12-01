package session

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

func ptr(s string) *string { return &s }

func catalogoDeTeste(model, agent string) bool {
	return agent == api.AgentClaude && (model == "claude-opus-5-5" || model == "claude-sonnet-5-5")
}

// Plano 88 (F): a troca vale na PRÓXIMA subida: o novo modelo e o esforço entram no Spec do --resume, a conversa é a mesma e o chat
// volta a responder. Expectativa escrita à mão: 1 lançamento inicial + 1 resume com sonnet/low.
func TestUpdateTrocaModeloEEsforcoValeNoTurnoSeguinte(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tem := map[string]bool{}
	m, dir := newChatMgr(t, func(o *Options) { comTranscript(t.TempDir(), tem)(o); o.ModeloValido = catalogoDeTeste })
	r := chatReq(dir)
	r.Model, r.Effort = "claude-opus-5-5", api.EffortMedium
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	tem[s.ID] = true

	out, err := m.Update(ctx, s.ID, api.UpdateSessionRequest{Model: ptr("claude-sonnet-5-5"), Effort: ptr(api.EffortLow)})
	if err != nil {
		t.Fatal(err)
	}
	if out.Model != "claude-sonnet-5-5" || out.Effort != api.EffortLow || out.EndedAt != nil || out.Mode != api.ModeChat {
		t.Fatalf("sessão depois da troca: %+v", out)
	}
	sp := chatSpecs(m)
	if len(sp) != 2 {
		t.Fatalf("lançamentos = %d, quer 2 (inicial + resume)", len(sp))
	}
	if sp[0].Session.Model != "claude-opus-5-5" || sp[0].Session.Effort != api.EffortMedium {
		t.Errorf("o 1º lançamento mudou: %+v", sp[0].Session)
	}
	if !sp[1].Resume || sp[1].Session.Model != "claude-sonnet-5-5" || sp[1].Session.Effort != api.EffortLow {
		t.Errorf("o resume devia levar sonnet/low: %+v resume=%v", sp[1].Session, sp[1].Resume)
	}
	back, _, sub, err := m.ChatSubscribe(ctx, s.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if _, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "c-troca", Text: "oi"}); err != nil {
		t.Fatal(err)
	}
	esperaEvento(t, back, sub, func(e api.ChatEvent) bool { return e.Kind == api.ChatMessage && e.Role == "assistant" })

	// repetir o valor atual não reinicia nada
	if _, err := m.Update(ctx, s.ID, api.UpdateSessionRequest{Model: ptr("claude-sonnet-5-5")}); err != nil {
		t.Fatal(err)
	}
	if n := len(chatSpecs(m)); n != 2 {
		t.Errorf("repetir o modelo reiniciou o agente (%d lançamentos)", n)
	}
}

// Sessão sem conversa no disco (nada enviado ainda): o --resume sairia com erro; sobe como nova, com o modelo novo.
func TestUpdateSemConversaSobeComoNova(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, func(o *Options) {
		o.ModeloValido = catalogoDeTeste
		o.Transcript = func(store.Session) string { return "" }
	})
	r := chatReq(dir)
	r.Model = "claude-opus-5-5"
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Update(ctx, s.ID, api.UpdateSessionRequest{Model: ptr("claude-sonnet-5-5")}); err != nil {
		t.Fatal(err)
	}
	sp := chatSpecs(m)
	if len(sp) != 2 || sp[1].Resume || sp[1].Session.Model != "claude-sonnet-5-5" {
		t.Fatalf("sem conversa devia subir como nova com sonnet: %+v", sp)
	}
}

func TestUpdateForaDoCatalogoEEsforcoInvalidoSao400(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, func(o *Options) { o.ModeloValido = catalogoDeTeste })
	s, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	casos := map[string]api.UpdateSessionRequest{
		"modelo fora do catálogo": {Model: ptr("gpt-inventado")},
		"modelo vazio":            {Model: ptr("  ")},
		"esforço inválido":        {Effort: ptr("enorme")},
		"corpo vazio":             {},
	}
	for nome, c := range casos {
		var inv *InvalidError
		if _, err := m.Update(ctx, s.ID, c); !errors.As(err, &inv) {
			t.Errorf("%s: quer InvalidError, veio %v", nome, err)
		}
	}
	if n := len(chatSpecs(m)); n != 1 {
		t.Errorf("pedido inválido reiniciou o agente (%d lançamentos)", n)
	}
}

// Plano 103 (mudou de propósito: antes era 409 session_busy): com turno rodando o modelo troca na hora, sem reiniciar o processo
// (set_model), e o esforço fica agendado: aplicado UMA vez na parada, com --resume.
func TestUpdateComTurnoRodandoTrocaModeloNaHoraEAgendaEsforco(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, func(o *Options) { o.ModeloValido = catalogoDeTeste })
	r := chatReq(dir)
	r.Model, r.Effort = "claude-opus-5-5", api.EffortMedium
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "c1", Text: "lento"}); err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	out, err := m.Update(ctx, s.ID, api.UpdateSessionRequest{Model: ptr("claude-sonnet-5-5"), Effort: ptr(api.EffortLow)})
	if err != nil {
		t.Fatal(err)
	}
	if out.Model != "claude-sonnet-5-5" || out.Effort != api.EffortMedium || out.PendingChange == nil || *out.PendingChange.Effort != api.EffortLow {
		t.Fatalf("em turno: modelo já novo, esforço antigo e pendente: %+v", out)
	}
	if n := len(chatSpecs(m)); n != 1 {
		t.Fatalf("a troca em turno reiniciou o processo (%d lançamentos)", n)
	}
	// repetir o pedido não duplica a pendência
	if _, err := m.Update(ctx, s.ID, api.UpdateSessionRequest{Effort: ptr(api.EffortLow)}); err != nil {
		t.Fatal(err)
	}
	// fim do turno: aplica uma vez
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop})
	esperaAte(t, func() bool { return len(chatSpecs(m)) == 2 })
	sp := chatSpecs(m)
	if !sp[1].Resume || sp[1].Session.Model != "claude-sonnet-5-5" || sp[1].Session.Effort != api.EffortLow {
		t.Errorf("o resume do fim do turno devia levar sonnet/low: %+v", sp[1])
	}
	got, _ := m.Get(ctx, s.ID)
	if got.Effort != api.EffortLow || got.PendingChange != nil {
		t.Errorf("depois de aplicar: %+v", got)
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop})
	time.Sleep(200 * time.Millisecond)
	if n := len(chatSpecs(m)); n != 2 {
		t.Errorf("a troca agendada foi aplicada mais de uma vez (%d lançamentos)", n)
	}
}

// Sessão encerrada: só grava; o Resume seguinte sobe com o modelo novo.
func TestUpdateSessaoEncerradaSoGrava(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, func(o *Options) { o.ModeloValido = catalogoDeTeste })
	r := chatReq(dir)
	r.Model = "claude-opus-5-5"
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.endAsSemGuarda(ctx, s.ID, endReasonDono, ""); err != nil {
		t.Fatal(err)
	}
	out, err := m.Update(ctx, s.ID, api.UpdateSessionRequest{Model: ptr("claude-sonnet-5-5")})
	if err != nil || out.Model != "claude-sonnet-5-5" || out.EndedAt == nil {
		t.Fatalf("encerrada: %+v %v", out, err)
	}
	if n := len(chatSpecs(m)); n != 1 {
		t.Errorf("sessão encerrada não devia lançar nada (%d)", n)
	}
}

// Plano 14: o esforço tem de ser aceito pelo modelo (catálogo). Tabela de teste escrita à mão: haiku-fake só vai até high.
func esforcosDeTeste(model, agent string) ([]string, bool) {
	switch model {
	case "claude-opus-5-5":
		return []string{"low", "medium", "high", "xhigh", "max"}, true
	case "claude-sonnet-5-5":
		return []string{"low", "medium", "high"}, true
	}
	return nil, false
}

func TestEsforcoPrecisaSerAceitoPeloModeloNaCriacaoENoPatch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, func(o *Options) { o.ModeloValido = catalogoDeTeste; o.EsforcosDoModelo = esforcosDeTeste })

	r := chatReq(dir)
	r.Model, r.Effort = "claude-sonnet-5-5", api.EffortMax // criação: sonnet de teste não aceita max
	if _, _, err := m.Create(ctx, r, "", ""); err == nil || !errors.As(err, new(*InvalidError)) || !strings.Contains(err.Error(), "não aceita o esforço max") {
		t.Fatalf("criar sonnet+max: err = %v, quer 400 claro", err)
	}
	r.Model, r.Effort = "claude-opus-5-5", api.EffortMax // opus aceita max
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatalf("criar opus+max: %v", err)
	}
	// PATCH só do modelo: o esforço atual (max) não vale no sonnet
	if _, err := m.Update(ctx, s.ID, api.UpdateSessionRequest{Model: ptr("claude-sonnet-5-5")}); err == nil || !strings.Contains(err.Error(), "não aceita o esforço max") {
		t.Fatalf("PATCH modelo sonnet com esforço max atual: err = %v", err)
	}
	// PATCH dos dois juntos com combinação válida passa
	if out, err := m.Update(ctx, s.ID, api.UpdateSessionRequest{Model: ptr("claude-sonnet-5-5"), Effort: ptr(api.EffortHigh)}); err != nil || out.Effort != api.EffortHigh {
		t.Fatalf("PATCH sonnet+high: %+v, %v", out, err)
	}
	// PATCH só do esforço contra o modelo atual (sonnet)
	if _, err := m.Update(ctx, s.ID, api.UpdateSessionRequest{Effort: ptr(api.EffortXHigh)}); err == nil {
		t.Fatal("PATCH xhigh no sonnet deveria dar 400")
	}
	// nível desconhecido continua 400
	if _, err := m.Update(ctx, s.ID, api.UpdateSessionRequest{Effort: ptr("ultra")}); err == nil {
		t.Fatal("effort ultra deveria dar 400")
	}
}

func esperaAte(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("condição não ocorreu em 5s")
}
