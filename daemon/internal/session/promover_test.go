package session

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Bug do dono (28/11): sessão nova, parada, sem nenhuma mensagem; ao virar orquestradora o relançamento
// usava `claude --resume <id>`, que sai com código 1 porque ainda não existe conversa. A sessão sumia.

func parada(t *testing.T, m *Manager, dir string) string {
	t.Helper()
	ctx := context.Background()
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sessão parada", func() bool { x, _ := m.Get(ctx, s.ID); return x.Status == "parada" })
	return s.ID
}

func TestPromoverSemConversaRelancaSemResume(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, _, dir := newMgr(t, "cat", func(o *Options) {
		o.Transcript = func(store.Session) string { return "" } // nenhuma conversa gravada
	})
	id := parada(t, m, dir)
	if _, err := m.SetOrchestrator(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	sp := fl.last()
	if !sp.Session.Orchestrator {
		t.Fatalf("o relançamento deveria ser como orquestradora: %+v", sp.Session)
	}
	if sp.Resume {
		t.Error("sem conversa não pode usar --resume (o claude sai com código 1)")
	}
	x, _ := m.Get(ctx, id)
	if !x.Orchestrator || x.EndedAt != nil {
		t.Errorf("deveria seguir viva e orquestradora: %+v", x)
	}
}

func TestPromoverComConversaUsaResume(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, _, dir := newMgr(t, "cat", func(o *Options) {
		o.Transcript = func(store.Session) string { return "/algum/arquivo.jsonl" }
	})
	id := parada(t, m, dir)
	if _, err := m.SetOrchestrator(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if sp := fl.last(); !sp.Resume || !sp.Session.Orchestrator {
		t.Errorf("com conversa gravada o resume continua valendo: %+v", sp)
	}
}

func TestPromoverCodexContinuaComResume(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, st, dir := newMgr(t, "cat", func(o *Options) {
		o.Transcript = func(store.Session) string { return "" } // Transcript é só do Claude
	})
	r := req(dir)
	r.Agent = "codex"
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sessão parada", func() bool { x, _ := m.Get(ctx, s.ID); return x.Status == "parada" })
	if err := st.SetAgentSessionID(ctx, s.ID, "019a0000-0000-7000-8000-000000000001", store.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetOrchestrator(ctx, s.ID, true); err != nil {
		t.Fatal(err)
	}
	if sp := fl.last(); !sp.Resume {
		t.Errorf("Codex com id de conversa segue com resume: %+v", sp)
	}
}

// launcherOrqMorreLogo: o processo da orquestradora sai com 1 logo depois de subir (como o claude
// com --resume sem conversa); o da sessão normal fica vivo.
type launcherOrqMorreLogo struct {
	mu    sync.Mutex
	specs []Spec
}

func (l *launcherOrqMorreLogo) Command(s Spec) (Command, error) {
	l.mu.Lock()
	l.specs = append(l.specs, s)
	l.mu.Unlock()
	if s.Session.Orchestrator {
		return Command{Path: "/bin/sh", Args: []string{"-c", "sleep 0.3; exit 1"}, Dir: s.Session.Folder}, nil
	}
	return Command{Path: "/bin/sh", Args: []string{"-c", "cat"}, Dir: s.Session.Folder}, nil
}

// A falha é assíncrona (o processo sobe e morre depois): volta ao estado anterior, sem encerrar calada.
func TestPromoverQueMorreLogoVoltaAoEstadoAnterior(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var mu sync.Mutex
	revogou := 0
	ll := &launcherOrqMorreLogo{}
	m, _, _, dir := newMgr(t, "cat", func(o *Options) {
		o.Launcher = ll
		o.Transcript = func(store.Session) string { return "/algum/arquivo.jsonl" } // força resume: o pior caso
		o.OnRevoke = func(string) { mu.Lock(); revogou++; mu.Unlock() }
	})
	id := parada(t, m, dir)
	if _, err := m.SetOrchestrator(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "voltar a sessão normal e viva", func() bool {
		x, _ := m.Get(ctx, id)
		ll.mu.Lock()
		n := len(ll.specs)
		ll.mu.Unlock()
		return n >= 3 && !x.Orchestrator && x.EndedAt == nil && x.Status == "parada"
	})
	time.Sleep(500 * time.Millisecond) // não pode encerrar depois
	x, _ := m.Get(ctx, id)
	if x.EndedAt != nil || x.Orchestrator {
		t.Errorf("deveria estar viva e sem a marca: %+v", x)
	}
	mu.Lock()
	defer mu.Unlock()
	if revogou == 0 {
		t.Error("o token de escopo da tentativa que falhou precisa ser revogado")
	}
}
