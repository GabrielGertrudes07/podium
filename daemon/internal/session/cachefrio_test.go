package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

func contaEventosFrios(t *testing.T, st *store.Store, id string) []store.SessionEvent {
	t.Helper()
	evs, err := st.Events(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.SessionEvent
	for _, e := range evs {
		if e.Type == "retomada_cache_frio" {
			out = append(out, e)
		}
	}
	return out
}

// Acordar sessão parada há mais que o TTL registra a retomada fria no histórico; parada há pouco, não.
func TestRegistraRetomadaFriaSoComCacheFrio(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	x, _ := st.GetSession(ctx, s.ID)
	x.Model, x.ContextTokens = "claude-sonnet-5-5", 100_000

	x.StoppedAt = time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	m.registraRetomadaFria(ctx, x)
	if n := len(contaEventosFrios(t, st, s.ID)); n != 0 {
		t.Fatalf("parada há 1 min (quente): %d eventos, esperado 0", n)
	}

	x.StoppedAt = time.Now().Add(-10 * time.Minute).UTC().Format(time.RFC3339)
	m.registraRetomadaFria(ctx, x)
	evs := contaEventosFrios(t, st, s.ID)
	if len(evs) != 1 || !strings.Contains(evs[0].Data, `"custo_estimado_usd":0.25`) {
		t.Fatalf("parada há 10 min: %+v, esperado 1 evento com custo 0.25", evs)
	}
}

func TestToAPIExpoeCacheFrio(t *testing.T) {
	t.Parallel()
	x := store.Session{Model: "claude-sonnet-5-5", ContextTokens: 100_000, Status: "parada",
		StoppedAt: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)}
	a := toAPI(x)
	if a.CacheColdSince == "" || a.ResumeCostUSD != 0.25 {
		t.Errorf("frio=%q custo=%v, esperado preenchidos (0.25)", a.CacheColdSince, a.ResumeCostUSD)
	}
	if !cost.CacheFrio(a.CacheColdSince, time.Now()) {
		t.Error("parada há 1 h com TTL de 5 min: já esfriou")
	}
	x.StoppedAt = ""
	if a := toAPI(x); a.CacheColdSince != "" || a.ResumeCostUSD != 0 {
		t.Errorf("sessão não parada não tem cache frio: %q %v", a.CacheColdSince, a.ResumeCostUSD)
	}
}
