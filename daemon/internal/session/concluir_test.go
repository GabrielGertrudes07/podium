package session

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 29, item A: a filha que reporta concluida=true e para se encerra sozinha depois de uma graça curta.

func relatarConcluida(t *testing.T, m *Manager, id string) {
	t.Helper()
	if err := m.ReportStatus(context.Background(), id, api.ReportRequest{Etapa: "tudo pronto", PR: "42", Concluida: true}); err != nil {
		t.Fatal(err)
	}
}

func TestFilhaConcluidaParadaSeEncerraDepoisDaGraca(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", func(o *Options) { o.ConcluirGrace = 20 * time.Second })
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	relatarConcluida(t, m, f.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})

	// dentro da graça (o relatório final ainda aparece): nada acontece
	if n, err := m.ScanConcluded(ctx, time.Now().Add(5*time.Second)); err != nil || n != 0 {
		t.Fatalf("dentro da graça: n=%d err=%v, quer 0", n, err)
	}
	if statusOf(m, f.ID) != "parada" {
		t.Fatalf("status = %s, quer parada (viva)", statusOf(m, f.ID))
	}
	// passada a graça: encerra
	if n, err := m.ScanConcluded(ctx, time.Now().Add(time.Minute)); err != nil || n != 1 {
		t.Fatalf("passada a graça: n=%d err=%v, quer 1", n, err)
	}
	row, _ := st.GetSession(ctx, f.ID)
	if row.EndedAt == nil || row.Status != "encerrada" || row.StoppedReason != StopConcluido {
		t.Fatalf("filha = ended %v status %s stopped_reason %q; quer encerrada com %q", row.EndedAt, row.Status, row.StoppedReason, StopConcluido)
	}
	// a mãe fica sabendo: child_state parada→encerrada com o motivo concluido (para o motor de aviso e o esperar_filhas)
	var achou bool
	for _, e := range tipos(eventosDaMae(t, m, o.ID), "child_state") {
		if e.To == "encerrada" && e.StoppedReason == StopConcluido && e.ChildID == f.ID {
			achou = true
		}
	}
	if !achou {
		t.Errorf("sem child_state encerrada/concluido para a mãe: %+v", eventosDaMae(t, m, o.ID))
	}
	// idempotente
	if n, _ := m.ScanConcluded(ctx, time.Now().Add(time.Hour)); n != 0 {
		t.Errorf("segunda varredura encerrou de novo (n=%d)", n)
	}
	// o processo foi parado
	waitFor(t, "processo da filha parar", func() bool { return m.LiveCount() == 1 })
}

func TestFilhaConcluidaMasAtivaNaoSeEncerra(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { o.ConcluirGrace = 20 * time.Second })
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	relatarConcluida(t, m, f.ID) // ainda escrevendo o relatório final
	if n, _ := m.ScanConcluded(ctx, time.Now().Add(time.Hour)); n != 0 {
		t.Fatalf("filha ativa foi encerrada no meio do relatório (n=%d)", n)
	}
}

func TestFilhaQueVoltaATrabalharNaoSeEncerra(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { o.ConcluirGrace = 20 * time.Second })
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	relatarConcluida(t, m, f.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	if err := m.InputDoDono(ctx, f.ID, "mais trabalho"); err != nil { // a mãe mandou mais trabalho dentro da graça (plano 53b: a origem reabre)
		t.Fatal(err)
	}
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop}) // parou de novo, sem reportar concluida
	if n, _ := m.ScanConcluded(ctx, time.Now().Add(time.Hour)); n != 0 {
		t.Fatalf("filha que voltou a trabalhar foi encerrada (n=%d)", n)
	}
}

func TestSessaoAvulsaNuncaSeAutoEncerra(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", func(o *Options) { o.ConcluirGrace = 20 * time.Second })
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.ReportStatus(ctx, s.ID, api.ReportRequest{Etapa: "pronto", Concluida: true}); err == nil {
		t.Fatal("sessão sem mãe aceitou reportar_status")
	}
	_ = st.SetConcluded(ctx, s.ID, true) // mesmo com a marca forçada no banco
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop})
	if n, _ := m.ScanConcluded(ctx, time.Now().Add(time.Hour)); n != 0 {
		t.Fatalf("sessão avulsa foi encerrada (n=%d)", n)
	}
	// a orquestradora também não
	o := novaOrq(t, m, dir)
	_ = st.SetConcluded(ctx, o.ID, true)
	if n, _ := m.ScanConcluded(ctx, time.Now().Add(time.Hour)); n != 0 {
		t.Fatalf("orquestradora foi encerrada (n=%d)", n)
	}
}

// O daemon só encerra a sessão: a pasta (worktree) com o trabalho fica no disco.
func TestAutoEncerrarPreservaAPastaDeTrabalho(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { o.ConcluirGrace = 20 * time.Second })
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	marca := dir + "/trabalho.txt"
	if err := os.WriteFile(marca, []byte("não pode sumir"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	relatarConcluida(t, m, f.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	if n, _ := m.ScanConcluded(ctx, time.Now().Add(time.Minute)); n != 1 {
		t.Fatalf("n=%d, quer 1", n)
	}
	if b, err := os.ReadFile(marca); err != nil || string(b) != "não pode sumir" {
		t.Fatalf("a pasta de trabalho foi mexida: %v", err)
	}
}

// Caminho automático, sem varredura manual: a graça vence sozinha (timer) e a filha se fecha.
func TestFilhaConcluidaSeFechaSozinhaPeloRelogio(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", func(o *Options) { o.ConcluirGrace = 80 * time.Millisecond })
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	relatarConcluida(t, m, f.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	waitFor(t, "a filha concluída se encerrar", func() bool {
		r, _ := st.GetSession(ctx, f.ID)
		return r.EndedAt != nil
	})
	if r, _ := st.GetSession(ctx, f.ID); r.StoppedReason != StopConcluido {
		t.Errorf("stopped_reason = %q, quer %q", r.StoppedReason, StopConcluido)
	}
}
