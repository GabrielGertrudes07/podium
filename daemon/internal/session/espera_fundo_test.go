package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 62: o agente roda o preflight em segundo plano e encerra o turno esperando o aviso. Para o dono e para
// a orquestradora isso é "esperando segundo plano" (motivo background), não "parada · fim do turno".

func mgrComTranscript(t *testing.T, mut func(*Options)) (*Manager, *store.Store, string, string) {
	t.Helper()
	jsonl := filepath.Join(t.TempDir(), "conversa.jsonl")
	m, _, st, dir := newMgr(t, "cat", func(o *Options) {
		optsPush(o)
		o.Transcript = func(store.Session) string { return jsonl }
		if mut != nil {
			mut(o)
		}
	})
	return m, st, dir, jsonl
}

func anexar(t *testing.T, path string, linhas ...string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, l := range linhas {
		f.WriteString(l + "\n")
	}
}

func linhaPodiumNaMae(t *testing.T, m *Manager, mae string) bool {
	return strings.Contains(saidaDaMae(t, m, mae), "[Podium]")
}

func TestStopComTarefaDeFundoViraBackgroundSemAvisarAMae(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, st, dir, jsonl := mgrComTranscript(t, nil)
	o := novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, o.ID)

	anexar(t, jsonl, jUseBash, jResBash, jTexto)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})

	row, _ := st.GetSession(ctx, f.ID)
	if row.Status != api.StatusParada || row.StoppedReason != StopBackground {
		t.Fatalf("status=%s motivo=%q, quer parada/background", row.Status, row.StoppedReason)
	}
	got, err := m.get(ctx, f.ID)
	if err != nil || got.StoppedDetail != "preflight completo" {
		t.Errorf("stopped_detail = %q (err %v), quer o que ela espera", got.StoppedDetail, err)
	}
	if n := len(tipos(eventosDaMae(t, m, o.ID), "child_state")); n != 0 {
		t.Errorf("a espera de fundo gerou %d aviso(s) para a mãe, quer 0", n)
	}
	time.Sleep(300 * time.Millisecond) // passa o debounce do aviso
	if linhaPodiumNaMae(t, m, o.ID) {
		t.Error("a mãe recebeu linha [Podium] por uma espera de segundo plano")
	}
	if mae, _ := m.get(ctx, o.ID); mae.ChildrenStopped != 0 {
		t.Errorf("children_stopped = %d, quer 0 (filha esperando segundo plano não conta como parada)", mae.ChildrenStopped)
	}
	// idle_prompt com a tarefa ainda pendente: nada muda e nada vira aviso
	m.Apply(ctx, f.ID, status.Event{Kind: status.IdlePrompt})
	row2, _ := st.GetSession(ctx, f.ID)
	if row2.StoppedReason != StopBackground || row2.StoppedAt != row.StoppedAt || len(eventosDaMae(t, m, o.ID)) != 0 {
		t.Errorf("idle_prompt mexeu na espera: %+v eventos=%d", row2, len(eventosDaMae(t, m, o.ID)))
	}
}

// Quando a tarefa avisa o fim e o turno seguinte termina, a parada é de verdade: motivo fim_do_turno, aviso à
// mãe e o relógio da parada recomeça (o teto de "parada sem concluir" conta daí).
func TestFimDaTarefaDeFundoViraParadaDeVerdade(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, st, dir, jsonl := mgrComTranscript(t, nil)
	o := novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, o.ID)
	anexar(t, jsonl, jUseBash, jResBash)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	antes, _ := st.GetSession(ctx, f.ID)
	if antes.StoppedReason != StopBackground {
		t.Fatalf("motivo = %q", antes.StoppedReason)
	}

	time.Sleep(1100 * time.Millisecond) // stopped_at tem resolução de segundo
	anexar(t, jsonl, jNotBash)
	// a notificação acorda o agente sem hook de status; o turno dele acaba com Stop: parada → parada
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})

	depois, _ := st.GetSession(ctx, f.ID)
	if depois.Status != api.StatusParada || depois.StoppedReason != StopFimDoTurno {
		t.Fatalf("status=%s motivo=%q, quer parada/fim_do_turno", depois.Status, depois.StoppedReason)
	}
	if depois.StoppedAt == antes.StoppedAt {
		t.Error("o relógio da parada não recomeçou")
	}
	st1 := tipos(eventosDaMae(t, m, o.ID), "child_state")
	if len(st1) != 1 || st1[0].From != "ativa" || st1[0].To != "parada" || st1[0].StoppedReason != StopFimDoTurno {
		t.Fatalf("avisos = %+v, quer 1 (ativa→parada, fim_do_turno)", st1)
	}
	waitFor(t, "a linha [Podium] da parada de verdade", func() bool { return linhaPodiumNaMae(t, m, o.ID) })
	// repetir o Stop não duplica
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	if n := len(tipos(eventosDaMae(t, m, o.ID), "child_state")); n != 1 {
		t.Errorf("Stop repetido gerou %d avisos", n)
	}
}

// Tarefa de fundo que termina enquanto o agente ainda trabalha (volta a ativa): o Stop seguinte é parada comum.
func TestTarefaTerminadaNoMeioDoTurnoNaoViraBackground(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, st, dir, jsonl := mgrComTranscript(t, nil)
	o := novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, o.ID)
	anexar(t, jsonl, jUseBash, jResBash, jNotBash)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	if r, _ := st.GetSession(ctx, f.ID); r.StoppedReason != StopFimDoTurno {
		t.Errorf("motivo = %q, quer fim_do_turno (a tarefa já avisou o fim)", r.StoppedReason)
	}
	// voltou a trabalhar: a espera some e o status é ativa
	g := filhaTrabalhando(t, m, dir, o.ID)
	anexar(t, jsonl, jUseMon, jResMon)
	m.Apply(ctx, g.ID, status.Event{Kind: status.Stop})
	m.Apply(ctx, g.ID, status.Event{Kind: status.PreTool, Tool: "Bash"})
	if r, _ := st.GetSession(ctx, g.ID); r.Status != api.StatusAtiva || r.StoppedReason != "" {
		t.Errorf("ao acordar: status=%s motivo=%q", r.Status, r.StoppedReason)
	}
}

// Plano 07, N (caso real do dono): preflight de 46 min em background acordou a mãe com child_stalled. Esperar tarefa de fundo
// é trabalho em qualquer duração: nenhum aviso de parada, nem aos 45 min nem depois.
func TestEsperaDeFundoLongaNaoGeraChildStalled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, dir, jsonl := mgrComTranscript(t, nil)
	o := novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, o.ID)
	anexar(t, jsonl, jUseBash, jResBash)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	for _, min := range []int{20, 46, 80} {
		if n, err := m.ScanStalled(ctx, time.Now().Add(time.Duration(min)*time.Minute)); err != nil || n != 0 {
			t.Fatalf("aos %d min: avisos=%d err=%v, quer 0", min, n, err)
		}
	}
	if es := tipos(eventosDaMae(t, m, o.ID), "child_stalled"); len(es) != 0 {
		t.Fatalf("child_stalled = %+v, quer nenhum", es)
	}
}

// Plano 07, N: a 1ª tarefa de fundo acaba (timeout) e outra é relançada logo depois, antes de o status voltar a "background":
// a parada fim_do_turno com tarefa pendente não é parada sem concluir.
func TestTarefaRelancadaNoIntervaloNaoGeraChildStalled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, st, dir, jsonl := mgrComTranscript(t, func(o *Options) { o.StallAfter = 10 * time.Minute })
	o := novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, o.ID)
	anexar(t, jsonl, jUseBash, jResBash, jNotBash) // a 1ª tarefa já avisou o fim
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	if r, _ := st.GetSession(ctx, f.ID); r.StoppedReason != StopFimDoTurno {
		t.Fatalf("motivo = %q, quer fim_do_turno (sem tarefa pendente ainda)", r.StoppedReason)
	}
	anexar(t, jsonl, jUseMon, jResMon) // relançou outra: pendente, sem hook de status
	if n, err := m.ScanStalled(ctx, time.Now().Add(11*time.Minute)); err != nil || n != 0 {
		t.Fatalf("com tarefa relançada: avisos=%d err=%v, quer 0", n, err)
	}
	anexar(t, jsonl, jFimMon) // sem tarefa pendente de verdade, o alarme volta
	if n, _ := m.ScanStalled(ctx, time.Now().Add(12*time.Minute)); n != 1 {
		t.Fatalf("sem tarefa pendente: avisos=%d, quer 1", n)
	}
}

// Sessão sem detector (Transcript ausente, ou Codex) segue como antes: Stop é fim_do_turno.
func TestSemTranscriptStopContinuaFimDoTurno(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	o := novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, o.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	if r, _ := st.GetSession(ctx, f.ID); r.StoppedReason != StopFimDoTurno {
		t.Errorf("motivo = %q", r.StoppedReason)
	}
}
