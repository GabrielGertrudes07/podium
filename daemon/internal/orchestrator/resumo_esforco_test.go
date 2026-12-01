package orchestrator

import (
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 94, itens B–D no que a orquestradora lê: estado_esforco traz o resumo vivo, a verificação e a caixa de pedidos.
func TestFormatarEsforcoTrazResumoVerificacaoEPedidos(t *testing.T) {
	ef := api.Effort{Slug: "demo", Title: "Demo", State: api.EffortExecutando, Version: 1,
		Resumo: &api.EffortResumo{
			Planos: []api.ResumoPlano{
				{N: 1, Title: "base", Status: "concluido", Branch: "podium/plano-1", PR: "#77", Proximo: "conferir o PR e entregar à integradora",
					Verificacao: &api.VerificacaoPronto{Status: api.VerificacaoFalhou, Resumo: "1 falhou", Itens: []api.VerificacaoItem{
						{Tipo: "cmd", Alvo: "go test ./...", Status: api.VerificacaoFalhou, Saida: "FAIL x"},
						{Tipo: "arquivo", Alvo: "a.md", Status: api.VerificacaoPassou},
					}}},
				{N: 2, Title: "api", Status: "pendente", Proximo: "esperar o(s) plano(s) 1"},
			},
			Decisoes: []api.ResumoDecisao{{Origem: "coordenacao", At: "2026-11-29", Texto: "Dono: sem fila"}},
		},
		Pedidos: []api.EffortPedido{{ID: 4, Texto: "priorize o 2", Estado: "pendente", CriadoEm: "2026-11-30T10:00:00Z"},
			{ID: 3, Texto: "ok", Estado: "entregue", CriadoEm: "2026-11-30T09:00:00Z"}},
	}
	var b strings.Builder
	FormatarEsforco(&b, ef)
	out := b.String()
	for _, quer := range []string{"RESUMO VIVO", `plano 1 "base": concluido, branch "podium/plano-1", PR "#77", pronto quando: falhou (1 falhou) → próximo: conferir o PR`,
		`falhou: cmd "go test ./...": "FAIL x"`, `plano 2 "api": pendente → próximo: esperar o(s) plano(s) 1`,
		`decisão do dono (coordenacao 2026-11-29): "Dono: sem fila"`, "pedido do dono #4 (pendente", "pedido do dono #3 (entregue"} {
		if !strings.Contains(out, quer) {
			t.Errorf("saída sem %q:\n%s", quer, out)
		}
	}
	if strings.Contains(out, "falhou: arquivo") {
		t.Errorf("só os itens que falharam entram na lista de falhas:\n%s", out)
	}
	// esforço sem resumo (daemon antigo): a leitura continua igual, sem seção nova
	b.Reset()
	FormatarEsforco(&b, api.Effort{Slug: "x", Title: "X", State: api.EffortExecutando})
	if strings.Contains(b.String(), "RESUMO VIVO") || strings.Contains(b.String(), "pedido do dono") {
		t.Errorf("sem resumo não devia ter a seção: %s", b.String())
	}
}
