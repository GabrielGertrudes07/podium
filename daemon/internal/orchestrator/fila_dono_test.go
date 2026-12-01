package orchestrator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 92 (item 4 / teste 6c): a mensagem do dono só chega à orquestradora quando o turno fecha; esperar_filhas e esperar não podem
// segurar o turno por minutos com ela na fila.

func daemonComFilaDoDono(t *testing.T, fila int) (*MCP, *atomic.Int32) {
	t.Helper()
	var chamadas atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/sessions/{id}/child-events", func(w http.ResponseWriter, r *http.Request) {
		chamadas.Add(1)
		api.WriteJSON(w, 200, api.ChildEventList{Events: []api.ChildEvent{}, Cursor: 7, OwnerQueue: fila})
	})
	mux.HandleFunc("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, map[string]any{"status": "ativa"})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &MCP{Cfg: Config{API: srv.URL, Token: "pst_x", Parent: "orq", Role: ""}, HTTP: srv.Client(), Poll: 10 * time.Millisecond}, &chamadas
}

func chamarFerramenta(t *testing.T, m *MCP, nome, args string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := m.call(ctx, nome, json.RawMessage(args))
	if err != nil {
		t.Fatalf("%s: %v", nome, err)
	}
	return out
}

func TestEsperarFilhasComFilaDoDonoVoltaAntesDoPrazo(t *testing.T) {
	m, _ := daemonComFilaDoDono(t, 2)
	ini := time.Now()
	out := chamarFerramenta(t, m, "esperar_filhas", `{"timeout_s":600}`)
	if d := time.Since(ini); d > 3*time.Second {
		t.Fatalf("demorou %s: devia voltar na hora", d)
	}
	for _, quer := range []string{"o dono mandou 2 mensagem(ns) na fila", "encerre este turno"} {
		if !strings.Contains(out, quer) {
			t.Errorf("resposta sem %q: %s", quer, out)
		}
	}
}

func TestEsperarComFilaDoDonoVoltaAntesDoPrazo(t *testing.T) {
	m, _ := daemonComFilaDoDono(t, 1)
	ini := time.Now()
	out := chamarFerramenta(t, m, "esperar", `{"id":"f1","timeout_s":600}`)
	if d := time.Since(ini); d > 3*time.Second {
		t.Fatalf("demorou %s: devia voltar na hora", d)
	}
	if !strings.Contains(out, "o dono mandou 1 mensagem(ns) na fila") {
		t.Errorf("resposta = %s", out)
	}
}

// Sem fila do dono nada muda: a espera segue até o prazo.
func TestEsperarFilhasSemFilaDoDonoContinuaEsperando(t *testing.T) {
	m, _ := daemonComFilaDoDono(t, 0)
	out := chamarFerramenta(t, m, "esperar_filhas", `{"timeout_s":1}`)
	if !strings.Contains(out, "tempo esgotado") {
		t.Errorf("resposta = %s", out)
	}
}

// Plano 92 (item 4): o texto padrão da orquestradora manda encerrar o turno e esperar a linha [Podium].
func TestInstrucoesDaOrquestradoraMandamEncerrarOTurnoEEsperarOPodium(t *testing.T) {
	for _, quer := range []string{"ENCERRE O TURNO", "[Podium]", "não emende esperar_filhas"} {
		if !strings.Contains(Instrucoes, quer) {
			t.Errorf("Instrucoes sem %q", quer)
		}
	}
}

// Plano 92 (item 9): responder_filha entrega a resposta da mãe à pergunta da executora, pelo decide da fila.
func TestResponderFilhaEnviaAsRespostasAoDecide(t *testing.T) {
	var corpo api.ChildDecideRequest
	var caminho string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/sessions/{id}/child-requests/{rid}/decide", func(w http.ResponseWriter, r *http.Request) {
		caminho = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&corpo)
		api.WriteJSON(w, 200, map[string]any{"id": r.PathValue("rid")})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	m := &MCP{Cfg: Config{API: srv.URL, Token: "pst_x", Parent: "orq"}, HTTP: srv.Client(), Poll: 10 * time.Millisecond}
	out := chamarFerramenta(t, m, "responder_filha", `{"pedido":"it1","respostas":{"Qual banco usar?":"SQLite"}}`)
	if caminho != "/v1/sessions/orq/child-requests/it1/decide" || corpo.Decision != "aprovar" || corpo.Answers["Qual banco usar?"] != "SQLite" {
		t.Errorf("POST %s corpo=%+v", caminho, corpo)
	}
	if !strings.Contains(out, "RESPONDIDA") {
		t.Errorf("saída = %s", out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := m.call(ctx, "responder_filha", json.RawMessage(`{"pedido":"it1"}`)); err == nil {
		t.Error("sem respostas devia dar erro")
	}
}

// Plano 97: o dono respondeu antes no cartão da executora: responder_filha não vira erro, diz que já foi respondida e manda não perguntar de novo.
func TestResponderFilhaJaRespondidaPeloDonoNaoEErro(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/sessions/{id}/child-requests/{rid}/decide", func(w http.ResponseWriter, r *http.Request) {
		api.WriteError(w, http.StatusConflict, api.CodeAlreadyDecided, "o item já foi decidido (situação: aprovado)")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	m := &MCP{Cfg: Config{API: srv.URL, Token: "pst_x", Parent: "orq"}, HTTP: srv.Client(), Poll: 10 * time.Millisecond}
	out := chamarFerramenta(t, m, "responder_filha", `{"pedido":"it1","respostas":{"Qual banco usar?":"SQLite"}}`)
	if !strings.Contains(out, "já foi respondida") || !strings.Contains(out, "não pergunte de novo") {
		t.Errorf("saída = %s", out)
	}
}

// Plano 97: o texto da orquestradora manda perguntar ao dono no próprio chat e devolver por responder_filha, em até 300 bytes.
func TestInstrucoesPerguntaDeExecutoraSobeAoDono(t *testing.T) {
	i := strings.Index(Instrucoes, "Pergunta de executora")
	if i < 0 {
		t.Fatal("Instrucoes sem o trecho da pergunta de executora")
	}
	trecho := Instrucoes[i:]
	trecho = trecho[:strings.Index(trecho, "não decida por ele.")+len("não decida por ele.")]
	for _, quer := range []string{"AskUserQuestion", "pedir_ao_dono", "responder_filha", "no seu chat"} {
		if !strings.Contains(trecho, quer) {
			t.Errorf("trecho sem %q", quer)
		}
	}
	if len(trecho) > 300 {
		t.Errorf("trecho com %d bytes, máximo 300", len(trecho))
	}
}
