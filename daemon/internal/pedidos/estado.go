// Package pedidos (plano 178) é a lista de pedidos do dono: o que ele pediu, nas palavras dele, e até onde cada um chegou. O estado é
// calculado pelo daemon sem LLM, a partir do plano ligado ao pedido, do PR dele e da versão que está rodando.
package pedidos

import "github.com/GabrielGertrudes07/podium/daemon/internal/api"

// PlanoEstado é o que se sabe de um plano ligado a um pedido.
type PlanoEstado struct {
	PRURL    string // PR informado pela executora ou confirmado pelo gh ("" = nenhum)
	PREstado string // aberto | mergeado | fechado quando o gh confirmou; "" = não confirmado
	NoApp    bool   // o PR está mergeado e a versão rodando contém o commit do merge
}

var ordem = map[string]int{api.PedidoAnotado: 0, api.PedidoEmPlano: 1, api.PedidoPRAberto: 2, api.PedidoMergeado: 3, api.PedidoNoApp: 4}

// EstadoDoPlano diz até onde o plano chegou: sem PR (ou com PR fechado sem merge) = em_plano; PR aberto, ou informado e ainda não
// confirmado = pr_aberto; mergeado = mergeado; mergeado e contido na versão rodando = no_app.
func EstadoDoPlano(p PlanoEstado) string {
	switch {
	case p.PREstado == "mergeado" && p.NoApp:
		return api.PedidoNoApp
	case p.PREstado == "mergeado":
		return api.PedidoMergeado
	case p.PREstado == "aberto", p.PREstado == "" && p.PRURL != "":
		return api.PedidoPRAberto
	}
	return api.PedidoEmPlano
}

// EstadoDoPedido: sem plano ligado = anotado; com planos, o estado do MAIS atrasado (o pedido só chega ao app quando todos chegam).
func EstadoDoPedido(planos []PlanoEstado) string {
	if len(planos) == 0 {
		return api.PedidoAnotado
	}
	menor := api.PedidoNoApp
	for _, p := range planos {
		if e := EstadoDoPlano(p); ordem[e] < ordem[menor] {
			menor = e
		}
	}
	return menor
}
