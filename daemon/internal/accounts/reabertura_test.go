package accounts

import (
	"context"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
)

type fetcherFixo struct{ u cost.QuotaUsage }

func (f fetcherFixo) Fetch(context.Context, string) (cost.QuotaUsage, error) { return f.u, nil }

// Plano 144: o horário de reabertura que o agendador da retomada usa. Expectativas escritas à mão.
func TestReaberturaEscolheOHorarioDaJanelaCheia(t *testing.T) {
	r5, r7 := t0.Add(2*time.Hour), t0.Add(48*time.Hour)
	casos := []struct {
		nome string
		u    cost.QuotaUsage
		quer time.Time
		ok   bool
	}{
		{"5h cheia, 7d folgada: reabre na de 5h", cost.QuotaUsage{FiveHour: cost.Janela{UsedPct: 100, ResetsAt: &r5}, SevenDay: cost.Janela{UsedPct: 40, ResetsAt: &r7}}, r5, true},
		{"7d cheia: só reabre na semanal, mesmo com a de 5h antes", cost.QuotaUsage{FiveHour: cost.Janela{UsedPct: 100, ResetsAt: &r5}, SevenDay: cost.Janela{UsedPct: 100, ResetsAt: &r7}}, r7, true},
		{"leitura atrasada (nenhuma cheia): cai na de 5h", cost.QuotaUsage{FiveHour: cost.Janela{UsedPct: 90, ResetsAt: &r5}, SevenDay: cost.Janela{UsedPct: 40, ResetsAt: &r7}}, r5, true},
		{"sem resets_at em nenhuma: horário desconhecido", cost.QuotaUsage{FiveHour: cost.Janela{UsedPct: 100}, SevenDay: cost.Janela{UsedPct: 40}}, time.Time{}, false},
	}
	for _, c := range casos {
		s, _ := newSvc(t, fetcherFixo{c.u}, map[string]Entry{"a": {Name: "A"}})
		got, ok := s.Reabertura(context.Background(), "a")
		if ok != c.ok || !got.Equal(c.quer) {
			t.Errorf("%s: Reabertura = %v %v, quer %v %v", c.nome, got, ok, c.quer, c.ok)
		}
	}
	s, _ := newSvc(t, fetcherFixo{}, map[string]Entry{"a": {Name: "A"}})
	if _, ok := s.Reabertura(context.Background(), "inexistente"); ok {
		t.Error("conta inexistente não tem horário")
	}
}
