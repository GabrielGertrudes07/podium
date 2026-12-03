package pedidos

import (
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Tabela escrita à mão: cada linha é um defeito nomeado (ex.: "mergeado sem a versão nova" não pode virar "no seu app").
func TestEstadoDoPedido(t *testing.T) {
	casos := []struct {
		nome   string
		planos []PlanoEstado
		quer   string
	}{
		{"sem plano ligado", nil, api.PedidoAnotado},
		{"plano sem PR", []PlanoEstado{{}}, api.PedidoEmPlano},
		{"PR informado pela executora, gh ainda não confirmou", []PlanoEstado{{PRURL: "https://x/pull/1"}}, api.PedidoPRAberto},
		{"PR aberto confirmado", []PlanoEstado{{PRURL: "u", PREstado: "aberto"}}, api.PedidoPRAberto},
		{"PR fechado sem merge volta a em_plano", []PlanoEstado{{PRURL: "u", PREstado: "fechado"}}, api.PedidoEmPlano},
		{"mergeado mas a versão rodando não tem o commit", []PlanoEstado{{PRURL: "u", PREstado: "mergeado", NoApp: false}}, api.PedidoMergeado},
		{"mergeado e a versão rodando tem o commit", []PlanoEstado{{PRURL: "u", PREstado: "mergeado", NoApp: true}}, api.PedidoNoApp},
		{"NoApp sem PR mergeado não conta", []PlanoEstado{{PREstado: "aberto", NoApp: true}}, api.PedidoPRAberto},
		{"dois planos: vale o mais atrasado", []PlanoEstado{{PREstado: "mergeado", NoApp: true, PRURL: "a"}, {PREstado: "aberto", PRURL: "b"}}, api.PedidoPRAberto},
		{"dois planos, um sem PR", []PlanoEstado{{PREstado: "mergeado", NoApp: true, PRURL: "a"}, {}}, api.PedidoEmPlano},
		{"dois planos no app", []PlanoEstado{{PREstado: "mergeado", NoApp: true, PRURL: "a"}, {PREstado: "mergeado", NoApp: true, PRURL: "b"}}, api.PedidoNoApp},
		{"um mergeado fora do app e outro no app", []PlanoEstado{{PREstado: "mergeado", PRURL: "a"}, {PREstado: "mergeado", NoApp: true, PRURL: "b"}}, api.PedidoMergeado},
	}
	for _, c := range casos {
		if got := EstadoDoPedido(c.planos); got != c.quer {
			t.Errorf("%s: estado = %q, quer %q", c.nome, got, c.quer)
		}
	}
}
