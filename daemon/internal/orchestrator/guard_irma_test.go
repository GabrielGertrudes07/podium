package orchestrator

import (
	"context"
	"testing"
	"time"
)

type irmasFake struct{ paiDeFilha }

func (irmasFake) IsSiblingOf(_ context.Context, owner, id string) (bool, error) {
	return owner == "orq" && id == "irma", nil // "filha" é da própria árvore; "outrapasta" não é da mesma pasta
}

// Plano 07, K: ler_irma só alcança executora viva de outra orquestradora da mesma pasta, e só leitura.
func TestGuardLerIrma(t *testing.T) {
	sc := NewScopes(time.Hour)
	orq := sc.Issue("orq")
	filha := sc.IssueFilha("filha")
	h := Guard("mestre", sc, irmasFake{}, okHandler())
	casos := []struct {
		nome, tok, method, path string
		quer                    int
	}{
		{"irmã da mesma pasta", orq, "GET", "/v1/sessions/irma/sibling", 200},
		{"outra pasta", orq, "GET", "/v1/sessions/outrapasta/sibling", 403},
		{"a própria árvore (use ler)", orq, "GET", "/v1/sessions/filha/sibling", 403},
		{"não envia à irmã", orq, "POST", "/v1/sessions/irma/input", 404},
		{"não encerra a irmã", orq, "DELETE", "/v1/sessions/irma", 404},
		{"não lê a saída bruta da irmã", orq, "GET", "/v1/sessions/irma/output", 404},
		{"executora não usa", filha, "GET", "/v1/sessions/irma/sibling", 403},
	}
	for _, c := range casos {
		if got := chamada(t, h, c.tok, c.method, c.path); got != c.quer {
			t.Errorf("%s: %s %s = %d, quer %d", c.nome, c.method, c.path, got, c.quer)
		}
	}
}
