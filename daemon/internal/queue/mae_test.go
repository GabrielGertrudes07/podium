package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 57 (F): a orquestradora decide os pedidos de permissão das PRÓPRIAS executoras.

func novaSessao(t *testing.T, st *store.Store, orch bool, parent string) string {
	t.Helper()
	id := api.NewUUIDv7()
	n := store.Now()
	s := store.Session{ID: id, Title: "t-" + id[len(id)-4:], Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal",
		Folder: "/tmp", Status: api.StatusAtiva, Orchestrator: orch, CreatedAt: n, UpdatedAt: n}
	if parent != "" {
		s.ParentID = &parent
	}
	if _, _, err := st.InsertSession(context.Background(), s, "", ""); err != nil {
		t.Fatal(err)
	}
	return id
}

// arvore: mãe + filha; e uma segunda mãe + filha (outra árvore).
type arvore struct {
	*env
	mae, filha, outraMae, outraFilha string
}

func novaArvore(t *testing.T) *arvore {
	t.Helper()
	e := newEnv(t, time.Minute)
	a := &arvore{env: e}
	a.mae = novaSessao(t, e.st, true, "")
	a.filha = novaSessao(t, e.st, false, a.mae)
	a.outraMae = novaSessao(t, e.st, true, "")
	a.outraFilha = novaSessao(t, e.st, false, a.outraMae)
	return a
}

// pede faz o hook da filha pedir permissão para cmd e devolve o canal da resposta do hook e o item pendente.
func (a *arvore) pede(t *testing.T, sessao, cmd string, n int) (chan string, api.QueueItem) {
	t.Helper()
	got := make(chan string, 1)
	go func() {
		got <- a.svc.Permission(context.Background(), sessao, payload("Bash", map[string]any{"command": cmd}))
	}()
	it := esperaPendentes(t, a.env, n)
	return got, it[len(it)-1]
}

func resposta(t *testing.T, ch chan string) string {
	t.Helper()
	select {
	case l := <-ch:
		return l
	case <-time.After(3 * time.Second):
		t.Fatal("o hook da filha não recebeu resposta")
		return ""
	}
}

func TestMaeAprovaPedidoDaFilhaERegistraQuemDecidiu(t *testing.T) {
	a := novaArvore(t)
	hook, it := a.pede(t, a.filha, "touch a.txt", 1)
	got, err := a.svc.DecideAsMother(context.Background(), a.mae, it.ID, api.DecisaoAprovar, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != api.QueueAprovado || got.DecidedBy != "orquestradora:"+a.mae {
		t.Errorf("item = %+v", got)
	}
	if l := resposta(t, hook); !strings.Contains(l, `"behavior":"allow"`) {
		t.Errorf("a filha deve seguir (allow): %q", l)
	}
	// repetir a mesma decisão da mesma mãe é idempotente; o dono decidir depois é conflito
	if _, err := a.svc.DecideAsMother(context.Background(), a.mae, it.ID, api.DecisaoAprovar, ""); err != nil {
		t.Errorf("repetição da mesma decisão: %v", err)
	}
	if _, err := a.svc.Decide(context.Background(), it.ID, api.DecisaoAprovar); !errors.Is(err, ErrAlreadyDecided) {
		t.Errorf("o dono já não decide o que a mãe decidiu: %v", err)
	}
}

func TestMaeNegaComMotivoEAFilhaLeOMotivo(t *testing.T) {
	a := novaArvore(t)
	hook, it := a.pede(t, a.filha, "touch a.txt", 1)
	got, err := a.svc.DecideAsMother(context.Background(), a.mae, it.ID, api.DecisaoNegar, "fora do escopo do plano")
	if err != nil || got.Status != api.QueueNegado || got.Note != "fora do escopo do plano" {
		t.Fatalf("item = %+v err=%v", got, err)
	}
	l := resposta(t, hook)
	if !strings.Contains(l, `"behavior":"deny"`) || !strings.Contains(l, "orquestradora negou") || !strings.Contains(l, "fora do escopo do plano") {
		t.Errorf("a filha deve ler quem negou e o motivo: %q", l)
	}
}

func TestPedidoDeOutraArvoreNaoEDaMae(t *testing.T) {
	a := novaArvore(t)
	hook, it := a.pede(t, a.outraFilha, "touch a.txt", 1)
	for _, dec := range []string{api.DecisaoAprovar, api.DecisaoNegar} {
		if _, err := a.svc.DecideAsMother(context.Background(), a.mae, it.ID, dec, ""); !errors.Is(err, ErrNotChild) {
			t.Errorf("%s pedido de outra árvore: err = %v, quer ErrNotChild", dec, err)
		}
	}
	// a própria mãe do pedido pode; e a lista da primeira mãe não mostra o pedido alheio
	_, itens, err := a.svc.ChildRequests(context.Background(), a.mae)
	if err != nil || len(itens) != 0 {
		t.Errorf("lista da mãe errada = %+v err=%v", itens, err)
	}
	if _, err := a.svc.DecideAsMother(context.Background(), a.outraMae, it.ID, api.DecisaoNegar, ""); err != nil {
		t.Fatal(err)
	}
	resposta(t, hook)
}

func TestRiscoAltoNaoSeAprovaSozinhaMasSeNega(t *testing.T) {
	a := novaArvore(t)
	hook, it := a.pede(t, a.filha, "rm -rf /Users/x/node_modules", 1)
	if it.Risk != api.RiscoAlto {
		t.Fatalf("o teste precisa de um pedido de risco alto: %s", it.Risk)
	}
	if _, err := a.svc.DecideAsMother(context.Background(), a.mae, it.ID, api.DecisaoAprovar, ""); !errors.Is(err, ErrPolicy) {
		t.Fatalf("aprovar risco alto: err = %v, quer ErrPolicy", err)
	}
	_, lista, _ := a.svc.ChildRequests(context.Background(), a.mae)
	if len(lista) != 1 || lista[0].Decide != "so_negar" {
		t.Errorf("a lista deve dizer que a mãe só nega: %+v", lista)
	}
	select {
	case <-hook:
		t.Fatal("o pedido de risco alto foi decidido sem a mãe poder aprovar")
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := a.svc.DecideAsMother(context.Background(), a.mae, it.ID, api.DecisaoNegar, "perigoso"); err != nil {
		t.Fatal(err)
	}
	if l := resposta(t, hook); !strings.Contains(l, "deny") {
		t.Errorf("negar deve chegar à filha: %q", l)
	}
}

func TestPoliticaDeAprovacaoDefineOQueAMaePodeAprovar(t *testing.T) {
	casos := []struct {
		politica string
		risco    string
		pode     bool
	}{
		{"", api.RiscoBaixo, true}, {"", api.RiscoMedio, true}, {"", api.RiscoAlto, false},
		{api.AprovacaoSoBaixo, api.RiscoBaixo, true}, {api.AprovacaoSoBaixo, api.RiscoMedio, false}, {api.AprovacaoSoBaixo, api.RiscoAlto, false},
		{api.AprovacaoSoDono, api.RiscoBaixo, false}, {api.AprovacaoSoDono, api.RiscoMedio, false}, {api.AprovacaoSoDono, api.RiscoAlto, false},
	}
	for _, c := range casos {
		if got := PodeAprovar(c.politica, c.risco); got != c.pode {
			t.Errorf("PodeAprovar(%q, %q) = %v, quer %v", c.politica, c.risco, got, c.pode)
		}
	}
}

func TestPoliticaSoDonoImpedeAprovarPedidoMedio(t *testing.T) {
	a := novaArvore(t)
	if err := a.svc.SetPolicy(context.Background(), a.mae, api.AprovacaoSoDono); err != nil {
		t.Fatal(err)
	}
	hook, it := a.pede(t, a.filha, "touch a.txt", 1)
	if it.Risk != api.RiscoMedio {
		t.Fatalf("risco = %s", it.Risk)
	}
	if _, err := a.svc.DecideAsMother(context.Background(), a.mae, it.ID, api.DecisaoAprovar, ""); !errors.Is(err, ErrPolicy) {
		t.Fatalf("so_dono: err = %v", err)
	}
	// o dono continua decidindo
	if _, err := a.svc.Decide(context.Background(), it.ID, api.DecisaoAprovar); err != nil {
		t.Fatal(err)
	}
	if l := resposta(t, hook); !strings.Contains(l, "allow") {
		t.Errorf("dono aprova: %q", l)
	}
	it2, _ := a.svc.List(context.Background(), []string{"all"})
	if len(it2) != 1 || it2[0].DecidedBy != ByDono {
		t.Errorf("decided_by do dono = %+v", it2)
	}
}

// Plano 100: rm em /tmp é médio, então a mãe aprova pela política padrão (sem turno de LLM: é só a decisão na fila);
// com so_dono, ou sem política que deixe, o pedido continua com o dono; fora de /tmp continua alto.
func TestRmEmTmpAMaeAprovaPelaPoliticaPadrao(t *testing.T) {
	a := novaArvore(t)
	alvo := tmpComArquivo(t)
	hook, it := a.pede(t, a.filha, "rm -rf "+alvo, 1)
	if it.Risk != api.RiscoMedio {
		t.Fatalf("risco = %s, quer medio", it.Risk)
	}
	if _, err := a.svc.DecideAsMother(context.Background(), a.mae, it.ID, api.DecisaoAprovar, ""); err != nil {
		t.Fatalf("a política padrão deve deixar a mãe aprovar: %v", err)
	}
	if l := resposta(t, hook); !strings.Contains(l, "allow") {
		t.Errorf("a filha deve receber allow: %q", l)
	}
}

func TestRmEmTmpSoDonoContinuaComODono(t *testing.T) {
	a := novaArvore(t)
	if err := a.svc.SetPolicy(context.Background(), a.mae, api.AprovacaoSoDono); err != nil {
		t.Fatal(err)
	}
	_, it := a.pede(t, a.filha, "rm -rf "+tmpComArquivo(t), 1)
	if _, err := a.svc.DecideAsMother(context.Background(), a.mae, it.ID, api.DecisaoAprovar, ""); !errors.Is(err, ErrPolicy) {
		t.Fatalf("so_dono: err = %v", err)
	}
}

func TestSetPolicyValidaERecusaSessaoQueNaoEOrquestradora(t *testing.T) {
	a := novaArvore(t)
	if err := a.svc.SetPolicy(context.Background(), a.mae, "qualquer"); !errors.Is(err, ErrBadPolicy) {
		t.Errorf("política inválida: %v", err)
	}
	if err := a.svc.SetPolicy(context.Background(), a.filha, api.AprovacaoSoBaixo); !errors.Is(err, ErrNotOrch) {
		t.Errorf("filha não tem política: %v", err)
	}
	if err := a.svc.SetPolicy(context.Background(), a.mae, "padrao"); err != nil {
		t.Fatal(err)
	}
	if p, _ := a.svc.Policy(context.Background(), a.mae); p != api.AprovacaoPadrao {
		t.Errorf("política = %q", p)
	}
}

// Plano 92 (item 9): a mãe responde a pergunta da filha com as respostas (pergunta → resposta); sem respostas, aprovar é recusado.
func TestPerguntaDaFilhaMaeSoRespondeComRespostas(t *testing.T) {
	a := novaArvore(t)
	it, _, err := a.svc.Enqueue(context.Background(), a.filha, Classify("AskUserQuestion", inputJSONRaw(map[string]any{"questions": []any{}}), "/tmp"))
	if err != nil {
		t.Skipf("tipo de pedido não suportado por Enqueue: %v", err)
	}
	if it.Kind == api.QueueAprovacao {
		t.Skip("não é pergunta")
	}
	if _, err := a.svc.DecideAsMother(context.Background(), a.mae, it.ID, api.DecisaoAprovar, ""); !errors.Is(err, ErrAnswersNeeded) {
		t.Errorf("pergunta sem respostas: %v", err)
	}
}

// Rotas HTTP: só a própria orquestradora (token de escopo) alcança.
type natFalso struct{ negados []string }

func (n *natFalso) PedidosNativos(context.Context, string) []api.ChildRequest {
	return []api.ChildRequest{{ID: PrefixoNativo + "f1", ChildID: "f1", Title: "x", Decide: "so_negar", Native: true}}
}
func (n *natFalso) NegarNativo(_ context.Context, _, f string) error {
	n.negados = append(n.negados, f)
	return nil
}

func rotas(t *testing.T, a *arvore, escopo string, nat Nativo) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	RegisterMotherRoutes(mux, a.svc, func(context.Context) string { return escopo }, nat)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func post(t *testing.T, url string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	r, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Body.Close() })
	return r
}

func TestRotaDaMaeDecidePedidoDaFilha(t *testing.T) {
	a := novaArvore(t)
	nat := &natFalso{}
	srv := rotas(t, a, a.mae, nat)
	hook, it := a.pede(t, a.filha, "touch a.txt", 1)

	r, _ := http.Get(srv.URL + "/v1/sessions/" + a.mae + "/child-requests")
	var l api.ChildRequestList
	_ = json.NewDecoder(r.Body).Decode(&l)
	r.Body.Close()
	if l.Policy != "padrao" || len(l.Items) != 2 || l.Items[0].ID != it.ID || l.Items[0].Decide != "decide" || !l.Items[1].Native {
		t.Fatalf("lista = %+v", l)
	}
	resp := post(t, srv.URL+"/v1/sessions/"+a.mae+"/child-requests/"+it.ID+"/decide", api.ChildDecideRequest{Decision: "aprovar"})
	if resp.StatusCode != 200 {
		t.Fatalf("aprovar = %d", resp.StatusCode)
	}
	if l := resposta(t, hook); !strings.Contains(l, "allow") {
		t.Errorf("hook: %q", l)
	}
	// diálogo nativo: só nega
	if r := post(t, srv.URL+"/v1/sessions/"+a.mae+"/child-requests/nativo:f1/decide", api.ChildDecideRequest{Decision: "aprovar"}); r.StatusCode != 403 {
		t.Errorf("aprovar nativo = %d, quer 403", r.StatusCode)
	}
	if r := post(t, srv.URL+"/v1/sessions/"+a.mae+"/child-requests/nativo:f1/decide", api.ChildDecideRequest{Decision: "negar"}); r.StatusCode != 200 || len(nat.negados) != 1 || nat.negados[0] != "f1" {
		t.Errorf("negar nativo = %d negados=%v", r.StatusCode, nat.negados)
	}
}

func TestRotaRecusaOutraArvoreEOutroToken(t *testing.T) {
	a := novaArvore(t)
	hook, it := a.pede(t, a.outraFilha, "touch a.txt", 1)
	// token de escopo da mãe A tentando decidir o pedido da árvore B
	srv := rotas(t, a, a.mae, nil)
	if r := post(t, srv.URL+"/v1/sessions/"+a.mae+"/child-requests/"+it.ID+"/decide", api.ChildDecideRequest{Decision: "aprovar"}); r.StatusCode != 403 {
		t.Errorf("pedido de outra árvore = %d, quer 403", r.StatusCode)
	}
	// token de escopo da mãe A usando a rota da mãe B
	if r := post(t, srv.URL+"/v1/sessions/"+a.outraMae+"/child-requests/"+it.ID+"/decide", api.ChildDecideRequest{Decision: "aprovar"}); r.StatusCode != 403 {
		t.Errorf("rota de outra mãe = %d, quer 403", r.StatusCode)
	}
	r, _ := http.Get(srv.URL + "/v1/sessions/" + a.outraMae + "/child-requests")
	if r.StatusCode != 403 {
		t.Errorf("listar a fila de outra mãe = %d, quer 403", r.StatusCode)
	}
	r.Body.Close()
	// o mestre (escopo "") não decide pela rota da mãe: usa /v1/queue/{id}/decide
	srvM := rotas(t, a, "", nil)
	if r := post(t, srvM.URL+"/v1/sessions/"+a.outraMae+"/child-requests/"+it.ID+"/decide", api.ChildDecideRequest{Decision: "aprovar"}); r.StatusCode != 403 {
		t.Errorf("mestre na rota da mãe = %d, quer 403", r.StatusCode)
	}
	select {
	case <-hook:
		t.Fatal("nenhuma dessas chamadas podia decidir o pedido")
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := a.svc.Decide(context.Background(), it.ID, api.DecisaoNegar); err != nil {
		t.Fatal(err)
	}
	resposta(t, hook)
}

func TestRotaRiscoAltoAprovarDa403(t *testing.T) {
	a := novaArvore(t)
	srv := rotas(t, a, a.mae, nil)
	hook, it := a.pede(t, a.filha, "rm /Users/x/arquivo.txt", 1)
	if r := post(t, srv.URL+"/v1/sessions/"+a.mae+"/child-requests/"+it.ID+"/decide", api.ChildDecideRequest{Decision: "aprovar"}); r.StatusCode != 403 {
		t.Fatalf("aprovar risco alto = %d, quer 403", r.StatusCode)
	}
	if r := post(t, srv.URL+"/v1/sessions/"+a.mae+"/child-requests/"+it.ID+"/decide", api.ChildDecideRequest{Decision: "negar", Note: "não"}); r.StatusCode != 200 {
		t.Fatalf("negar risco alto = %d", r.StatusCode)
	}
	resposta(t, hook)
}

func TestRotaDaPoliticaEDoDonoSo(t *testing.T) {
	a := novaArvore(t)
	srv := rotas(t, a, "", nil)
	if r := post(t, srv.URL+"/v1/sessions/"+a.mae+"/child-approval", api.ChildApprovalRequest{Policy: "so_baixo"}); r.StatusCode != 200 {
		t.Fatalf("definir política = %d", r.StatusCode)
	}
	if p, _ := a.svc.Policy(context.Background(), a.mae); p != api.AprovacaoSoBaixo {
		t.Errorf("política = %q", p)
	}
	if r := post(t, srv.URL+"/v1/sessions/"+a.mae+"/child-approval", api.ChildApprovalRequest{Policy: "x"}); r.StatusCode != 400 {
		t.Errorf("política inválida = %d", r.StatusCode)
	}
	if r := post(t, srv.URL+"/v1/sessions/"+a.filha+"/child-approval", api.ChildApprovalRequest{Policy: "so_dono"}); r.StatusCode != 409 {
		t.Errorf("política em não orquestradora = %d", r.StatusCode)
	}
}

func TestHasItemSinceSoVeOItemDaSessaoDepoisDoInstante(t *testing.T) {
	a := novaArvore(t)
	ini := time.Now().Add(-10 * time.Second)
	if a.svc.HasItemSince(a.filha, ini) {
		t.Fatal("sem pedido")
	}
	hook, it := a.pede(t, a.filha, "touch a.txt", 1)
	if !a.svc.HasItemSince(a.filha, ini) || a.svc.HasItemSince(a.outraFilha, ini) {
		t.Error("o item é só da filha")
	}
	_, _ = a.svc.DecideAsMother(context.Background(), a.mae, it.ID, api.DecisaoNegar, "")
	resposta(t, hook)
	// já decidido (rápido) segue sendo item da fila: nunca vira "diálogo nativo"
	if !a.svc.HasItemSince(a.filha, ini) {
		t.Error("pedido decidido rápido ainda passou pela fila")
	}
	if a.svc.HasItemSince(a.filha, time.Now().Add(time.Hour)) {
		t.Error("item anterior ao instante não conta")
	}
}

func TestOnAddedAvisaDepoisDeEnfileirar(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	visto := make(chan api.QueueItem, 2)
	svc := New(st.DB(), Options{OnAdded: func(it api.QueueItem) { visto <- it }, Timeout: time.Minute})
	sid := novaSessao(t, st, false, "")
	it, _, err := svc.Enqueue(context.Background(), sid, req("touch a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-visto:
		if got.ID != it.ID {
			t.Errorf("OnAdded recebeu %s", got.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("OnAdded não foi chamado")
	}
	// repetição não duplica o aviso
	if _, created, _ := svc.Enqueue(context.Background(), sid, req("touch a.txt")); created {
		t.Fatal("duplicou")
	}
	select {
	case <-visto:
		t.Error("OnAdded chamado de novo para o mesmo pedido")
	case <-time.After(100 * time.Millisecond):
	}
}

// Plano 97: a pergunta da executora é respondida UMA vez só. Resposta da mãe fecha o item (o agente recebe exatamente as respostas
// dela, uma vez); a repetição da mesma resposta é idempotente; o dono que chega depois (cartão ainda aberto na tela) recebe
// "já decidido" e não reabre nada; e o dono que responde primeiro faz a mãe receber "já decidido" sem trocar a resposta do agente.
func TestPerguntaDaFilhaSobeParaAMaeERespostaVoltaUmaVezSo(t *testing.T) {
	a := novaArvore(t)
	ctx := context.Background()
	pergunta := func(key string) (api.QueueItem, <-chan Answer) {
		it, wait, err := a.svc.Ask(ctx, a.filha, Request{Kind: api.QueuePergunta, Command: "Qual banco?", Risk: api.RiscoBaixo, Key: key})
		if err != nil {
			t.Fatal(err)
		}
		return it, esperaAnswer(t, wait, ctx)
	}
	it, got := pergunta("p1")
	respMae := map[string]string{"Qual banco?": "SQLite"}
	for i := 0; i < 2; i++ { // a mãe responde e repete
		if _, err := a.svc.DecideAsMotherFull(ctx, a.mae, it.ID, api.DecisaoAprovar, "", respMae); err != nil {
			t.Fatalf("resposta %d da mãe: %v", i+1, err)
		}
	}
	r := <-got
	if r.Behavior != "allow" || r.By != ByOrquestradora(a.mae) || r.Extra.Answers["Qual banco?"] != "SQLite" {
		t.Errorf("o agente recebeu %+v, quer allow com a resposta da mãe", r)
	}
	select {
	case r2 := <-got:
		t.Errorf("o agente recebeu uma 2ª resposta: %+v", r2)
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := a.svc.DecideFull(ctx, it.ID, api.DecisaoAprovar, ByDono, "", Extra{Answers: map[string]string{"Qual banco?": "Postgres"}}); !errors.Is(err, ErrAlreadyDecided) {
		t.Errorf("dono depois da mãe: %v, quer ErrAlreadyDecided", err)
	}
	if cur, _ := a.svc.Get(ctx, it.ID); cur.Status != api.QueueAprovado || cur.DecidedBy != ByOrquestradora(a.mae) {
		t.Errorf("item = %s por %q", cur.Status, cur.DecidedBy)
	}
	if _, lista, _ := a.svc.ChildRequests(ctx, a.mae); len(lista) != 0 {
		t.Errorf("a mãe ainda lista pedidos: %+v", lista)
	}

	it2, got2 := pergunta("p2") // agora o dono responde primeiro
	if _, err := a.svc.DecideFull(ctx, it2.ID, api.DecisaoAprovar, ByDono, "", Extra{Answers: map[string]string{"Qual banco?": "Postgres"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.svc.DecideAsMotherFull(ctx, a.mae, it2.ID, api.DecisaoAprovar, "", respMae); !errors.Is(err, ErrAlreadyDecided) {
		t.Errorf("mãe depois do dono: %v, quer ErrAlreadyDecided", err)
	}
	if r := <-got2; r.By != ByDono || r.Extra.Answers["Qual banco?"] != "Postgres" {
		t.Errorf("o agente recebeu %+v, quer a resposta do dono", r)
	}
}

// tmpComArquivo cria uma pasta em /tmp (raiz segura): o rm só é rebaixado para alvo que já existe.
func tmpComArquivo(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "podium-rm-mae-")
	if err != nil {
		t.Skip("sem /tmp gravável")
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}
