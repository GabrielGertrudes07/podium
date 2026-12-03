package accounts

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
)

// Plano 259: a conta da executora/decisora é a da mãe, salvo se ela está no limite. Aqui com o Service de verdade (List + Livre):
// a tabela prova o critério de folga e o "não usar em automação" de ponta a ponta.
func TestEscolherContaFilhaComServicoReal(t *testing.T) {
	casos := []struct {
		nome    string
		pct     map[string]float64
		erro    map[string]error
		contas  map[string]Entry
		mae     string
		agente  string
		quer    string
		motivoC string // trecho do porquê
	}{
		{"mãe livre fica", map[string]float64{"mae": 40, "b": 5}, nil,
			map[string]Entry{"mae": {Name: "Mãe"}, "b": {Name: "B", Order: 1}}, "mae", "claude", "mae", "com folga"},
		{"mãe cheia com outra livre: vai para a mais livre", map[string]float64{"mae": 95, "b": 30, "c": 10}, nil,
			map[string]Entry{"mae": {Name: "Mãe"}, "b": {Name: "B", Order: 1}, "c": {Name: "C", Order: 2}}, "mae", "claude", "c", "mais livre"},
		{"mãe exatamente em 90% já conta como perto", map[string]float64{"mae": 90, "b": 10}, nil,
			map[string]Entry{"mae": {Name: "Mãe"}, "b": {Name: "B", Order: 1}}, "mae", "claude", "b", "mais livre"},
		{"todas cheias: fica na da mãe", map[string]float64{"mae": 97, "b": 92, "c": 99}, nil,
			map[string]Entry{"mae": {Name: "Mãe"}, "b": {Name: "B", Order: 1}, "c": {Name: "C", Order: 2}}, "mae", "claude", "mae", "nenhuma outra"},
		{"cota da mãe indisponível: fica, mesmo havendo conta livre", map[string]float64{"b": 5}, map[string]error{"mae": errors.New("boom")},
			map[string]Entry{"mae": {Name: "Mãe"}, "b": {Name: "B", Order: 1}}, "mae", "claude", "mae", "indisponível"},
		{"só a livre está marcada 'não usar em automação': fica", map[string]float64{"mae": 96, "b": 5}, nil,
			map[string]Entry{"mae": {Name: "Mãe"}, "b": {Name: "B", Order: 1, NoAutomation: true}}, "mae", "claude", "mae", "nenhuma outra"},
		{"mãe marcada 'não usar em automação' e livre: fica (a marca vale só para quem recebe)", map[string]float64{"mae": 20, "b": 5}, nil,
			map[string]Entry{"mae": {Name: "Mãe", NoAutomation: true}, "b": {Name: "B", Order: 1}}, "mae", "claude", "mae", "com folga"},
		{"conta desconhecida: fica", map[string]float64{"b": 5}, nil,
			map[string]Entry{"b": {Name: "B"}}, "fantasma", "claude", "fantasma", "não achei"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := newFetcher()
			for k, v := range c.pct {
				f.pct[k] = v
			}
			for k, v := range c.erro {
				f.errs[k] = v
			}
			svc, _ := newSvc(t, f, c.contas)
			ctx := context.Background()
			got, motivo := session.EscolherContaFilha(ctx, c.mae, c.agente, svc.List(ctx), svc.Livre)
			if got != c.quer {
				t.Fatalf("conta = %q (%s), quer %q", got, motivo, c.quer)
			}
			if !strings.Contains(motivo, c.motivoC) {
				t.Fatalf("motivo = %q, quer trecho %q", motivo, c.motivoC)
			}
		})
	}
}

// Defeito nomeado: o corte da mãe (session.FolgaContaMaeMax) e o de Livre (folgaMax) andarem separados: a mãe "com folga" não pode ser
// uma conta que Livre recusaria, nem o contrário.
func TestFolgaDaMaeIgualAFolgaDeLivre(t *testing.T) {
	if session.FolgaContaMaeMax != folgaMax {
		t.Fatalf("session.FolgaContaMaeMax = %d, accounts.folgaMax = %d: precisam ser o mesmo corte", session.FolgaContaMaeMax, folgaMax)
	}
}

// Provedor diferente: a filha Codex de uma mãe Claude não troca para conta Claude por engano.
func TestEscolherContaFilhaAgenteDeOutroProvedorFicaNaDaMae(t *testing.T) {
	f := newFetcher()
	f.pct["mae"], f.pct["b"] = 99, 5
	svc, _ := newSvc(t, f, map[string]Entry{"mae": {Name: "Mãe"}, "b": {Name: "B", Order: 1}})
	ctx := context.Background()
	got, motivo := session.EscolherContaFilha(ctx, "mae", api.AgentCodex, svc.List(ctx), svc.Livre)
	if got != "mae" || !strings.Contains(motivo, "outro provedor") {
		t.Fatalf("conta = %q (%s)", got, motivo)
	}
}
