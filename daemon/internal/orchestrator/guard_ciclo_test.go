package orchestrator

import (
	"context"
	"testing"
	"time"
)

type paiDeFilha struct{}

func (paiDeFilha) IsChildOf(_ context.Context, parent, child string) (bool, error) {
	return parent == "orq" && child == "filha", nil
}

// Plano 59B: as rotas do ciclo do esforço e as do orçamento/rotação das filhas no token de escopo.
func TestGuardRotasDoCicloEDoOrcamento(t *testing.T) {
	sc := NewScopes(time.Hour)
	orq := sc.Issue("orq")
	filha := sc.IssueFilha("filha")
	h := Guard("mestre", sc, paiDeFilha{}, okHandler())
	casos := []struct {
		nome, tok, method, path string
		quer                    int
	}{
		// esforços da orquestradora
		{"orquestradora lista os esforços dela", orq, "GET", "/v1/sessions/orq/efforts", 200},
		{"orquestradora lê um esforço dela", orq, "GET", "/v1/sessions/orq/efforts/demo", 200},
		{"orquestradora pede aprovação", orq, "POST", "/v1/sessions/orq/efforts/demo/request-approval", 200},
		{"orquestradora conclui", orq, "POST", "/v1/sessions/orq/efforts/demo/conclude", 200},
		{"orquestradora abre decisora do pedido novo", orq, "POST", "/v1/sessions/orq/efforts/demo/new-request", 200},
		{"orquestradora não abre decisora em nome de outra", orq, "POST", "/v1/sessions/outra/efforts/demo/new-request", 403},
		{"executora não abre decisora do pedido novo", filha, "POST", "/v1/sessions/filha/efforts/demo/new-request", 403},
		{"orquestradora não lê esforço de outra", orq, "GET", "/v1/sessions/outra/efforts", 403},
		{"orquestradora não aprova (só o dono)", orq, "POST", "/v1/efforts/e1/approve", 403},
		{"orquestradora não ajusta (só o dono)", orq, "POST", "/v1/efforts/e1/adjust", 403},
		{"orquestradora não recusa (só o dono)", orq, "POST", "/v1/efforts/e1/reject", 403},
		{"orquestradora não lê a lista geral", orq, "GET", "/v1/efforts", 403},
		{"mestre aprova", "mestre", "POST", "/v1/efforts/e1/approve", 200},
		{"executora não pede aprovação", filha, "POST", "/v1/sessions/filha/efforts/demo/request-approval", 403},
		{"executora não lê os esforços", filha, "GET", "/v1/sessions/filha/efforts", 403},
		// entrega da planejadora/cortadora (token limitado, só em nome próprio)
		{"planejadora lê o esforço dela", filha, "GET", "/v1/sessions/filha/effort", 200},
		{"planejadora entrega", filha, "POST", "/v1/sessions/filha/effort/deliver", 200},
		{"planejadora não entrega em nome de outra", filha, "POST", "/v1/sessions/orq/effort/deliver", 403},
		// orçamento e rotação das filhas
		{"orquestradora lê o orçamento da filha", orq, "GET", "/v1/sessions/filha/budget", 200},
		{"orquestradora sobe o orçamento da filha", orq, "PUT", "/v1/sessions/filha/budget", 200},
		{"orquestradora lê a rotação da filha", orq, "GET", "/v1/sessions/filha/rotation", 200},
		{"orquestradora lê o próprio orçamento", orq, "GET", "/v1/sessions/orq/budget", 200},
		{"orquestradora não sobe o próprio orçamento", orq, "PUT", "/v1/sessions/orq/budget", 404},
		{"orquestradora não mexe no orçamento de quem não é filha", orq, "PUT", "/v1/sessions/alheia/budget", 404},
		{"orquestradora não lê a rotação de quem não é filha", orq, "GET", "/v1/sessions/alheia/rotation", 404},
		{"orquestradora não tira o orçamento", orq, "DELETE", "/v1/sessions/filha/budget", 403},
		{"executora não lê orçamento", filha, "GET", "/v1/sessions/filha/budget", 403},
		{"executora não sobe orçamento", filha, "PUT", "/v1/sessions/filha/budget", 403},
	}
	for _, c := range casos {
		if got := chamada(t, h, c.tok, c.method, c.path); got != c.quer {
			t.Errorf("%s: %s %s = %d, quer %d", c.nome, c.method, c.path, got, c.quer)
		}
	}
}
