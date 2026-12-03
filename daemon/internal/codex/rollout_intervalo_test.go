package codex

import (
	"testing"
	"time"
)

func TestProximoIntervalo(t *testing.T) {
	base := 250 * time.Millisecond
	casos := []struct {
		nome  string
		atual time.Duration
		mudou bool
		quer  time.Duration
	}{
		{"mudança volta à base", 2 * time.Second, true, base},
		{"parado dobra", base, false, 500 * time.Millisecond},
		{"dobra de novo", 500 * time.Millisecond, false, time.Second},
		{"teto de 2 s", time.Second, false, 2 * time.Second},
		{"fica no teto", 2 * time.Second, false, 2 * time.Second},
	}
	for _, c := range casos {
		if got := proximoIntervalo(c.atual, base, c.mudou); got != c.quer {
			t.Errorf("%s: got %v, quer %v", c.nome, got, c.quer)
		}
	}
}
