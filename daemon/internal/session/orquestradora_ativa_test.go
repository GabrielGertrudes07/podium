package session

import (
	"context"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 16: a orquestradora fica parada de verdade entre turnos, esperando as executoras; para o dono ela
// está trabalhando. O daemon informa quantas filhas estão vivas (children_active) para lista, SSE e celular
// concordarem. O status da própria sessão não muda.

func novaOrq(t *testing.T, m *Manager, dir string) api.Session {
	t.Helper()
	r := req(dir)
	r.Orchestrator = true
	o, _, err := m.Create(context.Background(), r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func novaFilha(t *testing.T, m *Manager, dir, paiID string) api.Session {
	t.Helper()
	r := req(dir)
	r.ParentID = &paiID
	f, _, err := m.Create(context.Background(), r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func filhasAtivas(m *Manager, id string) int {
	s, _ := m.Get(context.Background(), id)
	return s.ChildrenActive
}

func TestOrquestradoraChildrenActive(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)

	t.Run("sem filhas fica em zero e parada", func(t *testing.T) {
		o := novaOrq(t, m, dir)
		if filhasAtivas(m, o.ID) != 0 || statusOf(m, o.ID) != "parada" {
			t.Fatalf("children_active=%d status=%s", filhasAtivas(m, o.ID), statusOf(m, o.ID))
		}
	})

	t.Run("filha ativa conta; a lista, o Get e a árvore concordam; o status do pai não muda", func(t *testing.T) {
		o := novaOrq(t, m, dir)
		f := novaFilha(t, m, dir, o.ID)
		m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt}) // o print do dono: filha rodando, pai parado
		if got := filhasAtivas(m, o.ID); got != 1 {
			t.Fatalf("Get: children_active = %d, queria 1", got)
		}
		if st := statusOf(m, o.ID); st != "parada" {
			t.Fatalf("status do pai = %s (o status próprio não muda)", st)
		}
		lista, _ := m.List(ctx, Filter{})
		for _, s := range lista {
			if s.ID == o.ID && s.ChildrenActive != 1 {
				t.Fatalf("List: children_active = %d, queria 1", s.ChildrenActive)
			}
			if s.ID == f.ID && s.ChildrenActive != 0 {
				t.Fatalf("filha comum: children_active = %d", s.ChildrenActive)
			}
		}
		tree, _ := m.Tree(ctx, o.ID)
		if tree.Session.ChildrenActive != 1 {
			t.Fatalf("Tree: children_active = %d", tree.Session.ChildrenActive)
		}
	})

	t.Run("filha que encerra ou para deixa de contar", func(t *testing.T) {
		o := novaOrq(t, m, dir)
		a := novaFilha(t, m, dir, o.ID)
		b := novaFilha(t, m, dir, o.ID)
		m.Apply(ctx, a.ID, status.Event{Kind: status.UserPrompt})
		m.Apply(ctx, b.ID, status.Event{Kind: status.UserPrompt})
		if got := filhasAtivas(m, o.ID); got != 2 {
			t.Fatalf("children_active = %d, queria 2", got)
		}
		m.Apply(ctx, a.ID, status.Event{Kind: status.Stop}) // parada: não conta
		if got := filhasAtivas(m, o.ID); got != 1 {
			t.Fatalf("após Stop: %d, queria 1", got)
		}
		if err := m.End(ctx, b.ID); err != nil {
			t.Fatal(err)
		}
		if got := filhasAtivas(m, o.ID); got != 0 {
			t.Fatalf("após encerrar: %d, queria 0 (volta a parada)", got)
		}
	})

	t.Run("filha esperando o dono NÃO conta como trabalhando (verde falso)", func(t *testing.T) {
		o := novaOrq(t, m, dir)
		f := novaFilha(t, m, dir, o.ID)
		m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
		m.Apply(ctx, f.ID, status.Event{Kind: status.Permission})
		if got := filhasAtivas(m, o.ID); got != 0 {
			t.Fatalf("children_active = %d, queria 0: filha esperando o dono não trabalha", got)
		}
		if g, _ := m.Get(ctx, o.ID); g.AliveChildren != 1 {
			t.Fatalf("alive_children = %d, queria 1 (segue viva)", g.AliveChildren)
		}
	})

	t.Run("orquestradora esperando o dono mantém precisa_voce e ainda informa as filhas", func(t *testing.T) {
		o := novaOrq(t, m, dir)
		f := novaFilha(t, m, dir, o.ID)
		m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
		m.Apply(ctx, o.ID, status.Event{Kind: status.UserPrompt})
		m.Apply(ctx, o.ID, status.Event{Kind: status.Permission})
		got, _ := m.Get(ctx, o.ID)
		if got.Status != "precisa_voce" || got.ChildrenActive != 1 {
			t.Fatalf("status=%s children_active=%d", got.Status, got.ChildrenActive)
		}
	})

	t.Run("filha de outra orquestradora não conta", func(t *testing.T) {
		o1 := novaOrq(t, m, dir)
		o2 := novaOrq(t, m, dir)
		f := novaFilha(t, m, dir, o2.ID)
		m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
		if filhasAtivas(m, o1.ID) != 0 || filhasAtivas(m, o2.ID) != 1 {
			t.Fatalf("o1=%d o2=%d", filhasAtivas(m, o1.ID), filhasAtivas(m, o2.ID))
		}
	})
}

// Item C: a mudança de estado da filha chega ao cliente como session.updated do pai, sem polling.
func TestMudancaDaFilhaPublicaSessionUpdatedDoPai(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	evs, cancel := m.Events()
	defer cancel()

	ultimo := func() (int, bool) {
		n, ok := 0, false
		for len(evs) > 0 {
			e := <-evs
			if s, isS := e.Data.(api.Session); e.Type == api.EventSessionUpdated && isS && s.ID == o.ID {
				n, ok = s.ChildrenActive, true
			}
		}
		return n, ok
	}
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	if n, ok := ultimo(); !ok || n != 1 {
		t.Fatalf("após a filha ficar ativa: updated do pai = (%d, %v), queria (1, true)", n, ok)
	}
	if err := m.End(ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	if n, ok := ultimo(); !ok || n != 0 {
		t.Fatalf("após a filha encerrar: updated do pai = (%d, %v), queria (0, true)", n, ok)
	}
}
