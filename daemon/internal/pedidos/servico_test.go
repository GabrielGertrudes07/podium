package pedidos

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

type env struct {
	t          *testing.T
	st         *store.Store
	svc        *Service
	mae        string
	effort     store.Effort
	agora      time.Time
	pr         *api.GitPR
	prErr      error
	rodando    string
	contem     map[string]bool // "sha|rev" → contido
	chamadasPR int
}

func novoEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := &env{t: t, st: st, agora: time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC), rodando: "rev-velha", contem: map[string]bool{}}
	e.mae = e.sessao("")
	e.effort, _, err = st.InsertEffort(context.Background(), store.Effort{ID: "ef1", OrchestratorID: e.mae, Slug: "podium", Title: "podium", State: api.EffortExecutando, CreatedAt: store.Now(), UpdatedAt: store.Now()})
	if err != nil {
		t.Fatal(err)
	}
	e.svc = New(st, Options{
		PR:      func(context.Context, string) (*api.GitPR, error) { e.chamadasPR++; return e.pr, e.prErr },
		Rodando: func() string { return e.rodando },
		Contem:  func(_ context.Context, _, sha, rev string) bool { return e.contem[sha+"|"+rev] },
		Now:     func() time.Time { return e.agora },
	})
	return e
}

var seq int

func (e *env) sessao(mae string) string {
	e.t.Helper()
	seq++
	id := api.NewUUIDv7()
	now := store.Now()
	x := store.Session{ID: id, Title: "s", Area: "pessoal", Agent: "claude", Model: "sonnet", Effort: "high", Account: "a", Folder: "/tmp/repo",
		Status: api.StatusParada, Orchestrator: mae == "", CreatedAt: now, UpdatedAt: now}
	if mae != "" {
		x.ParentID = &mae
	}
	if _, _, err := e.st.InsertSession(context.Background(), x, "", ""); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// executora liga uma sessão executora ao plano n do esforço.
func (e *env) executora(n int) string {
	e.t.Helper()
	id := e.sessao(e.mae)
	if err := e.st.LinkEffortSession(context.Background(), store.EffortSession{SessionID: id, EffortID: e.effort.ID, Papel: api.PapelExecutar, PlanN: n, CreatedAt: store.Now()}); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) registrar(texto string) int64 {
	e.t.Helper()
	r, err := e.svc.Registrar(context.Background(), e.mae, texto)
	if err != nil {
		e.t.Fatal(err)
	}
	return r.ID
}

func (e *env) unico(desde string) api.PedidoItem {
	e.t.Helper()
	l, err := e.svc.Listar(context.Background(), desde)
	if err != nil || len(l.Pedidos) != 1 {
		e.t.Fatalf("Listar = %+v, %v", l, err)
	}
	return l.Pedidos[0]
}

func TestRegistrarPedidoDevolveIdENaoDuplicaORetry(t *testing.T) {
	e := novoEnv(t)
	a, err := e.svc.Registrar(context.Background(), e.mae, "  já está no app a faixa de versão?\x00 ")
	if err != nil || a.ID == 0 || a.Duplicado || a.Estado != api.PedidoAnotado {
		t.Fatalf("Registrar = %+v, %v", a, err)
	}
	b, err := e.svc.Registrar(context.Background(), e.mae, "já está no app a faixa de versão?")
	if err != nil || b.ID != a.ID || !b.Duplicado {
		t.Fatalf("o mesmo texto aberto devia devolver o mesmo id (dup): %+v, %v", b, err)
	}
	var inv *InvalidError
	if _, err := e.svc.Registrar(context.Background(), e.mae, "   "); !errors.As(err, &inv) {
		t.Fatalf("texto vazio = %v, quer InvalidError", err)
	}
	if _, err := e.svc.Registrar(context.Background(), e.mae, strings.Repeat("a", maxTexto+1)); !errors.As(err, &inv) {
		t.Fatalf("texto enorme = %v, quer InvalidError", err)
	}
}

func TestListarCaminhaDoAnotadoAoNoApp(t *testing.T) {
	ctx := context.Background()
	e := novoEnv(t)
	id := e.registrar("quero a lista de pedidos")
	if it := e.unico(""); it.Estado != api.PedidoAnotado || it.Parado {
		t.Fatalf("recém-anotado = %+v", it)
	}
	if _, err := e.svc.Vincular(ctx, e.mae, api.PedidoVincularRequest{Pedidos: []int64{id}, Esforco: "podium", PlanoN: 178}); err != nil {
		t.Fatal(err)
	}
	if it := e.unico(""); it.Estado != api.PedidoEmPlano || len(it.Planos) != 1 || it.Planos[0].Esforco != "podium" || it.Planos[0].PlanN != 178 {
		t.Fatalf("com plano e sem executora = %+v", it)
	}
	e.executora(178)
	e.pr = &api.GitPR{Number: 9, URL: "https://x/pull/9", State: api.PRAberto}
	if it := e.unico(""); it.Estado != api.PedidoPRAberto || it.Planos[0].PRURL != "https://x/pull/9" {
		t.Fatalf("PR aberto = %+v", it)
	}
	// mergeado, mas o daemon roda uma versão que NÃO contém o commit do merge: ainda não está no app
	e.pr = &api.GitPR{Number: 9, URL: "https://x/pull/9", State: api.PRMergeado, MergeSHA: "m1"}
	if it := e.unico(""); it.Estado != api.PedidoMergeado || it.Planos[0].NoApp {
		t.Fatalf("mergeado com versão rodando sem o commit = %+v, quer mergeado", it)
	}
	// o daemon reinicia numa versão que contém o merge: no seu app
	e.rodando = "rev-nova"
	e.contem["m1|rev-nova"] = true
	e.agora = e.agora.Add(time.Hour)
	if it := e.unico(""); it.Estado != api.PedidoNoApp || !it.Planos[0].NoApp {
		t.Fatalf("mergeado com versão rodando com o commit = %+v, quer no_app", it)
	}
	// entregue não volta atrás (o daemon reiniciado numa versão velha não "desentrega")
	e.rodando = "rev-velha"
	if it := e.unico(""); it.Estado != api.PedidoNoApp {
		t.Fatalf("no_app é definitivo, veio %+v", it)
	}
}

func TestListarSemGhUsaOPRInformadoPelaExecutora(t *testing.T) {
	ctx := context.Background()
	e := novoEnv(t)
	id := e.registrar("x")
	_, _ = e.svc.Vincular(ctx, e.mae, api.PedidoVincularRequest{Pedidos: []int64{id}, Esforco: "podium", PlanoN: 1})
	sess := e.executora(1)
	e.prErr = errors.New("gh fora do ar")
	if it := e.unico(""); it.Estado != api.PedidoEmPlano {
		t.Fatalf("sem PR informado nem confirmado = %+v", it)
	}
	// a executora reportou o PR (reportar_status pr=...): o daemon só sabe o que ela disse
	if _, _, err := e.st.AddChildEvent(ctx, e.mae, sess, store.ChildReport, "x", store.Now(), `{"report":{"pr":"https://x/pull/3"}}`); err != nil {
		t.Fatal(err)
	}
	if it := e.unico(""); it.Estado != api.PedidoPRAberto || it.Planos[0].PRURL != "https://x/pull/3" || it.Planos[0].PREstado != "" {
		t.Fatalf("PR só informado = %+v", it)
	}
}

func TestListarPedidoParadoHa12hEContagemDoFeed(t *testing.T) {
	ctx := context.Background()
	e := novoEnv(t)
	e.registrar("pedido parado")
	if it := e.unico(""); it.Parado {
		t.Fatalf("recém-anotado não está parado: %+v", it)
	}
	e.agora = e.agora.Add(11*time.Hour + 59*time.Minute)
	if it := e.unico(""); it.Parado {
		t.Fatalf("11h59 ainda não é parado: %+v", it)
	}
	e.agora = e.agora.Add(2 * time.Minute)
	l, _ := e.svc.Listar(ctx, "")
	if !l.Pedidos[0].Parado || l.Abertos != 1 || l.Parados != 1 || l.EntreguesDesde != 0 {
		t.Fatalf("passou de 12h = %+v", l)
	}
	// um pedido entregue depois do "desde" entra na linha do feed; outro, entregue antes, não
	id2 := e.registrar("pedido entregue")
	_, _ = e.svc.Vincular(ctx, e.mae, api.PedidoVincularRequest{Pedidos: []int64{id2}, Esforco: "podium", PlanoN: 5})
	e.executora(5)
	e.pr = &api.GitPR{URL: "u", State: api.PRMergeado, MergeSHA: "m2"}
	e.rodando = "nova"
	e.contem["m2|nova"] = true
	desde := e.agora.Add(-time.Minute).Format(time.RFC3339)
	l, _ = e.svc.Listar(ctx, desde)
	if l.EntreguesDesde != 1 || l.Abertos != 1 || l.Parados != 1 {
		t.Fatalf("feed = entregues %d, abertos %d, parados %d; quer 1, 1, 1", l.EntreguesDesde, l.Abertos, l.Parados)
	}
	l, _ = e.svc.Listar(ctx, e.agora.Add(time.Minute).Format(time.RFC3339))
	if l.EntreguesDesde != 0 {
		t.Fatalf("entregue antes do desde não conta: %d", l.EntreguesDesde)
	}
}

func TestVincularSemPedidoAvisaEComPedidoNao(t *testing.T) {
	ctx := context.Background()
	e := novoEnv(t)
	// sem nenhum pedido registrado: aviso, sem erro
	r, err := e.svc.Vincular(ctx, e.mae, api.PedidoVincularRequest{Esforco: "podium", PlanoN: 1})
	if err != nil || r.Vinculados != 0 || !strings.Contains(r.Aviso, "registrar_pedido") {
		t.Fatalf("sem pedido = %+v, %v", r, err)
	}
	// com pedidos abertos sem plano: o aviso os lembra
	id := e.registrar("trocar a cor do botão")
	r, err = e.svc.Vincular(ctx, e.mae, api.PedidoVincularRequest{Esforco: "podium", PlanoN: 2})
	if err != nil || !strings.Contains(r.Aviso, "trocar a cor do botão") || !strings.Contains(r.Aviso, "#") {
		t.Fatalf("aviso devia listar o pedido aberto: %+v, %v", r, err)
	}
	// com pedido vinculado: sem aviso; repetir o vínculo não duplica
	for i := 0; i < 2; i++ {
		r, err = e.svc.Vincular(ctx, e.mae, api.PedidoVincularRequest{Pedidos: []int64{id}, Esforco: "podium", PlanoN: 2})
		if err != nil || r.Aviso != "" || r.Vinculados != 1 {
			t.Fatalf("com pedido = %+v, %v", r, err)
		}
	}
	vs, _ := e.st.VinculosDoPedido(ctx, id)
	if len(vs) != 1 {
		t.Fatalf("vínculos = %d, quer 1 (idempotente)", len(vs))
	}
	// id inexistente: erro e nada ligado
	var inv *InvalidError
	if _, err := e.svc.Vincular(ctx, e.mae, api.PedidoVincularRequest{Pedidos: []int64{id, 9999}, Esforco: "podium", PlanoN: 3}); !errors.As(err, &inv) {
		t.Fatalf("pedido inexistente = %v, quer InvalidError", err)
	}
	if vs, _ := e.st.VinculosDoPedido(ctx, id); len(vs) != 1 {
		t.Fatalf("falha no meio não pode ligar o plano 3: %d vínculos", len(vs))
	}
}
