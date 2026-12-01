package server

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 91.1: GET/PUT /v1/automations (só o token mestre) e o caminho completo pelo HTTP: 1ª vez pergunta, aprovar grava sempre e executa uma vez.

func setupAutomacao(t *testing.T) (*orq, *automacao.Service) {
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
	m := session.New(st, session.Options{Launcher: shLauncher{"cat"}, PendingAfter: 200 * time.Millisecond,
		EnterDelay: 10 * time.Millisecond, StopGrace: time.Second, OnRevoke: sc.Revoke, CheckAccount: func(string, string) error { return nil }})
	auto := automacao.New(automacao.Options{Prefs: st, Evento: st.AddEvent, Publish: m.Publish})
	fila := queue.New(st.DB(), queue.Options{Publish: m.Publish, OnDecided: auto.OnDecided})
	auto.SetFila(fila)
	h := New(m, Options{Token: tok,
		MountExtra: func(mux *http.ServeMux) { automacao.RegisterRoutes(mux, auto) },
		MountQueue: func(mux *http.ServeMux) { queue.RegisterRoutes(mux, fila) },
		Auth:       func(next http.Handler) http.Handler { return orchestrator.Guard(tok, sc, m, next) }}).Handler()
	ts := httptest.NewServer(h)
	logs := &syncBuf{}
	old := log.Writer()
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(old); ts.Close(); m.Shutdown(); st.Close() })
	return &orq{t: t, ts: ts, m: m, sc: sc, dir: dir, logs: logs}, auto
}

func prefsDe(t *testing.T, o *orq) map[string]string {
	t.Helper()
	code, b := o.do(tok, "GET", "/v1/automations", "")
	if code != http.StatusOK {
		t.Fatalf("GET = %d %s", code, b)
	}
	var a api.Automations
	if err := json.Unmarshal(b, &a); err != nil {
		t.Fatal(err)
	}
	return a.Preferencias
}

func TestAutomationsGetPutEPermissoes(t *testing.T) {
	o, _ := setupAutomacao(t)
	p := prefsDe(t, o)
	if len(p) != 11 {
		t.Fatalf("%d tipos, queria 11: %v", len(p), p)
	}
	for k, v := range p {
		quer := "perguntar"
		if k == "revisar_pr" || k == "via_rapida" { // plano 112: a revisão automática do PR nasce ligada (decisão do dono); plano 78: a via rápida também (só nunca desliga)
			quer = "sempre"
		}
		if v != quer {
			t.Errorf("padrão de %s = %q, queria %s", k, v, quer)
		}
	}
	if code, b := o.do(tok, "PUT", "/v1/automations", `{"preferencias":{"rotacionar":"sempre","integradora":"nunca"}}`); code != http.StatusOK || !strings.Contains(string(b), `"rotacionar":"sempre"`) {
		t.Fatalf("PUT = %d %s", code, b)
	}
	if p := prefsDe(t, o); p["rotacionar"] != "sempre" || p["integradora"] != "nunca" || p["abrir_planos"] != "perguntar" {
		t.Fatalf("depois do PUT: %v", p)
	}
	for _, c := range []string{`{"preferencias":{"rotacionar":"talvez"}}`, `{"preferencias":{"inventado":"sempre"}}`, `{"preferencias":{"abrir_planos":"sempre","rotacionar":"xx"}}`,
		`{"preferencias":{}}`, `{"outro":1}`, `nao json`} {
		if code, _ := o.do(tok, "PUT", "/v1/automations", c); code != http.StatusBadRequest {
			t.Errorf("%s = %d, queria 400", c, code)
		}
	}
	if p := prefsDe(t, o); p["abrir_planos"] != "perguntar" || p["rotacionar"] != "sempre" {
		t.Fatalf("um PUT inválido mudou algo: %v", p)
	}
	// token de escopo (orquestradora, executora) não alcança
	orqS := o.mk("pessoal", true, "")
	filha := o.mk("pessoal", false, orqS)
	for _, tk := range []string{o.sc.Issue(orqS), o.sc.IssueFilha(filha)} {
		if code, _ := o.do(tk, "GET", "/v1/automations", ""); code != http.StatusForbidden {
			t.Errorf("GET com token de escopo = %d, queria 403", code)
		}
		if code, _ := o.do(tk, "PUT", "/v1/automations", `{"preferencias":{"rotacionar":"nunca"}}`); code != http.StatusForbidden {
			t.Errorf("PUT com token de escopo = %d, queria 403", code)
		}
	}
	if code, _ := o.do("", "GET", "/v1/automations", ""); code != http.StatusUnauthorized {
		t.Errorf("sem token = %d, queria 401", code)
	}
	if prefsDe(t, o)["rotacionar"] != "sempre" {
		t.Fatal("token de escopo mudou a preferência")
	}
}

func TestAutomacaoPrimeiraVezPerguntaEAprovarGravaSempre(t *testing.T) {
	o, auto := setupAutomacao(t)
	sid := o.mk("pessoal", false, "")
	var execs atomic.Int32
	auto.Executor(api.AutoRotacionar, func(context.Context, automacao.Pedido) error { execs.Add(1); return nil })
	ped := automacao.Pedido{Tipo: api.AutoRotacionar, Sessao: sid, Alvo: sid, Porque: "o contexto passou de 90%"}
	if d, err := auto.Decidir(context.Background(), ped); err != nil || d != automacao.Perguntar {
		t.Fatalf("Decidir = %v %v", d, err)
	}
	code, b := o.do(tok, "GET", "/v1/queue", "")
	var l api.QueueList
	_ = json.Unmarshal(b, &l)
	if code != http.StatusOK || len(l.Items) != 1 || l.Items[0].Kind != api.QueueAutomacao || l.Items[0].ExpiresAt != nil {
		t.Fatalf("fila = %d %s", code, b)
	}
	if execs.Load() != 0 {
		t.Fatal("executou antes de o dono decidir")
	}
	id := l.Items[0].ID
	for i := 0; i < 2; i++ {
		if code, b := o.do(tok, "POST", "/v1/queue/"+id+"/decide", `{"decision":"aprovar"}`); code != http.StatusOK {
			t.Fatalf("decide #%d = %d %s", i, code, b)
		}
	}
	auto.Esperar()
	if execs.Load() != 1 {
		t.Fatalf("executou %d vezes, queria 1", execs.Load())
	}
	if p := prefsDe(t, o); p["rotacionar"] != "sempre" {
		t.Fatalf("depois de aprovar: %v", p)
	}
}
