package cost

import (
	"context"
	"testing"
)

// Plano 16, item G: a soma "orquestradora + executoras" é só do cartão. O Dashboard soma cada mensagem uma vez:
// mãe e filha ligadas por parent_id não podem inflar o total geral nem as linhas por sessão ou por modelo.
func TestDashboardNaoContaOrquestradoraEExecutoraDuasVezes(t *testing.T) {
	svc := cenario(t) // S-orq (0,021 na janela) e filha S-exe (0,014); total real 0,035
	sum, err := svc.Summary(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	var porSessao, porModelo float64
	for _, r := range sum.BySession {
		porSessao += r.CostUSD
	}
	for _, r := range sum.ByModel {
		porModelo += r.CostUSD
	}
	if !near(porSessao, 0.035) || !near(porModelo, 0.035) {
		t.Errorf("soma por sessão = %v, por modelo = %v; queria 0,035 nos dois (sem dupla contagem)", porSessao, porModelo)
	}
	if !near(row(t, sum.BySession, "S-orq").CostUSD, 0.021) {
		t.Errorf("a linha da orquestradora no Dashboard deve ser só a dela: %+v", row(t, sum.BySession, "S-orq"))
	}
	if !near(sum.Totals.Last7dUSD, 0.035) {
		t.Errorf("7d = %v, queria 0,035", sum.Totals.Last7dUSD)
	}
}
