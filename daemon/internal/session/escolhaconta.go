package session

import (
	"context"
	"fmt"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 259: a conta de uma executora/decisora nasce na conta da mãe, SALVO se a conta da mãe está no limite ou perto: aí vai para a
// conta mais livre do mesmo provedor (mesmo critério de accounts.Service.Livre: cota lida e boa, abaixo de 90%, fora as marcadas
// "não usar em automação"). Sem conta livre, ou com a cota da mãe sem leitura, fica na da mãe (o que valia antes).

// FolgaContaMaeMax é o uso (%) a partir do qual a conta da mãe conta como "no limite ou perto". É o mesmo corte de accounts.folgaMax
// (90): o teste de escolhaconta_test.go prende os dois valores.
const FolgaContaMaeMax = 90

// ContasLidas devolve as contas com a leitura de cota atual (accounts.Service.List).
type ContasLidas func(ctx context.Context) []api.Account

// EscolherContaFilha devolve a conta da filha e o porquê (texto para o evento de criação). livre é o gancho ContaLivre do daemon
// (accounts.Service.Livre). agente é o agente pedido para a filha ("" = claude). Nunca devolve conta vazia quando mae não é vazia.
func EscolherContaFilha(ctx context.Context, mae, agente string, contas []api.Account, livre ContaLivre) (conta, motivo string) {
	var m *api.Account
	for i := range contas {
		if contas[i].ID == mae {
			m = &contas[i]
			break
		}
	}
	if m == nil {
		return mae, "conta da mãe (não achei a conta nas leituras de cota)"
	}
	if m.Provider != provedorDoAgente(agente) {
		return mae, "conta da mãe (o agente da filha é de outro provedor)"
	}
	if m.Quota != api.QuotaOK {
		return mae, "conta da mãe (leitura de cota indisponível)"
	}
	uso := max(m.Window5h.UsedPct, m.Window7d.UsedPct)
	if uso < FolgaContaMaeMax {
		return mae, "conta da mãe (com folga)"
	}
	if livre == nil {
		return mae, fmt.Sprintf("conta da mãe (%s em %.0f%%, mas não há como escolher outra)", m.Name, uso)
	}
	id, nome, ok := livre(ctx, m.Provider, mae)
	if !ok {
		return mae, fmt.Sprintf("conta da mãe (%s em %.0f%%, mas nenhuma outra conta %s está livre)", m.Name, uso, m.Provider)
	}
	return id, fmt.Sprintf("a conta da mãe (%s) está em %.0f%% da cota; escolhida a conta mais livre (%s)", m.Name, uso, nome)
}

type ctxMotivoConta struct{}

// ComMotivoConta leva ao Manager o porquê da conta escolhida para a filha (vai no contexto, como ComWorktreeAuto: não é forjável pelo
// cliente nem entra no hash da Idempotency-Key). O Manager o grava no evento "created".
func ComMotivoConta(ctx context.Context, motivo string) context.Context {
	return context.WithValue(ctx, ctxMotivoConta{}, motivo)
}

func motivoConta(ctx context.Context) string { v, _ := ctx.Value(ctxMotivoConta{}).(string); return v }
