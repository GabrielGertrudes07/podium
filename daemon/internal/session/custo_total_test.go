package session

import (
	"context"
	"math"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 16, item G: o cartão da orquestradora mostra o custo dela + o de todas as executoras. A soma é
// feita uma vez, no daemon (cost_total_usd); cost_usd segue sendo só o custo próprio.

func perto(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func gasta(t *testing.T, m *Manager, id string, usd float64) {
	t.Helper()
	if err := m.ApplyCost(context.Background(), api.CostUpdatedData{SessionID: id, CostUSD: usd}, 0); err != nil {
		t.Fatal(err)
	}
}

func totalDe(m *Manager, id string) float64 {
	s, _ := m.Get(context.Background(), id)
	return s.CostTotalUSD
}

func TestCustoTotalDaOrquestradora(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)

	t.Run("sem filhas o total é o próprio custo", func(t *testing.T) {
		o := novaOrq(t, m, dir)
		gasta(t, m, o.ID, 0.446)
		if got := totalDe(m, o.ID); !perto(got, 0.446) {
			t.Fatalf("total = %v, queria 0,446", got)
		}
	})

	t.Run("pai 0,446 + filhas 0,357 e 0,340 = 1,143 em Get, List e Tree, e o custo próprio não muda", func(t *testing.T) {
		o := novaOrq(t, m, dir)
		a := novaFilha(t, m, dir, o.ID)
		b := novaFilha(t, m, dir, o.ID)
		gasta(t, m, o.ID, 0.446)
		gasta(t, m, a.ID, 0.357)
		gasta(t, m, b.ID, 0.340)
		got, _ := m.Get(ctx, o.ID)
		if !perto(got.CostTotalUSD, 1.143) || !perto(got.CostUSD, 0.446) {
			t.Fatalf("Get: total=%v próprio=%v", got.CostTotalUSD, got.CostUSD)
		}
		lista, _ := m.List(ctx, Filter{})
		for _, s := range lista {
			switch s.ID {
			case o.ID:
				if !perto(s.CostTotalUSD, 1.143) {
					t.Fatalf("List pai: total=%v", s.CostTotalUSD)
				}
			case a.ID:
				if !perto(s.CostTotalUSD, 0.357) {
					t.Fatalf("List filha: total=%v", s.CostTotalUSD)
				}
			}
		}
		tree, _ := m.Tree(ctx, o.ID)
		if !perto(tree.Session.CostTotalUSD, 1.143) {
			t.Fatalf("Tree: total=%v", tree.Session.CostTotalUSD)
		}
	})

	t.Run("filha encerrada continua na soma", func(t *testing.T) {
		o := novaOrq(t, m, dir)
		a := novaFilha(t, m, dir, o.ID)
		gasta(t, m, o.ID, 0.446)
		gasta(t, m, a.ID, 0.357)
		if err := m.End(ctx, a.ID); err != nil {
			t.Fatal(err)
		}
		if got := totalDe(m, o.ID); !perto(got, 0.803) {
			t.Fatalf("total = %v, queria 0,803 (a encerrada conta)", got)
		}
	})

	t.Run("neto: orquestradora filha de orquestradora soma recursivamente, uma vez cada", func(t *testing.T) {
		avo := novaOrq(t, m, dir)
		pai := novaFilha(t, m, dir, avo.ID)
		if _, err := m.SetOrchestrator(ctx, pai.ID, true); err != nil {
			t.Skipf("depth/orquestradora aninhada indisponível aqui: %v", err)
		}
		neto := novaFilha(t, m, dir, pai.ID)
		gasta(t, m, avo.ID, 1)
		gasta(t, m, pai.ID, 2)
		gasta(t, m, neto.ID, 4)
		if got := totalDe(m, avo.ID); !perto(got, 7) {
			t.Fatalf("avô = %v, queria 7", got)
		}
		if got := totalDe(m, pai.ID); !perto(got, 6) {
			t.Fatalf("pai = %v, queria 6 (o neto não pode ser contado duas vezes)", got)
		}
	})

	t.Run("executora aberta depois entra na soma na hora e o pai é republicado", func(t *testing.T) {
		o := novaOrq(t, m, dir)
		gasta(t, m, o.ID, 0.446)
		evs, cancel := m.Events()
		defer cancel()
		f := novaFilha(t, m, dir, o.ID)
		gasta(t, m, f.ID, 0.357)
		var visto float64
		achou := false
		for len(evs) > 0 {
			e := <-evs
			if s, ok := e.Data.(api.Session); ok && e.Type == api.EventSessionUpdated && s.ID == o.ID {
				visto, achou = s.CostTotalUSD, true
			}
		}
		if !achou || !perto(visto, 0.803) {
			t.Fatalf("session.updated do pai: achou=%v total=%v, queria 0,803", achou, visto)
		}
	})
}

// Dado corrompido (ciclo de parent_id) não pode travar nem contar a mesma sessão duas vezes.
func TestCustoTotalToleraCiclo(t *testing.T) {
	t.Parallel()
	a, b := "a", "b"
	all := []store.Session{
		{ID: "a", ParentID: &b, CostUSD: 1},
		{ID: "b", ParentID: &a, CostUSD: 2},
	}
	got := custoTotais(all)
	if !perto(got["a"], 3) || !perto(got["b"], 3) {
		t.Fatalf("totais = %v, queria 3 e 3", got)
	}
}
