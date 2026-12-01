package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

func TestPedidosSalvosGuardaEPreenche(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	if code, _, b := e.do("GET", "/v1/pedidos-salvos", ""); code != 200 || string(b) == "" {
		t.Fatalf("vazio: %d %s", code, b)
	}
	body := `{"pedidos":[{"atalho":"rev","texto":"olhe {pr} no estado {estado}"}]}`
	if code, _, b := e.do("PUT", "/v1/pedidos-salvos", body); code != 200 {
		t.Fatalf("PUT: %d %s", code, b)
	}
	code, _, b := e.do("GET", "/v1/pedidos-salvos?sessao="+s.ID, "")
	var got api.PedidosSalvos
	if code != 200 || json.Unmarshal(b, &got) != nil || len(got.Pedidos) != 1 {
		t.Fatalf("GET: %d %s", code, b)
	}
	if got.Pedidos[0].Preenchido == "" || got.Pedidos[0].Preenchido == got.Pedidos[0].Texto {
		t.Errorf("{estado} não foi preenchido: %q", got.Pedidos[0].Preenchido)
	}
	if want := "olhe {pr} no estado " + s.Status; got.Pedidos[0].Preenchido != want {
		t.Errorf("preenchido = %q, quer %q ({pr} sem PR fica visível)", got.Pedidos[0].Preenchido, want)
	}
	if code, _, _ := e.do("PUT", "/v1/pedidos-salvos", `{"pedidos":[{"atalho":"a b","texto":"x"}]}`); code != http.StatusBadRequest {
		t.Errorf("atalho inválido = %d", code)
	}
	if code, _, _ := e.do("GET", "/v1/pedidos-salvos?sessao=nao-existe", ""); code != http.StatusNotFound {
		t.Errorf("sessão inexistente = %d", code)
	}
}
