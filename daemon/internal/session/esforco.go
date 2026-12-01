package session

import (
	"context"
	"crypto/sha1"
	"encoding/hex"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Ciclo (plano 59B) é o que o Manager precisa do ciclo do esforço ao criar uma sessão com papel.
type Ciclo interface {
	// Preparar valida papel/estado e preenche os padrões (modelo, effort, orçamento, título, enxuta) em req.
	// Devolve nil quando a sessão não é do ciclo.
	Preparar(ctx context.Context, req *api.CreateSessionRequest) (*ciclo.Vinculo, error)
	// Vincular registra a sessão no esforço (antes de ela subir).
	Vincular(ctx context.Context, sessionID string, v ciclo.Vinculo) error
}

// AvisarEsforco grava um child_effort para a mãe e a acorda com uma linha curta (texto do daemon). O esforço é a "filha" do aviso:
// o ChildID é "esf:<slug>", então a debounce junta vários passos do mesmo esforço numa entrada só. A chave de repetição inclui o
// texto: o mesmo aviso repetido não duplica, passos diferentes do mesmo estado sim.
func (m *Manager) AvisarEsforco(ctx context.Context, mae string, ev api.ChildEffort, titulo string) {
	now := store.Now()
	ce := api.ChildEvent{Kind: store.ChildEffort, ChildID: "esf:" + ev.Esforco, Title: titulo, Effort: &ev, At: now}
	h := sha1.Sum([]byte(ev.Estado + "\n" + ev.Texto))
	if evID, novo := m.gravarAviso(ctx, mae, ce, "effort:"+ev.Esforco+":"+hex.EncodeToString(h[:6])); novo {
		m.enfileirarAviso(ctx, mae, evID, ce, false)
	}
}
