package queue

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// acoesFake: token → item, de uso único (mesma regra do push.Service, que tem teste próprio).
type acoesFake struct {
	mu sync.Mutex
	m  map[string]string
}

func (a *acoesFake) ConsumirAcao(item, tok string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	it, ok := a.m[tok]
	delete(a.m, tok)
	return ok && it == item
}

func pedePermissao(t *testing.T, e *env, cmd string) api.QueueItem {
	t.Helper()
	go e.svc.Permission(context.Background(), e.sid, payload("Bash", map[string]any{"command": cmd}))
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, it := range func() []api.QueueItem {
			l, _ := e.svc.List(context.Background(), []string{api.QueuePendente})
			return l
		}() {
			if it.Command == cmd {
				return it
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("item %q não apareceu", cmd)
	return api.QueueItem{}
}

func postAcao(mux *http.ServeMux, id, tok, dec string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/v1/queue/"+id+"/push-action", strings.NewReader(`{"token":"`+tok+`","decision":"`+dec+`"}`))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestPushAcaoTokenDeUsoUnicoItemERisco(t *testing.T) {
	e := newEnv(t, time.Minute)
	ac := &acoesFake{m: map[string]string{}}
	mux := http.NewServeMux()
	RegisterPushActionRoutes(mux, e.svc, ac)

	medio := pedePermissao(t, e, "touch a")
	outro := pedePermissao(t, e, "touch b")
	alto := pedePermissao(t, e, "rm arquivo.txt")
	if alto.Risk != api.RiscoAlto || medio.Risk != api.RiscoMedio {
		t.Fatalf("riscos inesperados: %s %s", medio.Risk, alto.Risk)
	}
	ac.m["t-medio"], ac.m["t-outro"], ac.m["t-alto"] = medio.ID, outro.ID, alto.ID

	// token de OUTRO item: 403 e o item segue pendente
	if w := postAcao(mux, medio.ID, "t-outro", "aprovar"); w.Code != 403 {
		t.Errorf("token de outro item: %d, quer 403", w.Code)
	}
	if it, _ := e.svc.Get(context.Background(), medio.ID); it.Status != api.QueuePendente {
		t.Errorf("item mudou com token alheio: %s", it.Status)
	}
	// risco alto: 403 mesmo com token válido, e continua pendente
	if w := postAcao(mux, alto.ID, "t-alto", "aprovar"); w.Code != 403 {
		t.Errorf("risco alto: %d, quer 403", w.Code)
	}
	if it, _ := e.svc.Get(context.Background(), alto.ID); it.Status != api.QueuePendente {
		t.Errorf("item de risco alto foi decidido: %s", it.Status)
	}
	// token inventado: 403
	if w := postAcao(mux, medio.ID, "xxx", "aprovar"); w.Code != 403 {
		t.Errorf("token inventado: %d", w.Code)
	}
	// token certo: decide
	if w := postAcao(mux, medio.ID, "t-medio", "aprovar"); w.Code != 200 {
		t.Fatalf("aprovar: %d %s", w.Code, w.Body)
	}
	if it, _ := e.svc.Get(context.Background(), medio.ID); it.Status != api.QueueAprovado {
		t.Errorf("status = %s, quer aprovado", it.Status)
	}
	// reuso do mesmo token: 403
	if w := postAcao(mux, medio.ID, "t-medio", "negar"); w.Code != 403 {
		t.Errorf("reuso: %d, quer 403", w.Code)
	}
	// decisão inválida: 400
	if w := postAcao(mux, outro.ID, "t-outro", "talvez"); w.Code != 400 {
		t.Errorf("decisão inválida: %d, quer 400", w.Code)
	}
}

// Item já decidido pelo app: se a decisão do toque é a mesma, 200 com o status atual (idempotente); se é outra, 409
// `nao_decidido` (plano 57): o celular não pode dizer "Aprovado" quando o item está negado. A decisão não muda.
func TestPushAcaoItemJaDecidido(t *testing.T) {
	e := newEnv(t, time.Minute)
	ac := &acoesFake{m: map[string]string{}}
	mux := http.NewServeMux()
	RegisterPushActionRoutes(mux, e.svc, ac)
	it := pedePermissao(t, e, "touch c")
	if _, err := e.svc.Decide(context.Background(), it.ID, api.DecisaoNegar); err != nil {
		t.Fatal(err)
	}
	ac.m["t"] = it.ID
	w := postAcao(mux, it.ID, "t", "aprovar")
	if w.Code != 409 || !strings.Contains(w.Body.String(), `"codigo":"nao_decidido"`) {
		t.Errorf("já negado, toque em aprovar: %d %s, quer 409 nao_decidido", w.Code, w.Body)
	}
	if got, _ := e.svc.Get(context.Background(), it.ID); got.Status != api.QueueNegado {
		t.Errorf("status = %s, a decisão do app não pode mudar", got.Status)
	}
	ac.m["t2"] = it.ID
	w = postAcao(mux, it.ID, "t2", "negar")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"negado"`) {
		t.Errorf("já negado, toque em recusar: %d %s, quer 200 negado", w.Code, w.Body)
	}
}

// Hook ausente (o terminal já assumiu o pedido): nada chega ao agente, então a rota diz 409 `nao_decidido` com o item
// ainda pendente. Antes respondia 200 e o celular mostrava "Aprovado".
func TestPushAcaoHookAusenteDa409(t *testing.T) {
	e := newEnv(t, time.Minute)
	ac := &acoesFake{m: map[string]string{}}
	mux := http.NewServeMux()
	RegisterPushActionRoutes(mux, e.svc, ac)
	ctx, cancel := context.WithCancel(context.Background())
	go e.svc.Permission(ctx, e.sid, payload("Bash", map[string]any{"command": "touch h"}))
	it := esperaPendentes(t, e, 1)[0]
	cancel() // o hook morreu
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		e.svc.mu.Lock()
		n := len(e.svc.waiters[it.ID])
		e.svc.mu.Unlock()
		if n == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	for _, dec := range []string{api.DecisaoAprovar, api.DecisaoNegar} {
		ac.m["t-"+dec] = it.ID
		w := postAcao(mux, it.ID, "t-"+dec, dec)
		if w.Code != 409 || !strings.Contains(w.Body.String(), `"codigo":"nao_decidido"`) || !strings.Contains(w.Body.String(), `"mensagem"`) {
			t.Errorf("%s com hook ausente: %d %s, quer 409 nao_decidido", dec, w.Code, w.Body)
		}
	}
	if got, _ := e.svc.Get(context.Background(), it.ID); got.Status != api.QueuePendente {
		t.Errorf("status = %s, quer pendente", got.Status)
	}
}

// Decisão aplicada: 200 com o item `aprovado`/`negado` (é isso que o service worker lê para confirmar).
func TestPushAcaoDecisaoAplicadaDa200(t *testing.T) {
	e := newEnv(t, time.Minute)
	ac := &acoesFake{m: map[string]string{}}
	mux := http.NewServeMux()
	RegisterPushActionRoutes(mux, e.svc, ac)
	a := pedePermissao(t, e, "touch a1")
	n := pedePermissao(t, e, "touch n1")
	ac.m["ta"], ac.m["tn"] = a.ID, n.ID
	if w := postAcao(mux, a.ID, "ta", "aprovar"); w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"aprovado"`) {
		t.Errorf("aprovar: %d %s", w.Code, w.Body)
	}
	if w := postAcao(mux, n.ID, "tn", "negar"); w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"negado"`) {
		t.Errorf("negar: %d %s", w.Code, w.Body)
	}
}

// Plano 57b: item fechado por OUTRO caminho (terminal ou orquestradora) com o mesmo status do botão não é decisão do dono:
// 409 `nao_decidido`, nunca 200 (o celular diria "Aprovado" sem o dono ter decidido). O toque não muda nada.
func TestPushAcaoFechadoPorOutraOrigemDa409(t *testing.T) {
	casos := []struct {
		nome   string
		fecha  func(e *env, id string)
		toque  string
		status string
	}{
		{"terminal aprovou (PostToolUse) e dono toca Aprovar", func(e *env, id string) {
			e.svc.Observed(e.sid, "PostToolUse", payload("Bash", map[string]any{"command": "touch d"}))
		}, "aprovar", api.QueueAprovado},
		{"terminal negou (PermissionDenied) e dono toca Recusar", func(e *env, id string) {
			e.svc.Observed(e.sid, "PermissionDenied", payload("Bash", map[string]any{"command": "touch d"}))
		}, "negar", api.QueueNegado},
		{"orquestradora aprovou e dono toca Aprovar", func(e *env, id string) {
			if _, err := e.svc.DecideBy(context.Background(), id, api.DecisaoAprovar, "orquestradora:o1", ""); err != nil {
				t.Fatal(err)
			}
		}, "aprovar", api.QueueAprovado},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			e := newEnv(t, time.Minute)
			ac := &acoesFake{m: map[string]string{}}
			mux := http.NewServeMux()
			RegisterPushActionRoutes(mux, e.svc, ac)
			it := pedePermissao(t, e, "touch d")
			c.fecha(e, it.ID)
			ac.m["t"] = it.ID
			w := postAcao(mux, it.ID, "t", c.toque)
			if w.Code != 409 || !strings.Contains(w.Body.String(), `"codigo":"nao_decidido"`) {
				t.Errorf("%s: %d %s, quer 409 nao_decidido", c.nome, w.Code, w.Body)
			}
			if got, _ := e.svc.Get(context.Background(), it.ID); got.Status != c.status {
				t.Errorf("status = %s, quer %s", got.Status, c.status)
			}
		})
	}
}

// Contraprova: item aberto, o toque do dono aplica a decisão: 200 com o status decidido.
func TestPushAcaoItemAbertoAprovaDa200(t *testing.T) {
	e := newEnv(t, time.Minute)
	ac := &acoesFake{m: map[string]string{}}
	mux := http.NewServeMux()
	RegisterPushActionRoutes(mux, e.svc, ac)
	it := pedePermissao(t, e, "touch e")
	ac.m["t"] = it.ID
	w := postAcao(mux, it.ID, "t", "aprovar")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"aprovado"`) {
		t.Errorf("item aberto: %d %s, quer 200 aprovado", w.Code, w.Body)
	}
}
