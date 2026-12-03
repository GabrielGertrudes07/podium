package accounts

import (
	"errors"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
)

func contasComNomes() map[string]Entry {
	return map[string]Entry{
		"conta-a": {Name: "Conta-A", Order: 0},
		"conta-b": {Name: "Conta B", Order: 1},
		"x1":      {Name: "Dupla", Order: 2},
		"x2":      {Name: "dupla", Order: 3},
		"codex":   {Name: "Codex", Provider: "openai", Order: 4},
	}
}

// Plano 258 (c): mover_conta com "Conta-A" (nome de exibição) dava "conta desconhecida"; só o id "conta-a" valia. O nome vale, sem
// distinção de maiúsculas, quando é de uma conta só; o id exato sempre ganha; nome repetido não escolhe nenhuma.
func TestResolverContaAceitaNomeUnicoSemDistinguirMaiusculas(t *testing.T) {
	s := &Service{Reg: NewMemory(contasComNomes())}
	casos := []struct{ entrada, quer string }{
		{"conta-a", "conta-a"},
		{"Conta-A", "conta-a"},
		{"CONTA-A", "conta-a"},
		{"  conta b ", "conta-b"},
		{"Conta-B", "conta-b"},
		{"Dupla", "Dupla"}, // dois nomes iguais: não escolhe
		{"zzz", "zzz"},
		{"", ""},
	}
	for _, c := range casos {
		if got := s.Resolver(c.entrada); got != c.quer {
			t.Errorf("Resolver(%q) = %q, quer %q", c.entrada, got, c.quer)
		}
	}
}

// O erro de conta desconhecida lista os ids válidos (para o agente acertar na próxima) e o de nome repetido diz quais ids têm o nome.
func TestCheckErroListaIdsValidos(t *testing.T) {
	s := &Service{Reg: NewMemory(contasComNomes())}
	casos := []struct {
		conta, agente string
		contem        []string
	}{
		{"zzz", "claude", []string{"conta desconhecida", `"zzz"`, "conta-a", "conta-b", "x1", "x2", "codex"}},
		{"Dupla", "claude", []string{`"Dupla"`, "x1", "x2", "use o id"}},
	}
	for _, c := range casos {
		err := s.Check(c.conta, c.agente)
		var inv *session.InvalidError
		if !errors.As(err, &inv) {
			t.Fatalf("Check(%q) = %v, quer InvalidError", c.conta, err)
		}
		for _, p := range c.contem {
			if !strings.Contains(err.Error(), p) {
				t.Errorf("Check(%q): %q não contém %q", c.conta, err.Error(), p)
			}
		}
	}
}
