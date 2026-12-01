package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 33 (29/11): a sessão do dono decidiu orquestrar no MEIO do turno e o POST /orchestrator deu 409
// session_busy. Causa raiz: marcar relança o agente (resume) para carregar o MCP, e isso mataria o turno.
// Agora a marca vale na hora (banco) e só o relançamento fica pendente até a sessão parar.

func nSpecs(fl *fakeLauncher) int {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	return len(fl.specs)
}

// ativaViva deixa uma sessão do tipo avulsa no meio de um turno (ativa) e devolve o id.
func ativaViva(t *testing.T, m *Manager, dir string) string {
	t.Helper()
	id := parada(t, m, dir)
	m.Apply(context.Background(), id, status.Event{Kind: status.UserPrompt})
	waitFor(t, "sessão ativa", func() bool { return statusOf(m, id) == api.StatusAtiva })
	return id
}

func TestMarcarOrquestradoraNoMeioDoTurnoNaoRelanca(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, _, dir := newMgr(t, "cat", nil)
	id := ativaViva(t, m, dir)
	antes := nSpecs(fl)
	m.mu.Lock()
	procAntes := m.live[id].proc
	m.mu.Unlock()

	out, err := m.SetOrchestrator(ctx, id, true)
	if err != nil {
		t.Fatalf("marcar com a sessão ativa = %v, queria aceitar", err)
	}
	if !out.Orchestrator || !out.OrchestratorPending {
		t.Errorf("a marca vale na hora e fica pendente: orchestrator=%v pending=%v", out.Orchestrator, out.OrchestratorPending)
	}
	if got := nSpecs(fl); got != antes {
		t.Errorf("o processo foi relançado no meio do turno (%d -> %d lançamentos)", antes, got)
	}
	m.mu.Lock()
	procDepois := m.live[id].proc
	m.mu.Unlock()
	if procDepois != procAntes || procAntes.Exited() {
		t.Error("o processo do turno em andamento foi trocado ou morto")
	}
	if st := statusOf(m, id); st != api.StatusAtiva {
		t.Errorf("status = %s, o turno segue ativo", st)
	}
	// idempotente: repetir não muda nada
	again, err := m.SetOrchestrator(ctx, id, true)
	if err != nil || !again.OrchestratorPending || nSpecs(fl) != antes {
		t.Errorf("repetir: err=%v pending=%v lançamentos=%d", err, again.OrchestratorPending, nSpecs(fl))
	}
}

func TestFilhaCriadaLogoDepoisDaMarcaNoTurnoTemMae(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	id := ativaViva(t, m, dir)
	if _, err := m.SetOrchestrator(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	f := novaFilha(t, m, dir, id) // antes: 400 "a sessão mãe não é orquestradora"
	if f.ParentID == nil || *f.ParentID != id {
		t.Fatalf("parent_id = %v, queria %s", f.ParentID, id)
	}
}

func TestPendenciaAplicadaUmaVezQuandoParar(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, _, dir := newMgr(t, "cat", nil)
	id := ativaViva(t, m, dir)
	antes := nSpecs(fl)
	if _, err := m.SetOrchestrator(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, id, status.Event{Kind: status.Stop}) // o turno acaba
	waitFor(t, "relançamento como orquestradora", func() bool { return nSpecs(fl) == antes+1 })
	waitFor(t, "pendência limpa", func() bool { x, _ := m.Get(ctx, id); return !x.OrchestratorPending })
	if sp := fl.last(); !sp.Session.Orchestrator {
		t.Errorf("o relançamento deveria carregar o MCP (orquestradora): %+v", sp.Session)
	}
	x, _ := m.Get(ctx, id)
	if !x.Orchestrator || x.EndedAt != nil {
		t.Errorf("deveria seguir viva e orquestradora: %+v", x)
	}
	// novo turno e nova parada: a pendência já foi consumida, não relança de novo
	waitFor(t, "sessão parada", func() bool { return statusOf(m, id) == api.StatusParada })
	m.Apply(ctx, id, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, id, status.Event{Kind: status.Stop})
	time.Sleep(300 * time.Millisecond)
	if got := nSpecs(fl); got != antes+1 {
		t.Errorf("a pendência foi aplicada mais de uma vez (%d lançamentos, queria %d)", got, antes+1)
	}
}

func TestDesmarcarComFilhaVivaContinua409NoTurno(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	id := ativaViva(t, m, dir)
	if _, err := m.SetOrchestrator(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	novaFilha(t, m, dir, id)
	var ac *ActiveChildrenError
	if _, err := m.SetOrchestrator(ctx, id, false); !errors.As(err, &ac) || ac.N != 1 {
		t.Fatalf("desmarcar com filha viva = %v, queria ActiveChildrenError com 1 executora (plano 71)", err)
	}
}

func TestDesmarcarSemFilhaCancelaAPendencia(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, _, dir := newMgr(t, "cat", nil)
	id := ativaViva(t, m, dir)
	antes := nSpecs(fl)
	if _, err := m.SetOrchestrator(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	out, err := m.SetOrchestrator(ctx, id, false)
	if err != nil || out.Orchestrator || out.OrchestratorPending {
		t.Fatalf("desmarcar: err=%v %+v", err, out)
	}
	m.Apply(ctx, id, status.Event{Kind: status.Stop})
	time.Sleep(300 * time.Millisecond)
	if got := nSpecs(fl); got != antes {
		t.Errorf("relançou mesmo desmarcada (%d -> %d)", antes, got)
	}
}

func TestExecutoraNaoAbreNeta(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	mae := novaOrq(t, m, dir)
	filha := novaFilha(t, m, dir, mae.ID)
	r := req(dir)
	r.ParentID = &filha.ID
	_, _, err := m.Create(ctx, r, "", "")
	var inv *InvalidError
	if !errors.As(err, &inv) {
		t.Fatalf("neta sob executora = %v, queria recusa (400)", err)
	}
}
