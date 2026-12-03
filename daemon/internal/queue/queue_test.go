package queue

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

type bus struct {
	mu sync.Mutex
	ev []api.Event
}

func (b *bus) publish(typ string, data any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ev = append(b.ev, api.Event{Type: typ, Data: data})
}

func (b *bus) count(typ string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, e := range b.ev {
		if e.Type == typ {
			n++
		}
	}
	return n
}

type env struct {
	svc *Service
	st  *store.Store
	bus *bus
	sid string
}

func newEnv(t *testing.T, timeout time.Duration) *env {
	t.Helper()
	st, err := store.Open(t.TempDir()) // nunca o mesa.db real
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := &env{st: st, bus: &bus{}, sid: newSession(t, st)}
	e.svc = New(st.DB(), Options{Publish: e.bus.publish, Timeout: timeout})
	return e
}

func newSession(t *testing.T, st *store.Store) string {
	t.Helper()
	id := api.NewUUIDv7()
	n := store.Now()
	_, _, err := st.InsertSession(context.Background(), store.Session{ID: id, Title: "t", Area: "pessoal", Agent: "claude", Model: "m",
		Effort: "low", Account: "principal", Folder: "/tmp", Status: api.StatusAtiva, CreatedAt: n, UpdatedAt: n}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func payload(tool string, input map[string]any) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"tool_name": tool, "tool_input": input, "cwd": "/tmp/proj"})
	return b
}

func req(cmd string) Request {
	return Classify("Bash", inputJSONRaw(map[string]any{"command": cmd}), "/tmp/proj")
}

func inputJSONRaw(m map[string]any) json.RawMessage { b, _ := json.Marshal(m); return b }

func esperaPendentes(t *testing.T, e *env, n int) []api.QueueItem {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		it, _ := e.svc.List(context.Background(), nil)
		if len(it) == n {
			return it
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("esperava %d pendente(s)", n)
	return nil
}

// Pedido na fila: caminho normal.
func TestEnqueueCriaItemPendenteComComandoExato(t *testing.T) {
	e := newEnv(t, time.Minute)
	it, created, err := e.svc.Enqueue(context.Background(), e.sid, req("touch a.txt"))
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if it.Status != api.QueuePendente || it.Command != "touch a.txt" || it.Risk != api.RiscoMedio || it.ExpiresAt == nil {
		t.Errorf("item = %+v", it)
	}
	if e.bus.count(api.EventQueueAdded) != 1 {
		t.Errorf("queue.added publicado %d vezes", e.bus.count(api.EventQueueAdded))
	}
}

// Repetição não duplica: o mesmo pedido pendente na sessão devolve o item existente.
func TestEnqueueMesmoPedidoNaoDuplica(t *testing.T) {
	e := newEnv(t, time.Minute)
	a, _, _ := e.svc.Enqueue(context.Background(), e.sid, req("touch a.txt"))
	b, created, err := e.svc.Enqueue(context.Background(), e.sid, req("touch a.txt"))
	if err != nil || created || b.ID != a.ID {
		t.Fatalf("repetição duplicou: created=%v id %s vs %s err=%v", created, b.ID, a.ID, err)
	}
	c, created, _ := e.svc.Enqueue(context.Background(), e.sid, req("touch b.txt"))
	if !created || c.ID == a.ID {
		t.Fatal("pedido diferente deve criar outro item")
	}
	if got := esperaPendentes(t, e, 2); len(got) != 2 {
		t.Fatalf("pendentes = %d", len(got))
	}
	if e.bus.count(api.EventQueueAdded) != 2 {
		t.Errorf("queue.added = %d, quer 2", e.bus.count(api.EventQueueAdded))
	}
}

func TestEnqueueSessaoInexistenteOuEncerrada(t *testing.T) {
	e := newEnv(t, time.Minute)
	if _, _, err := e.svc.Enqueue(context.Background(), "nao-existe", req("ls")); !errors.Is(err, ErrNotFound) {
		t.Errorf("sessão inexistente: %v", err)
	}
	if _, err := e.st.MarkEnded(context.Background(), e.sid, "fim", store.Now()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Enqueue(context.Background(), e.sid, req("ls")); !errors.Is(err, ErrSessionEnded) {
		t.Errorf("sessão encerrada: %v", err)
	}
}

// Falha: pedido sem resposta expira, é NEGADO (nunca aprovado) e o hook em espera recebe deny.
func TestPermissionExpiraENegaNuncaAprova(t *testing.T) {
	e := newEnv(t, 80*time.Millisecond)
	line := e.svc.Permission(context.Background(), e.sid, payload("Bash", map[string]any{"command": "touch x"}))
	if !strings.Contains(line, `"behavior":"deny"`) || strings.Contains(line, "allow") {
		t.Fatalf("expiração deve negar: %q", line)
	}
	items, _ := e.svc.List(context.Background(), []string{"all"})
	if len(items) != 1 || items[0].Status != api.QueueNegado || items[0].Reason != MotivoExpirou || items[0].DecidedAt == nil {
		t.Fatalf("item expirado = %+v", items)
	}
	if e.bus.count(api.EventQueueDecided) != 1 {
		t.Errorf("queue.decided = %d", e.bus.count(api.EventQueueDecided))
	}
	if _, err := e.svc.Decide(context.Background(), items[0].ID, api.DecisaoAprovar); !errors.Is(err, ErrAlreadyDecided) {
		t.Errorf("aprovar depois de expirar deve ser conflito: %v", err)
	}
}

func TestPermissionAprovadaEDevolveJSONDoHook(t *testing.T) {
	e := newEnv(t, time.Minute)
	got := make(chan string, 1)
	go func() {
		got <- e.svc.Permission(context.Background(), e.sid, payload("Bash", map[string]any{"command": "touch x"}))
	}()
	it := esperaPendentes(t, e, 1)[0]
	if _, err := e.svc.Decide(context.Background(), it.ID, api.DecisaoAprovar); err != nil {
		t.Fatal(err)
	}
	line := <-got
	want := `{"hookSpecificOutput":{"decision":{"behavior":"allow"},"hookEventName":"PermissionRequest"}}`
	if line != want {
		t.Errorf("linha = %s\nquer    %s", line, want)
	}
}

func TestPermissionNegadaPeloDonoCarregaMensagem(t *testing.T) {
	e := newEnv(t, time.Minute)
	got := make(chan string, 1)
	go func() {
		got <- e.svc.Permission(context.Background(), e.sid, payload("Bash", map[string]any{"command": "touch x"}))
	}()
	it := esperaPendentes(t, e, 1)[0]
	if _, err := e.svc.Decide(context.Background(), it.ID, api.DecisaoNegar); err != nil {
		t.Fatal(err)
	}
	line := <-got
	if !strings.Contains(line, `"behavior":"deny"`) || !strings.Contains(line, "message") {
		t.Errorf("linha = %s", line)
	}
}

// Repetição: o mesmo pedido feito duas vezes (hook repetido) vira UM item e os dois hooks recebem a decisão.
func TestPermissionRepetidaNaoDuplicaEEntregaAosDois(t *testing.T) {
	e := newEnv(t, time.Minute)
	got := make(chan string, 2)
	for i := 0; i < 2; i++ {
		go func() {
			got <- e.svc.Permission(context.Background(), e.sid, payload("Bash", map[string]any{"command": "touch x"}))
		}()
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		e.svc.mu.Lock()
		n := 0
		for _, w := range e.svc.waiters {
			n += len(w)
		}
		e.svc.mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	items := esperaPendentes(t, e, 1)
	if _, err := e.svc.Decide(context.Background(), items[0].ID, api.DecisaoAprovar); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if l := <-got; !strings.Contains(l, "allow") {
			t.Errorf("hook %d recebeu %q", i, l)
		}
	}
}

// Defeito nomeado: duas decisões simultâneas (cliques de dois clientes) não podem gravar as duas.
// Rodar com -race.
func TestDecideConcorrenteUmaSoVence(t *testing.T) {
	e := newEnv(t, time.Minute)
	got := make(chan string, 1)
	go func() {
		got <- e.svc.Permission(context.Background(), e.sid, payload("Bash", map[string]any{"command": "touch x"}))
	}()
	it := esperaPendentes(t, e, 1)[0]

	const n = 32
	var wg sync.WaitGroup
	var mu sync.Mutex
	var ok, conflito int
	var vencedoras []string
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		d := api.DecisaoAprovar
		if i%2 == 1 {
			d = api.DecisaoNegar
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			out, err := e.svc.Decide(context.Background(), it.ID, d)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
				vencedoras = append(vencedoras, out.Status)
			case errors.Is(err, ErrAlreadyDecided):
				conflito++
			default:
				t.Errorf("erro inesperado: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()

	final, _ := e.svc.Get(context.Background(), it.ID)
	for _, s := range vencedoras {
		if s != final.Status {
			t.Errorf("uma resposta de sucesso disse %s mas o item ficou %s", s, final.Status)
		}
	}
	if ok+conflito != n || ok < 1 {
		t.Errorf("ok=%d conflito=%d", ok, conflito)
	}
	if e.bus.count(api.EventQueueDecided) != 1 {
		t.Errorf("queue.decided publicado %d vezes, quer 1", e.bus.count(api.EventQueueDecided))
	}
	line := <-got
	if final.Status == api.QueueAprovado && !strings.Contains(line, "allow") || final.Status == api.QueueNegado && !strings.Contains(line, "deny") {
		t.Errorf("o hook recebeu %q mas o item ficou %s", line, final.Status)
	}
}

func TestDecideIdempotente(t *testing.T) {
	e := newEnv(t, time.Minute)
	go e.svc.Permission(context.Background(), e.sid, payload("Bash", map[string]any{"command": "touch x"}))
	it := esperaPendentes(t, e, 1)[0]
	a, err := e.svc.Decide(context.Background(), it.ID, api.DecisaoAprovar)
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.svc.Decide(context.Background(), it.ID, api.DecisaoAprovar)
	if err != nil || b.DecidedAt == nil || *b.DecidedAt != *a.DecidedAt || b.Status != api.QueueAprovado {
		t.Fatalf("repetição: %+v %v", b, err)
	}
	if _, err := e.svc.Decide(context.Background(), it.ID, api.DecisaoNegar); !errors.Is(err, ErrAlreadyDecided) {
		t.Errorf("decisão contrária: %v", err)
	}
	if e.bus.count(api.EventQueueDecided) != 1 {
		t.Errorf("a repetição não pode republicar: %d", e.bus.count(api.EventQueueDecided))
	}
	if _, err := e.svc.Decide(context.Background(), it.ID, "talvez"); !errors.Is(err, ErrBadDecision) {
		t.Errorf("decisão inválida: %v", err)
	}
	if _, err := e.svc.Decide(context.Background(), "nao-existe", api.DecisaoNegar); !errors.Is(err, ErrNotFound) {
		t.Errorf("item inexistente: %v", err)
	}
}

// Pergunta aparece na fila mas não se decide pelo Podium, e o hook não fica preso.
func TestPerguntaApareceMasNaoSeDecide(t *testing.T) {
	e := newEnv(t, time.Minute)
	in := map[string]any{"questions": []any{map[string]any{"question": "Azul ou verde?", "options": []any{map[string]any{"label": "Azul"}}}}}
	if line := e.svc.Permission(context.Background(), e.sid, payload("AskUserQuestion", in)); line != "" {
		t.Fatalf("pergunta não pode devolver decisão: %q", line)
	}
	it := esperaPendentes(t, e, 1)[0]
	if it.Kind != api.QueuePergunta || it.ExpiresAt != nil {
		t.Errorf("item = %+v", it)
	}
	if _, err := e.svc.Decide(context.Background(), it.ID, api.DecisaoAprovar); !errors.Is(err, ErrNotDecidable) {
		t.Errorf("decidir pergunta: %v", err)
	}
	e.svc.Observed(e.sid, "PostToolUse", payload("AskUserQuestion", in)) // o dono respondeu no terminal
	got, _ := e.svc.Get(context.Background(), it.ID)
	if got.Status == api.QueuePendente || got.Reason != MotivoTerminal {
		t.Errorf("pergunta respondida no terminal: %+v", got)
	}
}

// Sessão encerrada vira negado e solta o hook sem decisão.
func TestSessionEndedNegaPendentesESoltaOHook(t *testing.T) {
	e := newEnv(t, time.Minute)
	got := make(chan string, 1)
	go func() {
		got <- e.svc.Permission(context.Background(), e.sid, payload("Bash", map[string]any{"command": "touch x"}))
	}()
	it := esperaPendentes(t, e, 1)[0]
	e.svc.SessionEnded(e.sid)
	if line := <-got; line != "" {
		t.Errorf("sessão encerrada não devolve decisão: %q", line)
	}
	after, _ := e.svc.Get(context.Background(), it.ID)
	if after.Status != api.QueueNegado || after.Reason != MotivoSessaoEncerrada {
		t.Errorf("item = %+v", after)
	}
	if e.bus.count(api.EventQueueDecided) != 1 {
		t.Errorf("queue.decided = %d", e.bus.count(api.EventQueueDecided))
	}
}

func TestObservedFechaComoTerminal(t *testing.T) {
	casos := []struct{ evento, status string }{
		{"PostToolUse", api.QueueAprovado}, {"PostToolUseFailure", api.QueueAprovado},
		{"PermissionDenied", api.QueueNegado}, {"Stop", api.QueueNegado}, {"UserPromptSubmit", api.QueueNegado},
	}
	for _, c := range casos {
		e := newEnv(t, time.Minute)
		_, _, _ = e.svc.Enqueue(context.Background(), e.sid, req("touch a"))
		e.svc.Observed(e.sid, c.evento, payload("Bash", map[string]any{"command": "touch a"}))
		items, _ := e.svc.List(context.Background(), []string{"all"})
		if len(items) != 1 || items[0].Status != c.status || items[0].Reason != MotivoTerminal {
			t.Errorf("%s: %+v", c.evento, items)
		}
	}
}

// Sem auto-aprovação: nenhum caminho do daemon (hook que morre, eventos soltos, reinício, tempo)
// aprova um pedido sozinho. Só Decide com "aprovar" aprova.
func TestSemAutoAprovacao(t *testing.T) {
	e := newEnv(t, time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan string, 1)
	go func() { done <- e.svc.Permission(ctx, e.sid, payload("Bash", map[string]any{"command": "touch x"})) }()
	it := esperaPendentes(t, e, 1)[0]
	for _, ev := range []string{"PreToolUse", "Notification", "SessionStart", "SubagentStart", "SubagentStop", "Qualquer"} {
		e.svc.Observed(e.sid, ev, nil)
	}
	cancel() // o hook morreu
	if line := <-done; line != "" {
		t.Fatalf("hook morto não recebe decisão: %q", line)
	}
	got, _ := e.svc.Get(context.Background(), it.ID)
	if got.Status != api.QueuePendente {
		t.Fatalf("status = %s: nada disso pode decidir", got.Status)
	}
	if _, err := e.svc.Decide(context.Background(), it.ID, api.DecisaoAprovar); !errors.Is(err, ErrHookGone) {
		t.Fatalf("sem hook esperando, aprovar não chega ao agente: %v", err)
	}
	if n, err := e.svc.ResetPending(context.Background()); err != nil || n != 1 {
		t.Fatalf("reset: %d %v", n, err)
	}
	got, _ = e.svc.Get(context.Background(), it.ID)
	if got.Status != api.QueueNegado || got.Reason != MotivoDaemonReiniciou {
		t.Errorf("reinício: %+v", got)
	}
	for _, it := range func() []api.QueueItem { x, _ := e.svc.List(context.Background(), []string{"all"}); return x }() {
		if it.Status == api.QueueAprovado {
			t.Errorf("item aprovado sem decisão do dono: %+v", it)
		}
	}
}

// Plano 18, item C: o reinício cancela o pedido aberto (ninguém o negou), mas a sessão retomada repete a
// ação e o pedido volta como PENDENTE para o dono decidir: o cancelamento não bloqueia o pedido novo.
func TestPedidoCanceladoPeloReinicioVoltaPendenteQuandoASessaoRepete(t *testing.T) {
	e := newEnv(t, time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan string, 1)
	go func() { done <- e.svc.Permission(ctx, e.sid, payload("Bash", map[string]any{"command": "touch x"})) }()
	velho := esperaPendentes(t, e, 1)[0]
	cancel()
	<-done
	if _, err := e.svc.ResetPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	go func() {
		done <- e.svc.Permission(context.Background(), e.sid, payload("Bash", map[string]any{"command": "touch x"}))
	}()
	novo := esperaPendentes(t, e, 1)[0]
	if novo.ID == velho.ID || novo.Status != api.QueuePendente {
		t.Fatalf("o pedido repetido deveria ser um item novo e pendente: velho=%+v novo=%+v", velho, novo)
	}
	if _, err := e.svc.Decide(context.Background(), novo.ID, api.DecisaoAprovar); err != nil {
		t.Fatalf("o dono deveria poder decidir o pedido repetido: %v", err)
	}
	<-done
}

func TestPermissionPayloadInvalidoNaoDecideNada(t *testing.T) {
	e := newEnv(t, time.Minute)
	for _, p := range []json.RawMessage{nil, json.RawMessage(`{`), json.RawMessage(`{"tool_name":""}`)} {
		if line := e.svc.Permission(context.Background(), e.sid, p); line != "" {
			t.Errorf("payload %q devolveu %q", p, line)
		}
	}
	if line := e.svc.Permission(context.Background(), "sessao-desconhecida", payload("Bash", map[string]any{"command": "ls"})); line != "" {
		t.Errorf("sessão desconhecida devolveu %q", line)
	}
	if it, _ := e.svc.List(context.Background(), []string{"all"}); len(it) != 0 {
		t.Errorf("nada deveria entrar na fila: %+v", it)
	}
}

func TestRotasDaFila(t *testing.T) {
	e := newEnv(t, time.Minute)
	mux := http.NewServeMux()
	RegisterRoutes(mux, e.svc)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	do := func(method, path, body string) (int, string) {
		r, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := resp.Body.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		return resp.StatusCode, b.String()
	}
	go e.svc.Permission(context.Background(), e.sid, payload("Bash", map[string]any{"command": "rm -rf /Users/x/dados"}))
	it := esperaPendentes(t, e, 1)[0]

	if c, b := do("GET", "/v1/queue", ""); c != 200 || !strings.Contains(b, it.ID) || !strings.Contains(b, `"risk":"alto"`) {
		t.Errorf("GET /v1/queue = %d %s", c, b)
	}
	if c, _ := do("GET", "/v1/queue?status=xyz", ""); c != 400 {
		t.Errorf("status inválido = %d", c)
	}
	if c, _ := do("POST", "/v1/queue/"+it.ID+"/decide", `{"decision":"talvez"}`); c != 400 {
		t.Errorf("decisão inválida = %d", c)
	}
	if c, _ := do("POST", "/v1/queue/"+it.ID+"/decide", `{"decision":"aprovar","extra":1}`); c != 400 {
		t.Errorf("campo desconhecido = %d", c)
	}
	if c, _ := do("POST", "/v1/queue/nao-existe/decide", `{"decision":"aprovar"}`); c != 404 {
		t.Errorf("inexistente = %d", c)
	}
	if c, b := do("POST", "/v1/queue/"+it.ID+"/decide", `{"decision":"negar"}`); c != 200 || !strings.Contains(b, `"status":"negado"`) || !strings.Contains(b, `"reason":"dono"`) {
		t.Errorf("negar = %d %s", c, b)
	}
	if c, _ := do("POST", "/v1/queue/"+it.ID+"/decide", `{"decision":"negar"}`); c != 200 {
		t.Errorf("repetição = %d", c)
	}
	if c, b := do("POST", "/v1/queue/"+it.ID+"/decide", `{"decision":"aprovar"}`); c != 409 || !strings.Contains(b, "already_decided") {
		t.Errorf("conflito = %d %s", c, b)
	}
	if c, b := do("GET", "/v1/queue", ""); c != 200 || strings.Contains(b, it.ID) {
		t.Errorf("decidido não deve aparecer nos pendentes: %d %s", c, b)
	}
	if c, b := do("GET", "/v1/queue?status=all", ""); c != 200 || !strings.Contains(b, it.ID) {
		t.Errorf("status=all deve trazer o histórico: %d %s", c, b)
	}
}

// Plano 59B: o veto da planejadora responde na hora, sem enfileirar; sem opinião ("") o pedido segue para a fila.
func TestPermissionVetoRespondeSemEnfileirar(t *testing.T) {
	e := newEnv(t, 80*time.Millisecond)
	e.svc.opt.Veto = func(_ context.Context, sid, tool string, _ json.RawMessage, _ string) (string, string) {
		switch tool {
		case "Write":
			return "deny", "A planejadora é só leitura."
		case "Read":
			return "allow", ""
		}
		return "", ""
	}
	ctx := context.Background()
	if line := e.svc.Permission(ctx, e.sid, payload("Write", map[string]any{"file_path": "/x"})); !strings.Contains(line, `"behavior":"deny"`) || !strings.Contains(line, "só leitura") {
		t.Fatalf("veto deny: %q", line)
	}
	if line := e.svc.Permission(ctx, e.sid, payload("Read", map[string]any{"file_path": "/x"})); !strings.Contains(line, `"behavior":"allow"`) {
		t.Fatalf("veto allow: %q", line)
	}
	if items, _ := e.svc.List(ctx, []string{"all"}); len(items) != 0 {
		t.Fatalf("o veto não enfileira: %+v", items)
	}
	// sem opinião: vai para a fila e, sem o dono, expira negando (nunca aprova sozinho)
	if line := e.svc.Permission(ctx, e.sid, payload("Bash", map[string]any{"command": "touch x"})); !strings.Contains(line, `"behavior":"deny"`) {
		t.Fatalf("sem opinião: %q", line)
	}
	if items, _ := e.svc.List(ctx, []string{"all"}); len(items) != 1 {
		t.Fatalf("o pedido sem veto vai para a fila: %+v", items)
	}
}
