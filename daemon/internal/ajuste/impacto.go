package ajuste

import "github.com/GabrielGertrudes07/podium/daemon/internal/api"

// Mudanca é o que o cálculo de impacto enxerga de uma mudança (o plano D acrescenta o valor antes/depois e a classe de Aplica).
type Mudanca struct {
	Escopo, Chave string
}

func muds2(ms []mud) []Mudanca {
	out := make([]Mudanca, len(ms))
	for i, m := range ms {
		out[i] = Mudanca{Escopo: m.escopo, Chave: m.chave}
	}
	return out
}

// ImpactoDe devolve o impacto de um lote nas sessões vivas e nas funcionalidades. Plano A: o contrato (os três campos, sempre listas) e
// nenhum cálculo ainda; o plano D calcula as sessões afetadas por classe (desenho das Configurações) e o plano B as funcionalidades.
func ImpactoDe(_ []Mudanca) api.ConfigImpacto {
	return api.ConfigImpacto{Sessoes: []api.ConfigSessaoAfetada{}, Funcionalidades: []api.Funcionalidade{}, Avisos: []string{}}
}
