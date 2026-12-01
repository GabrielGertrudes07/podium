package remoto

import (
	"net/http/httptest"
	"testing"
)

// A rota de ação do push é pública na borda só nesta forma exata (POST /v1/queue/{id}/push-action); o resto da fila segue com token.
func TestEhAcaoPushSoNaFormaExata(t *testing.T) {
	casos := []struct {
		m, p string
		quer bool
	}{
		{"POST", "/v1/queue/q1/push-action", true},
		{"GET", "/v1/queue/q1/push-action", false},
		{"POST", "/v1/queue/q1/decide", false},
		{"POST", "/v1/queue//push-action", false},
		{"POST", "/v1/queue/a/b/push-action", false},
		{"POST", "/v1/queue/push-action", false},
		{"POST", "/v1/sessions/q1/push-action", false},
	}
	for _, c := range casos {
		if got := ehAcaoPush(httptest.NewRequest(c.m, c.p, nil)); got != c.quer {
			t.Errorf("%s %s = %v, quer %v", c.m, c.p, got, c.quer)
		}
	}
}
