package session

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

func TestAutoResumeRotasExigemTokenEGravamAChave(t *testing.T) {
	t.Parallel()
	m, _, _ := mgrAuto(t)
	mux := http.NewServeMux()
	RegisterAutoResumeRoutes(mux, m)
	h := api.RequireToken("tok", mux)
	do := func(method, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/v1/auto-resume", strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := do("PUT", `{"ligado":false}`, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("PUT sem token: %d, quer 401", w.Code)
	}
	if !m.RetomadaAutomatica(context.Background()) {
		t.Fatal("pedido sem token desligou a chave")
	}
	if w := do("GET", "", "tok"); w.Code != 200 || !strings.Contains(w.Body.String(), `"ligado":true`) {
		t.Fatalf("GET padrão: %d %s", w.Code, w.Body.String())
	}
	if w := do("PUT", `{}`, "tok"); w.Code != http.StatusBadRequest {
		t.Errorf("PUT sem ligado: %d, quer 400", w.Code)
	}
	if w := do("PUT", `{"ligado":false,"x":1}`, "tok"); w.Code != http.StatusBadRequest {
		t.Errorf("PUT com campo desconhecido: %d, quer 400", w.Code)
	}
	if w := do("PUT", `{"ligado":false}`, "tok"); w.Code != 200 || !strings.Contains(w.Body.String(), `"ligado":false`) {
		t.Fatalf("PUT desliga: %d %s", w.Code, w.Body.String())
	}
	if m.RetomadaAutomatica(context.Background()) {
		t.Error("a chave devia estar desligada no banco")
	}
	if w := do("GET", "", "tok"); !strings.Contains(w.Body.String(), `"ligado":false`) {
		t.Errorf("GET depois de desligar: %s", w.Body.String())
	}
}
