package session

import (
	"context"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// reinicia simula o ciclo do daemon: o Manager antigo para (processos mortos, banco intacto) e um
// novo sobe e restaura as sessões vivas. Devolve o novo Manager e o launcher dele.
func reinicia(t *testing.T, old *Manager, st *store.Store) (*Manager, *fakeLauncher) {
	t.Helper()
	old.Shutdown()
	fl := &fakeLauncher{script: "cat"}
	m := New(st, Options{Launcher: fl, PendingAfter: time.Minute, EnterDelay: 10 * time.Millisecond, StopGrace: time.Second})
	t.Cleanup(m.Shutdown)
	if _, errs := m.RestoreOnStart(context.Background()); len(errs) != 0 {
		t.Fatalf("RestoreOnStart: %v", errs)
	}
	return m, fl
}

func promptsDe(fl *fakeLauncher) []string {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	var out []string
	for _, s := range fl.specs {
		out = append(out, s.Prompt)
	}
	return out
}

// Item A/B: sessão que trabalhava quando o daemon reiniciou recebe a mensagem de retomada UMA vez e
// volta ativa (não "parada esperando o dono", o defeito do dono de 28/11).
func TestReinicioComSessaoAtivaEnviaMensagemDeRetomadaUmaVez(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt}) // no meio de um turno

	m2, fl := reinicia(t, m, st)
	got := promptsDe(fl)
	if len(got) != 1 || got[0] != MensagemRetomada || !fl.specs[0].Resume {
		t.Fatalf("retomada: prompts=%q resume=%v, quer exatamente [%q] com resume", got, fl.specs[0].Resume, MensagemRetomada)
	}
	if got := statusOf(m2, s.ID); got != "ativa" {
		t.Errorf("status após a retomada = %q, quer ativa", got)
	}
}

// Sessão que já estava parada (fim de turno) volta como estava: sem mensagem, e o motivo da parada
// continua "fim_do_turno" (não vira "daemon reiniciou").
func TestReinicioComSessaoParadaNaoEnviaMensagem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop}) // turno terminou
	if g, _ := m.Get(ctx, s.ID); g.StoppedReason != "fim_do_turno" {
		t.Fatalf("stopped_reason após Stop = %q, quer fim_do_turno", g.StoppedReason)
	}

	m2, fl := reinicia(t, m, st)
	if got := promptsDe(fl); len(got) != 1 || got[0] != "" {
		t.Fatalf("sessão parada não deve receber mensagem: %q", got)
	}
	g, _ := m2.Get(ctx, s.ID)
	if g.Status != "parada" || g.StoppedReason != "fim_do_turno" {
		t.Errorf("voltou como %q/%q, quer parada/fim_do_turno", g.Status, g.StoppedReason)
	}
}

// Sessão que esperava o dono (aprovação aberta): o pedido foi cancelado pelo reinício, então ela recebe
// a mensagem própria para reapresentá-lo (nunca a de "continue", que passaria por cima da decisão).
func TestReinicioComSessaoPrecisaDeVoceReapresentaOPedido(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	m.Apply(ctx, s.ID, status.Event{Kind: status.Permission})
	if got := statusOf(m, s.ID); got != "precisa_voce" {
		t.Fatalf("pré-condição: %q", got)
	}
	_, fl := reinicia(t, m, st)
	if got := promptsDe(fl); len(got) != 1 || got[0] != MensagemRetomadaPedido {
		t.Fatalf("prompts = %q, quer [%q]", got, MensagemRetomadaPedido)
	}
}

// Item F: 4 reinícios seguidos. Só as 3 primeiras retomadas são automáticas; a 4ª fica parada com aviso.
func TestQuatroReiniciosSeguidosRespeitamOLimiteDeRetomadas(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	for i := 1; i <= 4; i++ {
		var fl *fakeLauncher
		m, fl = reinicia(t, m, st)
		got := promptsDe(fl)
		if i <= MaxRetomadasPorHora {
			if len(got) != 1 || got[0] != MensagemRetomada {
				t.Fatalf("reinício %d: prompts=%q, quer a mensagem de retomada", i, got)
			}
			continue
		}
		if len(got) != 1 || got[0] != "" {
			t.Fatalf("reinício %d: passou do limite e ainda enviou mensagem: %q", i, got)
		}
		g, _ := m.Get(ctx, s.ID)
		if g.Status != "parada" || g.StoppedReason != "limite_retomadas" {
			t.Errorf("reinício %d: %q/%q, quer parada/limite_retomadas", i, g.Status, g.StoppedReason)
		}
	}
}

// A janela é de 1 hora: retomadas antigas não contam.
func TestRetomadasAntigasNaoContamNoLimite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	velho := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339)
	for i := 0; i < 5; i++ {
		if err := st.AddEvent(ctx, s.ID, EventoRetomadaAuto, "{}", velho); err != nil {
			t.Fatal(err)
		}
	}
	_, fl := reinicia(t, m, st)
	if got := promptsDe(fl); len(got) != 1 || got[0] != MensagemRetomada {
		t.Fatalf("retomadas de 2 h atrás não deveriam contar: %q", got)
	}
}

// Item A: o motivo da parada vem do evento que a causou, e some quando a sessão volta a trabalhar.
func TestMotivoDaParadaVemDoEvento(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	if g, _ := m.Get(ctx, s.ID); g.StoppedReason != "" {
		t.Errorf("sessão ativa não tem motivo de parada: %q", g.StoppedReason)
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop})
	if g, _ := m.Get(ctx, s.ID); g.StoppedReason != "fim_do_turno" {
		t.Errorf("após Stop: %q", g.StoppedReason)
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	if g, _ := m.Get(ctx, s.ID); g.StoppedReason != "" {
		t.Errorf("voltou a trabalhar e o motivo ficou: %q", g.StoppedReason)
	}
	// input que o agente não confirma: pára por falta de confirmação, não por fim de turno
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop})
	m.Apply(ctx, s.ID, status.Event{Kind: status.InputSent})
	m.Apply(ctx, s.ID, status.Event{Kind: status.PendingTimeout})
	if g, _ := m.Get(ctx, s.ID); g.Status != "parada" || g.StoppedReason != "sem_confirmacao" {
		t.Errorf("após PendingTimeout: %q/%q", g.Status, g.StoppedReason)
	}
}

// H1 (revisão do PR #21): o evento auto_resume é o contador do limite de 3 retomadas por hora. Se ele não
// puder ser gravado, o prompt NÃO pode ser enviado: senão o contador é burlado e um loop de reinícios
// manda mensagem sem limite.
func TestRetomadaSemGravarOEventoNaoEnviaOPrompt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt}) // no meio de um turno

	// o banco recusa gravar o contador (disco cheio, bloqueio…)
	if _, err := st.DB().Exec(`CREATE TRIGGER recusa_auto_resume BEFORE INSERT ON session_event WHEN NEW.type = '` + EventoRetomadaAuto + `' BEGIN SELECT RAISE(ABORT, 'disco cheio'); END`); err != nil {
		t.Fatal(err)
	}
	m2, fl := reinicia(t, m, st)
	if got := promptsDe(fl); len(got) != 1 || got[0] != "" {
		t.Fatalf("o prompt de retomada foi enviado sem registrar a retomada: prompts=%q, quer [\"\"] (volta sem mensagem)", got)
	}
	if !fl.specs[0].Resume {
		t.Error("a sessão devia voltar com --resume mesmo sem a mensagem")
	}
	if g, _ := m2.Get(ctx, s.ID); g.Status == "encerrada" {
		t.Errorf("falha ao gravar o contador não pode encerrar a sessão: %q", g.Status)
	}
	if n, _ := st.CountEventsSince(ctx, s.ID, EventoRetomadaAuto, "2000-01-01T00:00:00Z"); n != 0 {
		t.Errorf("auto_resume gravado %d vezes, quer 0", n)
	}

	// o banco volta: a próxima retomada registra e envia normalmente (1 só), contando no limite
	if _, err := st.DB().Exec(`DROP TRIGGER recusa_auto_resume`); err != nil {
		t.Fatal(err)
	}
	m2.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	_, fl3 := reinicia(t, m2, st)
	if got := promptsDe(fl3); len(got) != 1 || got[0] != MensagemRetomada {
		t.Fatalf("com o banco de volta: prompts=%q, quer [%q]", got, MensagemRetomada)
	}
	if n, _ := st.CountEventsSince(ctx, s.ID, EventoRetomadaAuto, "2000-01-01T00:00:00Z"); n != 1 {
		t.Errorf("auto_resume = %d, quer 1", n)
	}
}
