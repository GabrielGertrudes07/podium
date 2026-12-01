package ciclo

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 94, item D: a caixa de pedidos do dono (o lado do ciclo: guardar, não duplicar, recusar fora de hora).

func TestDeixarPedidoGuardaPendenteEArmaAEntrega(t *testing.T) {
	e := novoEnv(t)
	var armou []string
	e.svc.opt.AvisarPedido = func(_ context.Context, mae string) { armou = append(armou, mae) }
	ef := e.executando(plano(1, "baixo", 1))
	p, err := e.svc.DeixarPedido(context.Background(), ef.ID, api.EffortPedidoRequest{Text: "  priorize o plano 2\x00 ", ClientID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Estado != "pendente" || p.Texto != "priorize o plano 2" || p.EntregueEm != "" || p.CriadoEm == "" {
		t.Errorf("pedido = %+v", p)
	}
	if len(armou) != 1 || armou[0] != e.mae {
		t.Errorf("devia armar a entrega à mãe vigente: %v", armou)
	}
	// o mesmo client_id repetido (reenvio do app) não duplica nem arma de novo
	again, err := e.svc.DeixarPedido(context.Background(), ef.ID, api.EffortPedidoRequest{Text: "outro texto", ClientID: "c1"})
	if err != nil || again.ID != p.ID || len(armou) != 1 {
		t.Errorf("duplicou: %+v %v armou=%v", again, err, armou)
	}
	lista, _ := e.svc.PedidosDoEsforco(context.Background(), ef.ID)
	if len(lista) != 1 {
		t.Errorf("a caixa devia ter 1 pedido, tem %d", len(lista))
	}
	// sem client_id cada envio é um pedido
	e.svc.DeixarPedido(context.Background(), ef.ID, api.EffortPedidoRequest{Text: "a"})
	e.svc.DeixarPedido(context.Background(), ef.ID, api.EffortPedidoRequest{Text: "a"})
	if lista, _ = e.svc.PedidosDoEsforco(context.Background(), ef.ID); len(lista) != 3 {
		t.Errorf("sem client_id são pedidos distintos: %d", len(lista))
	}
	// aparece no esforço completo, com o estado
	got, _ := e.svc.GetCompleto(context.Background(), ef.ID)
	if len(got.Pedidos) != 3 || got.Pedidos[0].Estado != "pendente" {
		t.Errorf("esforço sem a caixa: %+v", got.Pedidos)
	}
}

func TestDeixarPedidoRecusaVazioGrandeEEsforcoEncerrado(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 1))
	ctx := context.Background()
	for nome, req := range map[string]api.EffortPedidoRequest{
		"vazio":        {Text: "  \n "},
		"grande":       {Text: strings.Repeat("a", maxPedidoBytes+1)},
		"client longo": {Text: "x", ClientID: strings.Repeat("c", 101)},
	} {
		if _, err := e.svc.DeixarPedido(ctx, ef.ID, req); err == nil {
			t.Errorf("%s: devia recusar", nome)
		}
	}
	if _, err := e.svc.DeixarPedido(ctx, "nao-existe", api.EffortPedidoRequest{Text: "x"}); err == nil {
		t.Error("esforço inexistente devia recusar")
	}
	if _, err := e.st.DB().ExecContext(ctx, `UPDATE effort SET state = ? WHERE id = ?`, api.EffortConcluido, ef.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.DeixarPedido(ctx, ef.ID, api.EffortPedidoRequest{Text: "tarde demais"}); err == nil {
		t.Error("esforço concluído não aceita pedido")
	}
}

func TestPedidosHTTP(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 1))
	mux := http.NewServeMux()
	escopo := ""
	RegisterRoutes(mux, e.svc, func(context.Context) string { return escopo })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	post := func(corpo string) *http.Response {
		r, err := http.Post(srv.URL+"/v1/efforts/"+ef.ID+"/requests", "application/json", bytes.NewBufferString(corpo))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.Body.Close() })
		return r
	}
	if r := post(`{"text":"olá","client_id":"k"}`); r.StatusCode != http.StatusCreated {
		t.Errorf("POST = %d", r.StatusCode)
	}
	if r := post(`{"text":""}`); r.StatusCode != http.StatusBadRequest {
		t.Errorf("POST vazio = %d", r.StatusCode)
	}
	r, err := http.Get(srv.URL + "/v1/efforts/" + ef.ID + "/requests")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var l api.EffortPedidoList
	if err := json.NewDecoder(r.Body).Decode(&l); err != nil || len(l.Requests) != 1 || l.Requests[0].Texto != "olá" {
		t.Errorf("GET = %v %+v", err, l)
	}
	escopo = e.mae // token de escopo de sessão não mexe na caixa do dono
	if r := post(`{"text":"x"}`); r.StatusCode != http.StatusForbidden {
		t.Errorf("token de escopo = %d, quer 403", r.StatusCode)
	}
}
