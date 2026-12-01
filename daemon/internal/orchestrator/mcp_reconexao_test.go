package orchestrator

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 57 (C): o MCP (processo à parte) sobrevive ao reinício do podiumd. Antes toda ferramenta falhava na hora com
// "connection refused" enquanto o daemon voltava; agora ele tenta de novo, com espera crescente, e diz com clareza quando desiste.

// daemonQueVolta devolve o endereço de um daemon que só passa a atender depois de `apos`; antes disso a porta recusa conexão.
func daemonQueVolta(t *testing.T, apos time.Duration, h http.Handler) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close() // a porta fica recusando
	srv := &http.Server{Handler: h}
	parar := make(chan struct{})
	acabou := make(chan struct{})
	go func() {
		defer close(acabou)
		select {
		case <-time.After(apos):
		case <-parar:
			return
		}
		if l2, err := net.Listen("tcp", addr); err == nil {
			_ = srv.Serve(l2)
		}
	}()
	t.Cleanup(func() { close(parar); srv.Close(); <-acabou })
	return "http://" + addr
}

func mcpPara(api string) *MCP {
	return &MCP{Cfg: Config{API: api, Token: "pst_x", Parent: "mae"}, HTTP: &http.Client{Timeout: 5 * time.Second},
		Poll: 10 * time.Millisecond, RetryBase: 20 * time.Millisecond, RetryTotal: 5 * time.Second}
}

func TestMCPTentaDeNovoEnquantoODaemonReinicia(t *testing.T) {
	var recebidos atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/sessions/{id}/child-events", func(w http.ResponseWriter, r *http.Request) {
		recebidos.Add(1)
		api.WriteJSON(w, 200, api.ChildEventList{Events: []api.ChildEvent{}, Cursor: 4})
	})
	mux.HandleFunc("POST /v1/sessions/{id}/input", func(w http.ResponseWriter, r *http.Request) {
		recebidos.Add(1)
		w.WriteHeader(204)
	})
	m := mcpPara(daemonQueVolta(t, 400*time.Millisecond, mux))
	t0 := time.Now()
	out, err := m.call(context.Background(), "esperar_filhas", json.RawMessage(`{"desde":1}`))
	if err != nil {
		t.Fatalf("o MCP devia esperar o daemon voltar: %v", err)
	}
	if !strings.Contains(out, "cursor 4") || time.Since(t0) < 300*time.Millisecond {
		t.Errorf("resposta=%q em %v (devia ter esperado o daemon voltar)", out, time.Since(t0))
	}
	if n := recebidos.Load(); n != 1 {
		t.Errorf("o daemon recebeu %d requisições, quer 1 (as recusadas nem chegaram)", n)
	}
}

// Recusa de conexão = a requisição nem saiu: repetir um POST não duplica nada.
func TestMCPRepeteOPostQuandoAConexaoFoiRecusada(t *testing.T) {
	var recebidos atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/sessions/{id}/input", func(w http.ResponseWriter, r *http.Request) {
		recebidos.Add(1)
		w.WriteHeader(204)
	})
	m := mcpPara(daemonQueVolta(t, 300*time.Millisecond, mux))
	out, err := m.call(context.Background(), "enviar", json.RawMessage(`{"id":"f1","texto":"oi"}`))
	if err != nil || out != "texto enviado" {
		t.Fatalf("enviar = %q %v", out, err)
	}
	if n := recebidos.Load(); n != 1 {
		t.Errorf("o texto chegou %d vezes, quer exatamente 1", n)
	}
}

func TestMCPDesisteComMensagemClaraQuandoODaemonNaoVolta(t *testing.T) {
	m := mcpPara(daemonQueVolta(t, time.Hour, http.NewServeMux()))
	m.RetryTotal = 300 * time.Millisecond
	t0 := time.Now()
	_, err := m.call(context.Background(), "enviar", json.RawMessage(`{"id":"f1","texto":"oi"}`))
	if err == nil {
		t.Fatal("sem daemon deveria dar erro")
	}
	for _, quer := range []string{"fora do ar ou reiniciando", "nada foi feito", "repetir é seguro"} {
		if !strings.Contains(err.Error(), quer) {
			t.Errorf("a mensagem não diz %q: %v", quer, err)
		}
	}
	if time.Since(t0) > 3*time.Second {
		t.Errorf("demorou %v para desistir", time.Since(t0))
	}
}

func TestMCPSemTentativaQuandoDesligada(t *testing.T) {
	m := mcpPara(daemonQueVolta(t, time.Hour, http.NewServeMux()))
	m.RetryTotal = -1
	t0 := time.Now()
	if _, err := m.call(context.Background(), "esperar_filhas", json.RawMessage(`{"desde":1}`)); err == nil {
		t.Fatal("deveria falhar")
	}
	if time.Since(t0) > time.Second {
		t.Errorf("RetryTotal<0 não pode esperar: %v", time.Since(t0))
	}
}

// Falha DEPOIS de a requisição sair (a conexão cai sem resposta): GET repete, POST sem chave de idempotência NÃO repete
// (o texto poderia chegar duas vezes à executora).
func TestMCPNaoRepetePostCujaRespostaSePerdeu(t *testing.T) {
	var postRecebidos, getRecebidos atomic.Int32
	mux := http.NewServeMux()
	derruba := func(w http.ResponseWriter) {
		c, _, _ := w.(http.Hijacker).Hijack()
		c.Close()
	}
	mux.HandleFunc("POST /v1/sessions/{id}/input", func(w http.ResponseWriter, r *http.Request) {
		postRecebidos.Add(1)
		derruba(w)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/child-events", func(w http.ResponseWriter, r *http.Request) {
		if getRecebidos.Add(1) == 1 {
			derruba(w)
			return
		}
		api.WriteJSON(w, 200, api.ChildEventList{Events: []api.ChildEvent{}, Cursor: 2})
	})
	srv := httptestServidor(t, mux)
	m := mcpPara(srv)
	if _, err := m.call(context.Background(), "enviar", json.RawMessage(`{"id":"f1","texto":"oi"}`)); err == nil {
		t.Error("resposta perdida do POST deve virar erro")
	}
	if n := postRecebidos.Load(); n != 1 {
		t.Errorf("o POST foi repetido (%d chegadas): o texto iria duas vezes", n)
	}
	if out, err := m.call(context.Background(), "esperar_filhas", json.RawMessage(`{"desde":1}`)); err != nil || !strings.Contains(out, "cursor 2") {
		t.Errorf("GET com a conexão derrubada deve repetir: %q %v", out, err)
	}
	if n := getRecebidos.Load(); n != 2 {
		t.Errorf("GET chegou %d vezes, quer 2", n)
	}
}

func httptestServidor(t *testing.T, h http.Handler) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return "http://" + l.Addr().String()
}

func TestMCPCancelamentoInterrompeAEspera(t *testing.T) {
	m := mcpPara(daemonQueVolta(t, time.Hour, http.NewServeMux()))
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	t0 := time.Now()
	if _, err := m.call(ctx, "esperar_filhas", json.RawMessage(`{"desde":1}`)); err == nil {
		t.Fatal("deveria falhar")
	}
	if time.Since(t0) > 2*time.Second {
		t.Errorf("o cancelamento não interrompeu a espera: %v", time.Since(t0))
	}
}
