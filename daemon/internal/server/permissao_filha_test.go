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
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 57 (F), ponta a ponta com a fiação do main: a filha pede permissão (hook) → a fila avisa a mãe (child_event) →
// a mãe, só com o token de escopo dela, lê o pedido e decide → o hook da filha recebe a resposta.

func setupPermissao(t *testing.T) (*orq, *queue.Service) {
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
		CheckAccount:      func(string, string) error { return nil },
		TemPedidoNaFila:   func(id string, desde time.Time) bool { return fila != nil && fila.HasItemSince(id, desde) },
		AprovacaoPendente: func(id string) bool { return fila != nil && fila.HasPendingApproval(id) }})
	fila = queue.New(st.DB(), queue.Options{Publish: m.Publish, OnAdded: m.PedidoDeFilha, Timeout: time.Minute})
	h := New(m, Options{Token: tok,
		MountQueue: func(mux *http.ServeMux) {
			queue.RegisterRoutes(mux, fila)
			queue.RegisterRequestRoutes(mux, fila, orchestrator.ScopeFrom)
			queue.RegisterMotherRoutes(mux, fila, orchestrator.ScopeFrom, m)
		},
		Auth: func(next http.Handler) http.Handler { return orchestrator.Guard(tok, sc, m, next) }}).Handler()
	ts := httptest.NewServer(h)
	logs := &syncBuf{}
	old := log.Writer()
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(old); ts.Close(); m.Shutdown(); st.Close() })
	return &orq{t: t, ts: ts, m: m, sc: sc, dir: dir, logs: logs}, fila
}

func pedeHook(fila *queue.Service, sessao, cmd string) chan string {
	ch := make(chan string, 1)
	go func() {
		b, _ := json.Marshal(map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": cmd}, "cwd": "/tmp"})
		ch <- fila.Permission(context.Background(), sessao, b)
	}()
	return ch
}

func respostaDoHook(t *testing.T, ch chan string) string {
	t.Helper()
	select {
	case l := <-ch:
		return l
	case <-time.After(3 * time.Second):
		t.Fatal("o hook da filha não recebeu resposta")
		return ""
	}
}

func TestFilhaPedePermissaoMaeRecebeEventoEAprovaEFilhaSegue(t *testing.T) {
	o, fila := setupPermissao(t)
	mae := o.mk("pessoal", true, "")
	filha := o.mk("pessoal", false, mae)
	tokMae := o.sc.Issue(mae)

	hook := pedeHook(fila, filha, "touch resultado.txt")

	// a mãe é avisada por evento (o que esperar_filhas devolve)
	var perm *api.ChildPermission
	deadline := time.Now().Add(3 * time.Second)
	for perm == nil && time.Now().Before(deadline) {
		code, b := o.do(tokMae, "GET", "/v1/sessions/"+mae+"/child-events?peek=1&after=0", "")
		if code != 200 {
			t.Fatalf("child-events = %d %s", code, b)
		}
		var l api.ChildEventList
		_ = json.Unmarshal(b, &l)
		for _, e := range l.Events {
			if e.Kind == "child_permission" && e.ChildID == filha {
				perm = e.Permission
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if perm == nil || perm.ItemID == "" || perm.Command != "touch resultado.txt" || perm.Policy != "decide" {
		t.Fatalf("a mãe não recebeu o pedido da filha: %+v", perm)
	}

	// a mãe lista e aprova com o token dela
	code, b := o.do(tokMae, "GET", "/v1/sessions/"+mae+"/child-requests", "")
	var l api.ChildRequestList
	_ = json.Unmarshal(b, &l)
	if code != 200 || len(l.Items) != 1 || l.Items[0].ID != perm.ItemID || l.Items[0].ChildID != filha {
		t.Fatalf("lista da mãe = %d %s", code, b)
	}
	if code, b := o.do(tokMae, "POST", "/v1/sessions/"+mae+"/child-requests/"+perm.ItemID+"/decide", `{"decision":"aprovar"}`); code != 200 {
		t.Fatalf("aprovar = %d %s", code, b)
	}
	if l := respostaDoHook(t, hook); !strings.Contains(l, `"behavior":"allow"`) {
		t.Errorf("a filha deve seguir: %q", l)
	}
	// o dono vê quem decidiu
	code, b = o.do(tok, "GET", "/v1/queue/"+perm.ItemID, "")
	var it api.QueueItem
	_ = json.Unmarshal(b, &it)
	if code != 200 || it.DecidedBy != "orquestradora:"+mae || it.Status != api.QueueAprovado {
		t.Errorf("item = %d %+v", code, it)
	}
	// nada do que foi dito vazou o token
	if strings.Contains(o.logs.String(), tokMae) {
		t.Error("o token de escopo apareceu no log")
	}
}

func TestPedidoDeOutraArvoreRetorna403ENaoVaiAOutraMae(t *testing.T) {
	o, fila := setupPermissao(t)
	mae := o.mk("pessoal", true, "")
	outraMae := o.mk("pessoal", true, "")
	outraFilha := o.mk("pessoal", false, outraMae)
	tokMae := o.sc.Issue(mae)

	hook := pedeHook(fila, outraFilha, "touch a.txt")
	var item string
	deadline := time.Now().Add(3 * time.Second)
	for item == "" && time.Now().Before(deadline) {
		_, b := o.do(tok, "GET", "/v1/queue", "")
		var l api.QueueList
		_ = json.Unmarshal(b, &l)
		if len(l.Items) > 0 {
			item = l.Items[0].ID
		}
		time.Sleep(10 * time.Millisecond)
	}
	if item == "" {
		t.Fatal("o pedido não entrou na fila")
	}
	for _, c := range [][2]string{
		{"/v1/sessions/" + mae + "/child-requests/" + item + "/decide", `{"decision":"aprovar"}`},
		{"/v1/sessions/" + outraMae + "/child-requests/" + item + "/decide", `{"decision":"aprovar"}`},
		{"/v1/sessions/" + mae + "/child-approval", `{"policy":"so_baixo"}`},
	} {
		if code, b := o.do(tokMae, "POST", c[0], c[1]); code != 403 {
			t.Errorf("POST %s = %d %s, quer 403", c[0], code, b)
		}
	}
	// a mãe da árvore errada nem ficou sabendo
	_, b := o.do(tokMae, "GET", "/v1/sessions/"+mae+"/child-requests", "")
	var l api.ChildRequestList
	_ = json.Unmarshal(b, &l)
	if len(l.Items) != 0 {
		t.Errorf("a mãe viu o pedido de outra árvore: %+v", l)
	}
	if code, _ := o.do(tokMae, "GET", "/v1/sessions/"+outraMae+"/child-requests", ""); code != 403 {
		t.Errorf("ler a fila de outra mãe = %d, quer 403", code)
	}
	select {
	case <-hook:
		t.Fatal("o pedido foi decidido por quem não podia")
	case <-time.After(100 * time.Millisecond):
	}
	// o dono (mestre) segue decidindo por /v1/queue
	if code, b := o.do(tok, "POST", "/v1/queue/"+item+"/decide", `{"decision":"negar"}`); code != 200 {
		t.Fatalf("dono nega = %d %s", code, b)
	}
	if l := respostaDoHook(t, hook); !strings.Contains(l, "deny") {
		t.Errorf("hook: %q", l)
	}
}

func TestRiscoAltoNaoSeAprovaPelaMaeMasSeNegaComMotivo(t *testing.T) {
	o, fila := setupPermissao(t)
	mae := o.mk("pessoal", true, "")
	filha := o.mk("pessoal", false, mae)
	tokMae := o.sc.Issue(mae)
	hook := pedeHook(fila, filha, "rm -rf /Users/x/node_modules")
	var item api.ChildRequest
	deadline := time.Now().Add(3 * time.Second)
	for item.ID == "" && time.Now().Before(deadline) {
		_, b := o.do(tokMae, "GET", "/v1/sessions/"+mae+"/child-requests", "")
		var l api.ChildRequestList
		_ = json.Unmarshal(b, &l)
		if len(l.Items) > 0 {
			item = l.Items[0]
		}
		time.Sleep(10 * time.Millisecond)
	}
	if item.ID == "" || item.Risk != api.RiscoAlto || item.Decide != "so_negar" {
		t.Fatalf("pedido de risco alto = %+v", item)
	}
	if code, _ := o.do(tokMae, "POST", "/v1/sessions/"+mae+"/child-requests/"+item.ID+"/decide", `{"decision":"aprovar"}`); code != 403 {
		t.Fatalf("aprovar risco alto = %d, quer 403", code)
	}
	if code, b := o.do(tokMae, "POST", "/v1/sessions/"+mae+"/child-requests/"+item.ID+"/decide", `{"decision":"negar","note":"apagar não está no plano"}`); code != 200 {
		t.Fatalf("negar = %d %s", code, b)
	}
	if l := respostaDoHook(t, hook); !strings.Contains(l, "deny") || !strings.Contains(l, "apagar não está no plano") {
		t.Errorf("hook: %q", l)
	}
	// só o dono muda a política da orquestradora
	if code, _ := o.do(tok, "POST", "/v1/sessions/"+mae+"/child-approval", `{"policy":"so_dono"}`); code != 200 {
		t.Errorf("dono define a política = %d", code)
	}
}

// B1 da revisão: a mãe não contorna a política respondendo o diálogo da filha por `enviar` (input); só decide pelo pedido.
func TestMaeNaoResponderPedidoDaFilhaPorInput(t *testing.T) {
	o, fila := setupPermissao(t)
	mae := o.mk("pessoal", true, "")
	filha := o.mk("pessoal", false, mae)
	tokMae := o.sc.Issue(mae)
	ctx := context.Background()
	o.m.Apply(ctx, filha, status.Event{Kind: status.UserPrompt})
	hook := pedeHook(fila, filha, "rm -rf build")
	o.m.Apply(ctx, filha, status.Event{Kind: status.Permission})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !o.m.AguardaDecisao(ctx, filha) {
		time.Sleep(10 * time.Millisecond)
	}
	code, b := o.do(tokMae, "POST", "/v1/sessions/"+filha+"/input", `{"text":"1"}`)
	if code != 409 || !strings.Contains(string(b), "decidir_pedido") {
		t.Fatalf("input da mãe na filha com pedido = %d %s, quer 409 orientando decidir_pedido", code, b)
	}
	if code, _ := o.do(tok, "POST", "/v1/sessions/"+filha+"/input", `{"text":"1"}`); code == 409 {
		t.Error("o dono (token mestre) tem de poder digitar na sessão")
	}
	// negar libera a filha; o hook responde
	_, lb := o.do(tokMae, "GET", "/v1/sessions/"+mae+"/child-requests", "")
	var l api.ChildRequestList
	_ = json.Unmarshal(lb, &l)
	if len(l.Items) != 1 {
		t.Fatalf("lista = %s", lb)
	}
	if code, b := o.do(tokMae, "POST", "/v1/sessions/"+mae+"/child-requests/"+l.Items[0].ID+"/decide", `{"decision":"negar"}`); code != 200 {
		t.Fatalf("negar = %d %s", code, b)
	}
	if l := respostaDoHook(t, hook); !strings.Contains(l, "deny") {
		t.Errorf("hook = %q", l)
	}
}

// Revisão rodada 2: pergunta (AskUserQuestion) deixa a filha em precisa_voce mas NÃO é pedido de permissão: a mãe responde por input.
func TestMaeRespondePerguntaDaFilhaPorInput(t *testing.T) {
	o, _ := setupPermissao(t)
	mae := o.mk("pessoal", true, "")
	filha := o.mk("pessoal", false, mae)
	tokMae := o.sc.Issue(mae)
	ctx := context.Background()
	o.m.Apply(ctx, filha, status.Event{Kind: status.UserPrompt})
	o.m.Apply(ctx, filha, status.Event{Kind: status.PreTool, Tool: "AskUserQuestion"})
	if o.m.AguardaDecisao(ctx, filha) {
		t.Fatal("pergunta não é pedido de permissão")
	}
	if code, b := o.do(tokMae, "POST", "/v1/sessions/"+filha+"/input", `{"text":"1"}`); code == 409 {
		t.Fatalf("a mãe tem de poder responder a pergunta da filha: %d %s", code, b)
	}
}

// Achado alta (revisão do PR #182): o esperar_filhas que DEVOLVEU eventos também marcava a mãe como "esperando"; ela acordava para
// um turno real e, por 5 s, contava como ociosa: o vigia mandava SIGTERM no turno. Só leitura vazia marca; com eventos, a marca cai.
func TestEsperarFilhasComEventosNaoMarcaAMaeComoOciosa(t *testing.T) {
	o, fila := setupPermissao(t)
	mae := o.mk("pessoal", true, "")
	filha := o.mk("pessoal", false, mae)
	tokMae := o.sc.Issue(mae)

	code, b := o.do(tokMae, "GET", "/v1/sessions/"+mae+"/child-events?after=0&espera=1", "")
	if code != 200 {
		t.Fatalf("child-events = %d %s", code, b)
	}
	if !o.m.EsperandoFilhas(mae, time.Minute) {
		t.Fatal("leitura vazia: a mãe está entre turnos e devia ficar marcada")
	}

	_ = pedeHook(fila, filha, "ls")
	var l api.ChildEventList
	for i := 0; i < 300 && len(l.Events) == 0; i++ {
		_, b = o.do(tokMae, "GET", "/v1/sessions/"+mae+"/child-events?after=0", "")
		l = api.ChildEventList{}
		_ = json.Unmarshal(b, &l)
		time.Sleep(10 * time.Millisecond)
	}
	if len(l.Events) == 0 {
		t.Fatal("o pedido da filha devia chegar como evento")
	}
	if o.m.EsperandoFilhas(mae, time.Minute) {
		t.Fatal("a leitura devolveu eventos: a mãe vai trabalhar, não pode contar como ociosa")
	}
}

// Achado alta (revisão do PR #182, lote 3): o app lê child-events a cada 15 s (peek, token mestre) e `podiumd filhas`/a sondagem da
// fila do dono também; leitura vazia assim marcava a mãe em TURNO REAL como ociosa e o dreno matava o turno. Só o laço do
// esperar_filhas (espera=1, token da própria mãe) marca.
func TestLeituraPeekOuDoAppNaoMarcaAMaeComoOciosa(t *testing.T) {
	o, _ := setupPermissao(t)
	mae := o.mk("pessoal", true, "")
	tokMae := o.sc.Issue(mae)
	casos := []struct{ nome, tok, query string }{
		{"app (mestre) peek", tok, "?peek=1&after=0"},
		{"app (mestre) sem peek", tok, "?after=0"},
		{"mãe com peek", tokMae, "?peek=1&after=0"},
		{"mãe sem espera (podiumd filhas)", tokMae, "?after=0"},
		{"mestre mesmo com espera=1", tok, "?after=0&espera=1"},
		{"mãe com peek e espera=1 (esperar_filhas com desde, plano 75e)", tokMae, "?peek=1&after=0&espera=1"},
	}
	for _, c := range casos {
		code, b := o.do(c.tok, "GET", "/v1/sessions/"+mae+"/child-events"+c.query, "")
		if code != 200 {
			t.Fatalf("%s: child-events = %d %s", c.nome, code, b)
		}
		if o.m.EsperandoFilhas(mae, time.Minute) {
			t.Fatalf("%s: leitura que não é o laço do esperar_filhas marcou a mãe como ociosa (o dreno mataria o turno)", c.nome)
		}
	}
	if code, _ := o.do(tokMae, "GET", "/v1/sessions/"+mae+"/child-events?after=0&espera=1", ""); code != 200 || !o.m.EsperandoFilhas(mae, time.Minute) {
		t.Fatal("o laço do esperar_filhas (espera=1, token da própria mãe) devia marcar")
	}
}
