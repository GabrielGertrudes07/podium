package fake

import (
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// O fake responde como o daemon real em POST /v1/queue/requests e GET /v1/queue/{id}.
func TestFakePedidoDaOrquestradora(t *testing.T) {
	ts, _ := newTestServer(t)
	pedir := func(body api.QueuePedidoRequest) resp {
		return call(t, ts, "POST", "/v1/queue/requests", testToken, body, nil)
	}
	r := pedir(api.QueuePedidoRequest{SessionID: IDOrqA, Text: "posso abrir mais executoras?"})
	if r.status != 201 {
		t.Fatalf("criar = %d %s", r.status, r.body)
	}
	o := obj(t, r)
	if o["kind"] != api.QueuePedidoOrquestradora || o["status"] != api.QueuePendente || o["risk"] != api.RiscoBaixo {
		t.Errorf("item = %v", o)
	}
	id, _ := o["id"].(string)
	if r := pedir(api.QueuePedidoRequest{SessionID: IDOrqA, Text: "posso abrir mais executoras?"}); r.status != 200 {
		t.Errorf("repetir = %d, quer 200", r.status)
	}
	if r := call(t, ts, "GET", "/v1/queue/"+id, testToken, nil, nil); r.status != 200 {
		t.Errorf("GET item = %d", r.status)
	}
	if r := call(t, ts, "GET", "/v1/queue/nao-existe", testToken, nil, nil); r.status != 404 {
		t.Errorf("GET inexistente = %d", r.status)
	}
	for nome, b := range map[string]api.QueuePedidoRequest{
		"sem texto": {SessionID: IDOrqA}, "sem sessão": {Text: "x"},
	} {
		if r := pedir(b); r.status != 400 {
			t.Errorf("%s = %d, quer 400", nome, r.status)
		}
	}
	if r := pedir(api.QueuePedidoRequest{SessionID: "nao-existe", Text: "x"}); r.status != 404 {
		t.Errorf("sessão inexistente = %d, quer 404", r.status)
	}
	// aprovar não muda a sessão para orquestradora nem executa nada
	if r := call(t, ts, "POST", "/v1/queue/"+id+"/decide", testToken, api.DecideRequest{Decision: api.DecisaoAprovar}, nil); r.status != 200 {
		t.Errorf("decidir = %d %s", r.status, r.body)
	}
}
