package push

import "testing"

// Plano 175: o clique do aviso abre a sessão (não a aba Fila, que saiu); id estranho nunca vira URL.
func TestUrlDaSessao(t *testing.T) {
	casos := []struct{ id, quer string }{
		{"01a23867-aaaa-7bbb-8ccc-0123456789ab", "/#sessao=01a23867-aaaa-7bbb-8ccc-0123456789ab"},
		{"", "/"},
		{"x\"><script>", "/"},
		{"ABC", "/"},
	}
	for _, c := range casos {
		if got := urlDaSessao(c.id); got != c.quer {
			t.Errorf("urlDaSessao(%q) = %q, quer %q", c.id, got, c.quer)
		}
	}
}
