package session

import (
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 128: mãe aparecia "parada" com a filha rodando preflight em segundo plano. Filha parada por tarefa de fundo
// (viva) é trabalho em andamento e conta em children_active; parada comum, precisa_voce e encerrada não.
func TestChildrenActiveContaFilhaEmSegundoPlano(t *testing.T) {
	t.Parallel()
	mae := "mae"
	fim := "2026-12-01T12:00:00Z"
	casos := []struct {
		nome  string
		filha store.Session
		quer  int
	}{
		{"ativa conta", store.Session{Status: api.StatusAtiva}, 1},
		{"parada em segundo plano conta", store.Session{Status: api.StatusParada, StoppedReason: StopBackground}, 1},
		{"parada fim do turno não conta", store.Session{Status: api.StatusParada, StoppedReason: "fim_do_turno"}, 0},
		{"precisa_voce não conta", store.Session{Status: api.StatusPrecisaVoce}, 0},
		{"encerrada não conta", store.Session{Status: api.StatusEncerrada, EndedAt: &fim}, 0},
		{"parada em segundo plano mas encerrada não conta", store.Session{Status: api.StatusParada, StoppedReason: StopBackground, EndedAt: &fim}, 0},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			c.filha.ParentID = &mae
			if got := childrenActive([]store.Session{c.filha})[mae]; got != c.quer {
				t.Fatalf("childrenActive = %d, quero %d", got, c.quer)
			}
		})
	}
}
