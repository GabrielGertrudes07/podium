package session

import (
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Verde falso: mãe parada com filha parada há horas aparecia "acompanhando N" (verde). Filha parada além do limite de
// estagnação, sem concluir e sem tarefa de fundo, deixa de contar como viva para o "acompanhando".
func TestChildrenAliveIgnoraFilhaEstagnada(t *testing.T) {
	t.Parallel()
	agora := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	limite := 30 * time.Minute
	mae := "mae"
	filha := func(status string, parouHa time.Duration, concluida bool, motivo string) store.Session {
		s := store.Session{ParentID: &mae, Status: status, Concluded: concluida, StoppedReason: motivo}
		if status == api.StatusParada {
			s.StoppedAt = agora.Add(-parouHa).Format(time.RFC3339)
		}
		return s
	}
	casos := []struct {
		nome  string
		filha store.Session
		quer  int
	}{
		{"ativa conta", filha(api.StatusAtiva, 0, false, ""), 1},
		{"parada há pouco conta", filha(api.StatusParada, 2*time.Minute, false, ""), 1},
		{"parada há horas não conta", filha(api.StatusParada, 5*time.Hour, false, ""), 0},
		{"parada há horas mas concluída conta (está encerrando)", filha(api.StatusParada, 5*time.Hour, true, ""), 1},
		{"parada há horas em segundo plano conta", filha(api.StatusParada, 5*time.Hour, false, StopBackground), 1},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := childrenAlive([]store.Session{c.filha}, agora, limite)[mae]; got != c.quer {
				t.Fatalf("childrenAlive = %d, quero %d", got, c.quer)
			}
		})
	}
}
