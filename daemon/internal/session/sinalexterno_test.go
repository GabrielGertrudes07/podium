package session

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 57 (G): morte por sinal externo = uma retomada por hora, avisando a mãe; nunca em laço.

// scriptMorreUmaVez derruba o próprio shell com SIGTERM na primeira subida e vive (cat) nas seguintes.
func scriptMorreUmaVez(dir string) string {
	flag := filepath.Join(dir, "ja-subiu")
	return `if [ -e ` + flag + ` ]; then exec cat; else touch ` + flag + `; kill -TERM $$; sleep 5; fi`
}

func contaSpecs(fl *fakeLauncher) int {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	return len(fl.specs)
}

func TestSessaoMortaPorSigtermVoltaSozinhaUmaVezEAvisaAMae(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	flagDir := t.TempDir()
	m, fl, st, dir := newMgr(t, "cat", nil)
	orq := novaOrq(t, m, dir)
	fl.script = scriptMorreUmaVez(flagDir)
	filha := novaFilha(t, m, dir, orq.ID)

	waitFor(t, "segunda subida (a retomada)", func() bool { return contaSpecs(fl) >= 3 }) // orquestradora, filha, retomada
	sp := fl.last()
	if !sp.Resume || sp.Session.ID != filha.ID || sp.Prompt != MensagemSinalExterno {
		t.Fatalf("a retomada tem de ser resume da filha com a mensagem de sinal: %+v", sp)
	}
	if strings.Contains(sp.Prompt, "reinício") {
		t.Errorf("a mensagem não pode falar de reinício do daemon: %q", sp.Prompt)
	}
	got, _ := st.GetSession(ctx, filha.ID)
	if got.EndedAt != nil {
		t.Fatalf("a sessão morta por sinal tinha de seguir viva, veio encerrada: %+v", got.EndReason)
	}
	n, _ := st.CountEventsSince(ctx, filha.ID, EventoSinalExterno, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339))
	if n != 1 {
		t.Errorf("eventos %s = %d, quer 1", EventoSinalExterno, n)
	}
	evs, _, err := m.ChildEvents(ctx, orq.ID, ChildEventsOpts{Peek: true})
	if err != nil {
		t.Fatal(err)
	}
	var viu bool
	for _, e := range evs {
		if e.Kind == store.ChildSignal && e.ChildID == filha.ID && e.StoppedReason == "retomada" {
			viu = true
		}
	}
	if !viu {
		t.Errorf("a mãe tinha de receber child_signal retomada: %+v", evs)
	}
}

func TestMortePorSinalDuasVezesNaHoraNaoEntraEmLaco(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, st, dir := newMgr(t, "kill -TERM $$; sleep 5", nil)
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "encerrada depois da segunda morte", func() bool {
		x, _ := st.GetSession(ctx, s.ID)
		return x.EndedAt != nil
	})
	if got := contaSpecs(fl); got != 2 {
		t.Errorf("subidas = %d, quer 2 (a original e UMA retomada)", got)
	}
	x, _ := st.GetSession(ctx, s.ID)
	if !strings.Contains(x.EndReason, MotivoSinalExterno) {
		t.Errorf("motivo do encerramento = %q, quer citar %q", x.EndReason, MotivoSinalExterno)
	}
}

func TestSaidaComum_NaoRetomaSozinha(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, st, dir := newMgr(t, "exit 1", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	waitFor(t, "encerrada", func() bool {
		x, _ := st.GetSession(ctx, s.ID)
		return x.EndedAt != nil
	})
	if got := contaSpecs(fl); got != 1 {
		t.Errorf("saída com código 1 não é sinal: subidas = %d, quer 1", got)
	}
}

func TestEncerrarPeloDonoNaoViraRetomadaPorSinal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	if err := m.End(ctx, s.ID); err != nil { // o End manda SIGTERM ao processo
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	x, _ := st.GetSession(ctx, s.ID)
	if x.EndedAt == nil || contaSpecs(fl) != 1 {
		t.Fatalf("o End do dono manda SIGTERM e isso não é sinal externo: encerrada=%v subidas=%d", x.EndedAt != nil, contaSpecs(fl))
	}
}
