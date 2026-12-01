package server

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 71 (C), com a fiação do main: tornar_orquestradora PEDE ao dono (item virar_orquestradora na fila); a sessão só vira se ele aprovar.

func setupVirar(t *testing.T, prazo time.Duration) (*orq, *queue.Service) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	sc := orchestrator.NewScopes(0)
	var fila *queue.Service
	m := session.New(st, session.Options{Launcher: shLauncher{"cat"}, PendingAfter: 200 * time.Millisecond,
		EnterDelay: 10 * time.Millisecond, StopGrace: time.Second, OnRevoke: sc.Revoke,
		CheckAccount: func(string, string) error { return nil },
		PedirVirar: func(ctx context.Context, id, motivo string) (api.QueueItem, bool, error) {
			return fila.PedirVirar(ctx, id, motivo)
		}})
	fila = queue.New(st.DB(), queue.Options{Publish: m.Publish, OnAdded: m.PedidoDeFilha, OnDecided: m.PedidoVirarDecidido, Timeout: prazo})
	h := New(m, Options{Token: tok,
		MountExtra: func(mux *http.ServeMux) { session.RegisterAutoOrchestrationRoutes(mux, m) },
		MountQueue: func(mux *http.ServeMux) {
			queue.RegisterRoutes(mux, fila)
			queue.RegisterRequestRoutes(mux, fila, orchestrator.ScopeFrom)
		},
		Auth: func(next http.Handler) http.Handler { return orchestrator.Guard(tok, sc, m, next) }}).Handler()
	ts := httptest.NewServer(h)
	logs := &syncBuf{}
	old := log.Writer()
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(old); ts.Close(); m.Shutdown(); st.Close() })
	return &orq{t: t, ts: ts, m: m, sc: sc, dir: dir, logs: logs}, fila
}

func pedirVirar(t *testing.T, o *orq, id, motivo string) (int, api.QueueItem, []byte) {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"motivo": motivo})
	code, raw := o.do(o.sc.Issue(id), "POST", "/v1/sessions/"+id+"/orchestrate", string(b))
	var it api.QueueItem
	_ = json.Unmarshal(raw, &it)
	return code, it, raw
}

func esperarOrquestradora(t *testing.T, o *orq, id string, quer bool) api.Session {
	t.Helper()
	var s api.Session
	for i := 0; i < 300; i++ {
		s, _ = o.m.Get(context.Background(), id)
		if s.Orchestrator == quer {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("orchestrator = %v depois de esperar, queria %v", s.Orchestrator, quer)
	return s
}

func TestPedidoDeVirarOrquestradoraRepetidoNaoDuplica(t *testing.T) {
	o, fila := setupVirar(t, time.Minute)
	id := o.mk("pessoal", false, "")
	c1, a, _ := pedirVirar(t, o, id, "duas frentes: relatório e login")
	c2, b, _ := pedirVirar(t, o, id, "outro texto, mesmo pedido")
	if c1 != 202 || c2 != 202 || a.ID == "" || a.ID != b.ID {
		t.Fatalf("pedidos = %d %q / %d %q, queria o mesmo item duas vezes", c1, a.ID, c2, b.ID)
	}
	l, _ := fila.List(context.Background(), []string{api.QueuePendente})
	n := 0
	for _, x := range l {
		if x.Kind == api.QueueVirarOrquestradora {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d pedidos pendentes, queria 1", n)
	}
	// o texto do cartão explica o que é orquestradora e o que cada botão faz
	for _, quer := range []string{"Orquestradora planeja", "recusar"} {
		if !strings.Contains(a.Preview, quer) {
			t.Errorf("a explicação do pedido não traz %q: %q", quer, a.Preview)
		}
	}
	if a.Command != "duas frentes: relatório e login" {
		t.Errorf("motivo = %q", a.Command)
	}
}

func TestAprovarPedidoDeVirarMarcaASessao(t *testing.T) {
	o, fila := setupVirar(t, time.Minute)
	id := o.mk("pessoal", false, "")
	_, it, _ := pedirVirar(t, o, id, "duas frentes: relatório e login")
	if _, err := fila.Decide(context.Background(), it.ID, api.DecisaoAprovar); err != nil {
		t.Fatal(err)
	}
	s := esperarOrquestradora(t, o, id, true)
	if s.OrchestratorReason != "duas frentes: relatório e login" {
		t.Errorf("motivo guardado = %q", s.OrchestratorReason)
	}
	// depois de aprovado, a mesma chamada devolve a sessão (200), sem novo pedido
	if code, _, raw := pedirVirar(t, o, id, "de novo"); code != http.StatusOK {
		t.Fatalf("depois de virar = %d %s, queria 200", code, raw)
	}
}

func TestRecusarPedidoDeVirarNaoMarcaEBloqueiaNovoPedido(t *testing.T) {
	o, fila := setupVirar(t, time.Minute)
	id := o.mk("pessoal", false, "")
	_, it, _ := pedirVirar(t, o, id, "duas frentes")
	if _, err := fila.Decide(context.Background(), it.ID, api.DecisaoNegar); err != nil {
		t.Fatal(err)
	}
	// a recusa é guardada em segundo plano: espera o pedido repetido virar 409
	var code int
	var raw []byte
	for i := 0; i < 300; i++ {
		code, _, raw = pedirVirar(t, o, id, "duas frentes")
		if code == http.StatusConflict {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if code != http.StatusConflict || !strings.Contains(string(raw), "não peça de novo") {
		t.Fatalf("depois de recusar = %d %s, queria 409 mandando fazer sozinha", code, raw)
	}
	if s, _ := o.m.Get(context.Background(), id); s.Orchestrator {
		t.Fatal("virou orquestradora mesmo com a recusa do dono")
	}
}

func TestPedidoDeVirarSemRespostaNaoMarca(t *testing.T) {
	o, fila := setupVirar(t, 80*time.Millisecond)
	id := o.mk("pessoal", false, "")
	_, it, _ := pedirVirar(t, o, id, "duas frentes")
	var cur api.QueueItem
	for i := 0; i < 300; i++ {
		l, _ := fila.List(context.Background(), []string{"all"})
		for _, x := range l {
			if x.ID == it.ID {
				cur = x
			}
		}
		if cur.Status != api.QueuePendente && cur.Status != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if cur.Status != api.QueueNegado || cur.Reason != queue.MotivoExpirou {
		t.Fatalf("pedido sem resposta = %q/%q, queria negado/expirou", cur.Status, cur.Reason)
	}
	time.Sleep(100 * time.Millisecond)
	if s, _ := o.m.Get(context.Background(), id); s.Orchestrator {
		t.Fatal("virou orquestradora sem resposta do dono")
	}
	// vencido não é recusa: o agente pode pedir de novo
	if code, _, raw := pedirVirar(t, o, id, "duas frentes"); code != http.StatusAccepted {
		t.Fatalf("depois de vencer = %d %s, queria 202 (novo pedido)", code, raw)
	}
}

// O token de escopo lê o próprio pedido (a espera do MCP) e não decide.
func TestEscopoLeOPedidoDeVirarMasNaoDecide(t *testing.T) {
	o, _ := setupVirar(t, time.Minute)
	id := o.mk("pessoal", false, "")
	_, it, _ := pedirVirar(t, o, id, "duas frentes")
	tk := o.sc.Issue(id)
	if code, b := o.do(tk, "GET", "/v1/queue/"+it.ID, ""); code != http.StatusOK || !strings.Contains(string(b), api.QueueVirarOrquestradora) {
		t.Fatalf("GET do próprio pedido = %d %s", code, b)
	}
	if code, _ := o.do(tk, "POST", "/v1/queue/"+it.ID+"/decide", `{"decision":"aprovar"}`); code != http.StatusForbidden {
		t.Fatalf("a sessão decidiu o próprio pedido: %d", code)
	}
	outra := o.mk("pessoal", false, "")
	if code, _ := o.do(o.sc.Issue(outra), "GET", "/v1/queue/"+it.ID, ""); code == http.StatusOK {
		t.Fatal("outra sessão leu o pedido alheio")
	}
	if s, _ := o.m.Get(context.Background(), id); s.Orchestrator {
		t.Fatal("virou sozinha")
	}
}
