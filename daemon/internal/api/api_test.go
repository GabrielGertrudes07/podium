package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthz(t *testing.T) {
	rec := httptest.NewRecorder()
	NewHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, esperado 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("corpo inesperado: %s", rec.Body.String())
	}
}

// Defeito nomeado: daemon exposto em todas as interfaces (regra de segurança do STACK.md).
func TestValidateBind(t *testing.T) {
	casos := []struct {
		addr string
		ok   bool
	}{
		{"127.0.0.1:7420", true},
		{"100.64.0.5:7420", true},
		{"0.0.0.0:7420", false},
		{"[::]:7420", false},
		{":7420", false},
		{"localhost:7420", false},
		{"semporta", false},
	}
	for _, c := range casos {
		err := ValidateBind(c.addr)
		if (err == nil) != c.ok {
			t.Errorf("ValidateBind(%q) erro=%v, esperado ok=%v", c.addr, err, c.ok)
		}
	}
}
