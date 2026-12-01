package api

import "testing"

func TestPreencherPedidoVariaveisESemValor(t *testing.T) {
	s := Session{Title: "PLANO 07 - fluxo", Status: "ativa", Git: &GitState{PR: &GitPR{Number: 42}}}
	if g := PreencherPedido("revise {pr} do plano {plano} ({estado})", s); g != "revise #42 do plano 07 (ativa)" {
		t.Errorf("cheio = %q", g)
	}
	// sem PR e sem "plano" no título: as variáveis ficam visíveis
	g := PreencherPedido("{pr} / {plano} / {estado}", Session{Title: "outra", Status: "parada"})
	if g != "{pr} / {plano} / parada" {
		t.Errorf("sem valor = %q", g)
	}
}

func TestValidarPedidos(t *testing.T) {
	ok := PedidoSalvo{Atalho: "rev", Texto: "x"}
	casos := []struct {
		nome string
		ps   []PedidoSalvo
		erro bool
	}{
		{"ok", []PedidoSalvo{ok}, false},
		{"repetido sem caixa", []PedidoSalvo{ok, {Atalho: "REV", Texto: "y"}}, true},
		{"atalho com espaço", []PedidoSalvo{{Atalho: "a b", Texto: "x"}}, true},
		{"texto vazio", []PedidoSalvo{{Atalho: "a", Texto: " "}}, true},
	}
	for _, c := range casos {
		if (ValidarPedidos(c.ps) != "") != c.erro {
			t.Errorf("%s: %q", c.nome, ValidarPedidos(c.ps))
		}
	}
}
