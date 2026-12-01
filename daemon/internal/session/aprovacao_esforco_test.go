package session

import (
	"context"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 12: aprovação de esforço pendente da orquestradora a deixa em precisa_voce até todas serem decididas.
func TestAprovacaoDeEsforcoPendenteMarcaPrecisaVoce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	evs, cancel := m.Events()
	defer cancel()
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt}) // a orquestradora está num turno (esperar)
	now := store.Now()
	for _, slug := range []string{"fluxo-102", "outro"} {
		if _, _, err := st.InsertEffort(ctx, store.Effort{ID: "e-" + slug, OrchestratorID: s.ID, Slug: slug, Title: slug, State: api.EffortPlanejando, Version: 1, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	muda := func(slug, de, para string) {
		t.Helper()
		pk := ""
		if para == api.EffortAguardandoAprovacao {
			pk = "plano"
		}
		if ok, err := st.UpdateEffortState(ctx, "e-"+slug, []string{de}, para, pk, 1, now); err != nil || !ok {
			t.Fatalf("muda %s: %v %v", slug, ok, err)
		}
		m.SincronizarAprovacao(ctx, s.ID)
	}
	passos := []struct {
		nome, slug, de, para, quer string
	}{
		{"pedir_aprovacao liga", "fluxo-102", api.EffortPlanejando, api.EffortAguardandoAprovacao, api.StatusPrecisaVoce},
		{"segundo pedido mantém", "outro", api.EffortPlanejando, api.EffortAguardandoAprovacao, api.StatusPrecisaVoce},
		{"decidir um só não desliga", "fluxo-102", api.EffortAguardandoAprovacao, api.EffortExecutando, api.StatusPrecisaVoce},
		{"decidir o último desliga", "outro", api.EffortAguardandoAprovacao, api.EffortPlanejando, api.StatusAtiva},
	}
	for _, p := range passos {
		muda(p.slug, p.de, p.para)
		if got := statusOf(m, s.ID); got != p.quer {
			t.Fatalf("%s: status = %q, quer %q", p.nome, got, p.quer)
		}
	}
	// o fim do turno com aprovação pendente não vira parada
	muda("fluxo-102", api.EffortExecutando, api.EffortAguardandoAprovacao)
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop})
	row, _ := m.Get(ctx, s.ID)
	if row.Status != api.StatusPrecisaVoce {
		t.Fatalf("depois do Stop: %q", row.Status)
	}
	motivo := ""
	for len(evs) > 0 {
		if e := <-evs; e.Type == api.EventSessionStatus {
			if d := e.Data.(api.SessionStatusData); d.Status == api.StatusPrecisaVoce {
				motivo = d.StoppedDetail
			}
		}
	}
	if !strings.Contains(motivo, "aprovação do esforço fluxo-102") {
		t.Errorf("motivo = %q", motivo)
	}
	// reinício do processo (ProcessStarted zera a máquina): o banco mantém o precisa_voce
	m.Apply(ctx, s.ID, status.Event{Kind: status.ProcessStarted})
	if got := statusOf(m, s.ID); got != api.StatusPrecisaVoce {
		t.Fatalf("depois do reinício: %q", got)
	}
}
