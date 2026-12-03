package pedidos

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

func chamar(t *testing.T, mux *http.ServeMux, metodo, caminho, corpo string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(metodo, caminho, strings.NewReader(corpo)))
	return w
}

// A lista é do dono (token mestre); a orquestradora só registra e vincula em nome da PRÓPRIA sessão.
func TestRotasDePedidosRespeitamOEscopo(t *testing.T) {
	e := novoEnv(t)
	escopo := ""
	mux := http.NewServeMux()
	RegisterRoutes(mux, e.svc, func(context.Context) string { return escopo })

	w := chamar(t, mux, "POST", "/v1/sessions/"+e.mae+"/pedidos", `{"texto":"um pedido"}`)
	var nov api.PedidoNovoResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &nov) != nil || nov.ID == 0 {
		t.Fatalf("registrar = %d %s", w.Code, w.Body)
	}
	if w := chamar(t, mux, "POST", "/v1/sessions/"+e.mae+"/pedidos", `{"texto":""}`); w.Code != 400 {
		t.Fatalf("texto vazio = %d, quer 400", w.Code)
	}
	if w := chamar(t, mux, "POST", "/v1/sessions/"+e.mae+"/pedidos/vincular", `{"pedidos":[999],"esforco":"podium","plano_n":1}`); w.Code != 400 {
		t.Fatalf("pedido inexistente = %d, quer 400", w.Code)
	}
	if w := chamar(t, mux, "POST", "/v1/sessions/"+e.mae+"/pedidos/vincular", `{"esforco":"nao-existe","plano_n":1}`); w.Code != 404 {
		t.Fatalf("esforço inexistente = %d, quer 404", w.Code)
	}
	w = chamar(t, mux, "GET", "/v1/pedidos", "")
	var l api.PedidosLista
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &l) != nil || l.Abertos != 1 || len(l.Pedidos) != 1 {
		t.Fatalf("lista do dono = %d %s", w.Code, w.Body)
	}
	if w := chamar(t, mux, "GET", "/v1/pedidos?desde=ontem", ""); w.Code != 400 {
		t.Fatalf("desde inválido = %d, quer 400", w.Code)
	}
	escopo = e.mae // token de escopo da orquestradora
	if w := chamar(t, mux, "GET", "/v1/pedidos", ""); w.Code != 403 {
		t.Fatalf("a orquestradora não lista os pedidos do dono: %d", w.Code)
	}
	escopo = "outra-sessao"
	if w := chamar(t, mux, "POST", "/v1/sessions/"+e.mae+"/pedidos", `{"texto":"alheio"}`); w.Code != 403 {
		t.Fatalf("registrar em nome de outra sessão = %d, quer 403", w.Code)
	}
}
