package session

import (
	"context"
	"sync"
	"testing"
)

// launcherQueNaoAbreOrquestradora monta o comando como o Injector (que já emitiu token e gravou a
// config), mas o processo da orquestradora não sobe; o da sessão normal sobe.
type launcherQueNaoAbreOrquestradora struct{}

func (launcherQueNaoAbreOrquestradora) Command(s Spec) (Command, error) {
	if s.Session.Orchestrator {
		return Command{Path: "/nao/existe/agente", Dir: s.Session.Folder}, nil
	}
	return Command{Path: "/bin/sh", Args: []string{"-c", "cat"}, Dir: s.Session.Folder}, nil
}

// Achado da revisão: se a reabertura como orquestradora falha depois do Prepare, o token de escopo e
// a config ficavam válidos. O caminho de volta tem de revogar.
func TestReaberturaQueFalhaRevogaTokenEConfig(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var mu sync.Mutex
	var revogadas []string
	m, _, _, dir := newMgr(t, "cat", func(o *Options) {
		o.Launcher = launcherQueNaoAbreOrquestradora{}
		o.OnRevoke = func(id string) { mu.Lock(); revogadas = append(revogadas, id); mu.Unlock() }
	})
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sessão parada", func() bool { x, _ := m.Get(ctx, s.ID); return x.Status == "parada" })
	if _, err := m.SetOrchestrator(ctx, s.ID, true); err == nil {
		t.Fatal("SetOrchestrator deveria falhar: o processo da orquestradora não sobe")
	}
	mu.Lock()
	n := 0
	for _, id := range revogadas {
		if id == s.ID {
			n++
		}
	}
	mu.Unlock()
	if n == 0 {
		t.Error("token e config da orquestradora não foram revogados na falha da reabertura")
	}
	x, _ := m.Get(ctx, s.ID)
	if x.Orchestrator || x.Status == "encerrada" {
		t.Errorf("sessão deveria voltar a normal e viva: %+v", x)
	}
}
