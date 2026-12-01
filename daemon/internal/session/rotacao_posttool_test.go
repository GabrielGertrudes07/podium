package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 64: sessão em turno cruza o teto e o aviso sai pela PostToolUse (antes só saía quando ela parava).
func TestAvisoDeRotacaoNoMeioDoTurnoSaiPelaPostToolUse(t *testing.T) {
	ctx := context.Background()
	m, _, _, dir := newMgr(t, roteiroSemEco, nil)
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	prontas(t, m, s.ID)
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt}) // em turno

	custo(t, m, s.ID, 1, 120_000) // abaixo do teto (150 mil): nada pendente
	if got := m.AvisoPosTool(ctx, s.ID); got != "" {
		t.Fatalf("abaixo do teto devolveu aviso: %q", got)
	}
	custo(t, m, s.ID, 1, 160_000) // cruza em turno
	if strings.Contains(saida(t, m, s.ID), "Seu contexto está em") {
		t.Fatal("em turno o aviso não pode ser digitado no terminal")
	}
	got := m.AvisoPosTool(ctx, s.ID)
	if !strings.Contains(got, "Seu contexto está em 160 mil tokens") || !strings.Contains(got, "PARE ao fim deste turno") {
		t.Fatalf("aviso da PostToolUse = %q", got)
	}
	m.ConfirmarAvisoPosTool(ctx, s.ID)                   // o hook escreveu o texto
	if again := m.AvisoPosTool(ctx, s.ID); again != "" { // segunda PostToolUse sem novo cruzamento
		t.Fatalf("repetiu o aviso: %q", again)
	}
	custo(t, m, s.ID, 1, 170_000)
	if again := m.AvisoPosTool(ctx, s.ID); again != "" {
		t.Fatalf("repetiu o aviso depois de crescer mais: %q", again)
	}
	// parar depois de entregue não digita o aviso de novo
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop})
	esperaParada(t, m, s.ID)
	custo(t, m, s.ID, 1, 171_000)
	if n := strings.Count(saida(t, m, s.ID), "Seu contexto está em"); n != 0 {
		t.Fatalf("o aviso já entregue pelo hook foi digitado ao parar (%d)", n)
	}

	// cai abaixo de 70% do teto (compactou) e cruza de novo, em turno: rearma
	custo(t, m, s.ID, 1, 40_000)
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	custo(t, m, s.ID, 1, 155_000)
	if got := m.AvisoPosTool(ctx, s.ID); !strings.Contains(got, "155 mil tokens") {
		t.Fatalf("depois de cair abaixo de 70%% devia avisar de novo: %q", got)
	}
	m.ConfirmarAvisoPosTool(ctx, s.ID)
}

func TestAvisoDeRotacaoNoMeioDoTurnoNaoVaiParaConcluida(t *testing.T) {
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	prontas(t, m, s.ID)
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	custo(t, m, s.ID, 1, 160_000) // pendente
	if err := st.SetConcluded(ctx, s.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := m.AvisoPosTool(ctx, s.ID); got != "" {
		t.Fatalf("sessão concluída recebeu o aviso: %q", got)
	}
}

func TestAvisoDeRotacaoNaoSaiParaSessaoDesconhecida(t *testing.T) {
	m, _, _, _ := newMgr(t, roteiroSemEco, nil)
	if got := m.AvisoPosTool(context.Background(), "nao-existe"); got != "" {
		t.Fatalf("sessão desconhecida: %q", got)
	}
}

// Achado média 1 do PR 195: o rot_self só vale depois de o texto ser escrito; se a escrita falha, a entrega ao parar segue.
func TestAvisoPosToolNaoGravaRotSelfAntesDaEscrita(t *testing.T) {
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	prontas(t, m, s.ID)
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	custo(t, m, s.ID, 1, 160_000)
	if got := m.AvisoPosTool(ctx, s.ID); got == "" {
		t.Fatal("devia devolver o aviso")
	}
	if f, _ := st.Flags(ctx, s.ID); f[flagRotSelf] != "" {
		t.Fatal("rot_self gravado antes de o hook escrever o texto")
	}
	m.ConfirmarAvisoPosTool(ctx, s.ID)
	if f, _ := st.Flags(ctx, s.ID); f[flagRotSelf] == "" {
		t.Fatal("rot_self não gravado depois da confirmação")
	}
}

// Achado média 1: guardMu ocupado não pode prender a PostToolUse além dos 3 s do hook.
func TestAvisoPosToolNaoEsperaGuardMuOcupado(t *testing.T) {
	ctx := context.Background()
	m, _, _, dir := newMgr(t, roteiroSemEco, nil)
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	prontas(t, m, s.ID)
	m.guardMu.Lock()
	defer m.guardMu.Unlock()
	feito := make(chan string, 1)
	go func() { feito <- m.AvisoPosTool(ctx, s.ID) }()
	select {
	case got := <-feito:
		if got != "" {
			t.Fatalf("devolveu %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("AvisoPosTool ficou preso no guardMu")
	}
}
