package queue

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

func sessaoEm(t *testing.T, e *env, pasta string) string {
	t.Helper()
	id := api.NewUUIDv7()
	n := store.Now()
	if _, _, err := e.st.InsertSession(context.Background(), store.Session{ID: id, Title: "t", Area: "pessoal", Agent: "claude", Model: "m",
		Effort: "low", Account: "principal", Folder: pasta, Status: api.StatusAtiva, CreatedAt: n, UpdatedAt: n}, "", ""); err != nil {
		t.Fatal(err)
	}
	return id
}

// pedido faz o hook pedir permissão e o dono decidir; devolve a linha que o hook imprimiu.
func pedido(t *testing.T, e *env, sid, cmd, decisao string) string {
	t.Helper()
	out := make(chan string, 1)
	go func() {
		out <- e.svc.Permission(context.Background(), sid, payload("Bash", map[string]any{"command": cmd}))
	}()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		items, _ := e.svc.List(context.Background(), nil)
		for _, it := range items {
			if it.SessionID == sid && it.Kind == api.QueueAprovacao && it.Command == cmd {
				if _, err := e.svc.Decide(context.Background(), it.ID, decisao); err != nil {
					t.Fatal(err)
				}
				return <-out
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("o pedido %q não entrou na fila", cmd)
	return ""
}

func sugestoes(t *testing.T, e *env) []api.QueueItem {
	t.Helper()
	var r []api.QueueItem
	items, _ := e.svc.List(context.Background(), []string{"all"})
	for _, it := range items {
		if it.Kind == api.QueueAutomacao {
			r = append(r, it)
		}
	}
	return r
}

// aprova n vezes o comando, alternando entre duas pastas.
func aprovaVarias(t *testing.T, e *env, cmd string, n int) {
	a, b := sessaoEm(t, e, "/tmp/a"), sessaoEm(t, e, "/tmp/b")
	for i := 0; i < n; i++ {
		sid := a
		if i%2 == 1 {
			sid = b
		}
		pedido(t, e, sid, cmd, api.DecisaoAprovar)
	}
}

func TestNormalizarRegra(t *testing.T) {
	casos := []struct{ cmd, quer string }{
		{"go test", "go test"},
		{"go test ./...", "go test"},
		{"go test -race ./...", "go test"},
		{"pnpm test", "pnpm test"},
		{"gh pr view", "gh pr view"},
		{"go test ./internal/queue", ""},  // caminho variável
		{"go test -run TestX", ""},        // argumento variável
		{"go test -exec ./x ./...", ""},   // flag que executa programa
		{"go test ./... && rm -rf /", ""}, // encadeado
		{"go test ./... | tee out", ""},   // pipe
		{"go test; curl x", ""},           // ;
		{"go test\nrm -rf x", ""},
		{"go\u00a0test", ""},        // espaço Unicode
		{"go\ttest", ""},            // tab         // quebra de linha
		{"go test $(whoami)", ""},   // substituição
		{"FOO=1 go test", ""},       // variável no começo
		{"gh pr view 12", ""},       // número variável
		{"gh pr merge", ""},         // fora da tabela (e alto)
		{"git push --force", ""},    // alto
		{"rm -rf node_modules", ""}, // alto
	}
	for _, c := range casos {
		if got := NormalizarRegra(c.cmd); got != c.quer {
			t.Errorf("NormalizarRegra(%q) = %q, quer %q", c.cmd, got, c.quer)
		}
	}
}

func TestSugereDepoisDeCincoAprovacoesEmDuasPastas(t *testing.T) {
	e := newEnv(t, time.Minute)
	aprovaVarias(t, e, "go test ./...", 4)
	if len(sugestoes(t, e)) != 0 {
		t.Fatal("sugeriu com 4 aprovações")
	}
	aprovaVarias(t, e, "go test", 1) // 5ª (comando diferente, mesmo padrão)
	s := sugestoes(t, e)
	if len(s) != 1 || !strings.Contains(s[0].Command, "Você aprovou go test 5× em 2 pastas: permitir sempre?") || s[0].Status != api.QueuePendente {
		t.Fatalf("sugestões = %+v", s)
	}
	aprovaVarias(t, e, "go test ./...", 2) // mais aprovações não duplicam
	if len(sugestoes(t, e)) != 1 {
		t.Fatal("duplicou a sugestão pendente")
	}
}

func TestNaoSugereComUmaPastaSo(t *testing.T) {
	e := newEnv(t, time.Minute)
	sid := sessaoEm(t, e, "/tmp/a")
	for i := 0; i < 6; i++ {
		pedido(t, e, sid, "go test ./...", api.DecisaoAprovar)
	}
	if len(sugestoes(t, e)) != 0 {
		t.Fatal("sugeriu com uma pasta só")
	}
}

func TestArgumentoVariavelNaoSugere(t *testing.T) {
	e := newEnv(t, time.Minute)
	a, b := sessaoEm(t, e, "/tmp/a"), sessaoEm(t, e, "/tmp/b")
	for i, c := range []string{"go test -run TestA", "go test -run TestB", "go test ./x", "go test ./y", "go test -run TestC", "go test ./z"} {
		pedido(t, e, []string{a, b}[i%2], c, api.DecisaoAprovar)
	}
	if len(sugestoes(t, e)) != 0 {
		t.Fatal("sugeriu padrão com argumento variável")
	}
}

func TestAltoNuncaSugere(t *testing.T) {
	e := newEnv(t, time.Minute)
	aprovaVarias(t, e, "rm -rf node_modules", 8)
	aprovaVarias(t, e, "git push --force", 8)
	if len(sugestoes(t, e)) != 0 {
		t.Fatal("sugeriu comando de risco alto")
	}
	// e uma regra ativa de "go test" não libera um comando alto que só começa igual
	e.svc.regraSet(context.Background(), "go test", regraMeta{Estado: estadoRegraAtiva, Em: now()})
	if e.svc.regraPermite(context.Background(), req("go test ./... && rm -rf /"), inputJSONRaw(map[string]any{"command": "go test ./... && rm -rf /"})) {
		t.Fatal("a regra liberou comando encadeado com rm")
	}
}

func TestUmaRecusaZeraASugestao(t *testing.T) {
	e := newEnv(t, time.Minute)
	a := sessaoEm(t, e, "/tmp/a")
	pedido(t, e, a, "go test ./... -exec ./x", api.DecisaoNegar) // recusa de variante também pesa
	aprovaVarias(t, e, "go test ./...", 8)
	if len(sugestoes(t, e)) != 0 {
		t.Fatal("sugeriu com uma recusa na janela")
	}
}

func TestRecusadaNaoVoltaPor30Dias(t *testing.T) {
	e := newEnv(t, time.Minute)
	aprovaVarias(t, e, "pnpm test", 5)
	s := sugestoes(t, e)
	if len(s) != 1 {
		t.Fatalf("sugestões = %d", len(s))
	}
	if _, err := e.svc.Decide(context.Background(), s[0].ID, api.DecisaoNegar); err != nil {
		t.Fatal(err)
	}
	aprovaVarias(t, e, "pnpm test", 6)
	if len(sugestoes(t, e)) != 1 {
		t.Fatal("a sugestão recusada voltou")
	}
	if r, _ := e.svc.Regras(context.Background()); len(r) != 0 {
		t.Fatalf("recusar criou regra: %+v", r)
	}
	// passados 30 dias, pode voltar
	velho := time.Now().UTC().Add(-31 * 24 * time.Hour).Format(time.RFC3339)
	e.svc.regraSet(context.Background(), "pnpm test", regraMeta{Estado: estadoRegraRecusada, Em: velho})
	aprovaVarias(t, e, "pnpm test", 1)
	if len(sugestoes(t, e)) != 2 {
		t.Fatal("não voltou depois de 30 dias")
	}
}

func TestAceitarCriaRegraQueLiberaERevogarDesliga(t *testing.T) {
	e := newEnv(t, time.Minute)
	aprovaVarias(t, e, "go test ./...", 5)
	s := sugestoes(t, e)
	if _, err := e.svc.Decide(context.Background(), s[0].ID, api.DecisaoAprovar); err != nil {
		t.Fatal(err)
	}
	r, _ := e.svc.Regras(context.Background())
	if len(r) != 1 || r[0].Padrao != "go test" || r[0].ID != "go-test" {
		t.Fatalf("regras = %+v", r)
	}
	sid := sessaoEm(t, e, "/tmp/c")
	line := e.svc.Permission(context.Background(), sid, payload("Bash", map[string]any{"command": "go test -race ./..."}))
	if !strings.Contains(line, `"behavior":"allow"`) {
		t.Fatalf("a regra não liberou: %q", line)
	}
	// o que não normaliza continua indo ao dono
	ch := make(chan string, 1)
	go func() {
		ch <- e.svc.Permission(context.Background(), sid, payload("Bash", map[string]any{"command": "go test ./... | tee x"}))
	}()
	esperaPendentes(t, e, 1)
	// revoga via API
	mux := http.NewServeMux()
	RegisterRoutes(mux, e.svc)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/v1/regras-permissao", nil))
	var lista api.RegraPermissaoList
	if json.Unmarshal(w.Body.Bytes(), &lista) != nil || len(lista.Items) != 1 {
		t.Fatalf("GET = %d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("DELETE", "/v1/regras-permissao/go-test", nil))
	if w.Code != http.StatusNoContent {
		t.Fatalf("DELETE = %d", w.Code)
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("DELETE", "/v1/regras-permissao/go-test", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("DELETE repetido = %d", w.Code)
	}
	if e.svc.regraPermite(context.Background(), req("go test ./..."), inputJSONRaw(map[string]any{"command": "go test ./..."})) {
		t.Fatal("regra revogada continua valendo")
	}
	// e a revogada não é re-sugerida na hora
	aprovaVarias(t, e, "go test ./...", 6)
	for _, it := range sugestoes(t, e) {
		if it.Status == api.QueuePendente {
			t.Fatal("re-sugeriu logo depois de revogar")
		}
	}
	items, _ := e.svc.List(context.Background(), nil)
	for _, it := range items {
		if it.Command == "go test ./... | tee x" {
			e.svc.Decide(context.Background(), it.ID, api.DecisaoNegar)
		}
	}
	<-ch
}

func TestAprovacoesSimultaneasNaoDuplicamASugestao(t *testing.T) {
	e := newEnv(t, time.Minute)
	aprovaVarias(t, e, "go test ./...", 4)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		sid := sessaoEm(t, e, "/tmp/s"+string(rune('a'+i))) // sessões distintas: o mesmo pedido na mesma sessão já deduplica
		wg.Add(1)
		go func() {
			defer wg.Done()
			pedido(t, e, sid, "go test ./...", api.DecisaoAprovar)
		}()
	}
	wg.Wait()
	if n := len(sugestoes(t, e)); n != 1 {
		t.Fatalf("sugestões = %d, quer 1", n)
	}
}

func TestRegraNaoLiberaComCampoExtraNemAprovacaoDaOrquestradora(t *testing.T) {
	e := newEnv(t, time.Minute)
	e.svc.regraSet(context.Background(), "go test", regraMeta{Estado: estadoRegraAtiva, Em: now()})
	in := inputJSONRaw(map[string]any{"command": "go test ./...", "dangerouslyDisableSandbox": true})
	if e.svc.regraPermite(context.Background(), req("go test ./..."), in) {
		t.Fatal("a regra liberou com dangerouslyDisableSandbox")
	}
	// aprovação gravada em nome da orquestradora não conta para sugerir
	a, b := sessaoEm(t, e, "/tmp/a"), sessaoEm(t, e, "/tmp/b")
	e.svc.regraSet(context.Background(), "go test", regraMeta{Estado: estadoRegraRecusada, Em: "2020-01-01T00:00:00Z"})
	for i := 0; i < 6; i++ {
		sid := []string{a, b}[i%2]
		out := make(chan string, 1)
		go func() {
			out <- e.svc.Permission(context.Background(), sid, payload("Bash", map[string]any{"command": "go test ./..."}))
		}()
		for _, it := range esperaPendentes(t, e, 1) {
			if _, err := e.svc.DecideBy(context.Background(), it.ID, api.DecisaoAprovar, "orquestradora:x", ""); err != nil {
				t.Fatal(err)
			}
		}
		<-out
	}
	if len(sugestoes(t, e)) != 0 {
		t.Fatal("aprovações da orquestradora geraram sugestão")
	}
}
