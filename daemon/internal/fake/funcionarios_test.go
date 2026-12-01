package fake

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 65: o fake serve todas as rotas de funcionários (o mesmo núcleo do daemon, em memória) e publica os eventos no WS.
func TestFakeFuncionariosTodasAsRotas(t *testing.T) {
	ts, f := newTestServer(t)
	ch := f.hub.subscribe()
	defer f.hub.unsubscribe(ch)
	pasta := t.TempDir()
	r := call(t, ts, "POST", "/v1/funcionarios", testToken, map[string]any{"nome": "Fake", "tipo": "script", "comando_coleta": "echo ok", "pasta": pasta, "prazo_s": 30}, nil)
	if r.status != 201 {
		t.Fatalf("criar: %d %s", r.status, r.body)
	}
	var fn api.Funcionario
	_ = json.Unmarshal(r.body, &fn)
	if r := call(t, ts, "GET", "/v1/funcionarios", testToken, nil, nil); r.status != 200 || !strings.Contains(string(r.body), fn.ID) {
		t.Errorf("lista: %d %s", r.status, r.body)
	}
	if r := call(t, ts, "GET", "/v1/funcionarios/"+fn.ID, testToken, nil, nil); r.status != 200 {
		t.Errorf("detalhe: %d %s", r.status, r.body)
	}
	if r := call(t, ts, "PATCH", "/v1/funcionarios/"+fn.ID, testToken, map[string]any{"papel": "p"}, nil); r.status != 200 || obj(t, r)["versao"] != float64(2) {
		t.Errorf("editar: %d %s", r.status, r.body)
	}
	if r := call(t, ts, "POST", "/v1/funcionarios/"+fn.ID+"/estado", testToken, map[string]string{"estado": "ativo"}, nil); r.status != 200 {
		t.Fatalf("ativar: %d %s", r.status, r.body)
	}
	r = call(t, ts, "POST", "/v1/funcionarios/"+fn.ID+"/executar", testToken, nil, map[string]string{"Idempotency-Key": "k1"})
	if r.status != 202 {
		t.Fatalf("executar: %d %s", r.status, r.body)
	}
	eid, _ := obj(t, r)["id"].(string)
	f.func_.Aguardar()
	if r := call(t, ts, "GET", "/v1/funcionarios/"+fn.ID+"/execucoes", testToken, nil, nil); r.status != 200 || !strings.Contains(string(r.body), eid) {
		t.Errorf("execuções: %d %s", r.status, r.body)
	}
	if r := call(t, ts, "GET", "/v1/funcionarios/execucoes/"+eid, testToken, nil, nil); r.status != 200 || !strings.Contains(string(r.body), "ok") {
		t.Errorf("entrega: %d %s", r.status, r.body)
	}
	if r := call(t, ts, "POST", "/v1/funcionarios/execucoes/"+eid+"/cancelar", testToken, nil, nil); r.status != 422 {
		t.Errorf("cancelar execução terminada: %d, quer 422", r.status)
	}
	if r := call(t, ts, "POST", "/v1/funcionarios/execucoes/"+eid+"/conversa", testToken, nil, nil); r.status != 501 {
		t.Errorf("conversa: %d, quer 501", r.status)
	}
	if r := call(t, ts, "PUT", "/v1/funcionarios/"+fn.ID+"/notas", testToken, map[string]string{"notas": "n"}, nil); r.status != 204 {
		t.Errorf("notas: %d", r.status)
	}
	if r := call(t, ts, "GET", "/v1/funcionarios/"+fn.ID+"/caderno", testToken, nil, nil); r.status != 200 {
		t.Errorf("caderno: %d %s", r.status, r.body)
	}
	if r := call(t, ts, "DELETE", "/v1/funcionarios/"+fn.ID+"/estado-memoria", testToken, nil, nil); r.status != 204 {
		t.Errorf("estado-memoria: %d", r.status)
	}
	if r := call(t, ts, "PUT", "/v1/funcionarios/teto-global", testToken, map[string]float64{"teto_global_mes_usd": 10}, nil); r.status != 200 {
		t.Errorf("teto: %d %s", r.status, r.body)
	}
	if r := call(t, ts, "GET", "/v1/funcionarios/resumo", testToken, nil, nil); r.status != 200 || obj(t, r)["teto_global_mes_usd"] != float64(10) {
		t.Errorf("resumo: %d %s", r.status, r.body)
	}
	if r := call(t, ts, "POST", "/v1/funcionarios", testToken, map[string]any{"nome": "A", "tipo": "analista"}, nil); r.status != 422 {
		t.Errorf("analista: %d, quer 422", r.status)
	}
	if r := call(t, ts, "GET", "/v1/funcionarios", "", nil, nil); r.status != 401 {
		t.Errorf("sem token: %d, quer 401", r.status)
	}
	vistos := map[string]bool{}
drena:
	for { // os eventos já foram publicados (síncrono): esvazia o canal sem esperar
		select {
		case ev := <-ch:
			vistos[ev.Type] = true
		default:
			break drena
		}
	}
	for _, tp := range []string{api.EventFuncionarioAlterado, api.EventFuncionarioExecucaoIniciada, api.EventFuncionarioExecucaoTerminada} {
		if !vistos[tp] {
			t.Errorf("evento %s não chegou ao WS do fake (vistos: %v)", tp, vistos)
		}
	}
}
