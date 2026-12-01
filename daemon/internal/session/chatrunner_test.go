package session

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
)

// ---- claude de mentira: o próprio binário de teste, em modo helper, falando stream-json ----

func TestHelperChatProcess(t *testing.T) {
	t.Parallel()
	if os.Getenv("CHAT_HELPER") != "1" {
		return
	}
	helperChat()
	os.Exit(0)
}

func out(v any) {
	b, _ := json.Marshal(v)
	fmt.Println(string(b))
}

func initLine() {
	caps := []string{"interrupt_receipt_v1"}
	if v, ok := os.LookupEnv("CHAT_CAPS"); ok {
		caps = nil
		if v != "" {
			caps = strings.Split(v, ",")
		}
	}
	init := map[string]any{"type": "system", "subtype": "init", "session_id": "sess-1", "capabilities": caps}
	if v := os.Getenv("CHAT_PERM"); v != "" {
		init["permissionMode"] = v
	}
	out(init)
}

func resultLine(sub, term string, isErr bool) {
	out(map[string]any{"type": "result", "subtype": sub, "is_error": isErr, "terminal_reason": term, "duration_ms": 5, "total_cost_usd": 0.001,
		"usage": map[string]any{"input_tokens": 3, "output_tokens": 4}})
}

func asstText(t string) {
	out(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": t}}}})
}

func helperChat() {
	if f := os.Getenv("CHAT_REPLAY"); f != "" { // reproduz um arquivo gravado quando a primeira mensagem chegar
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		sc.Scan()
		raw, _ := os.ReadFile(f)
		fmt.Print(string(raw))
		for sc.Scan() {
		}
		return
	}
	lines := make(chan map[string]any, 64)
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				lines <- m
			}
		}
		close(lines)
	}()
	texto := func(m map[string]any) string {
		c := m["message"].(map[string]any)["content"].([]any)
		return c[0].(map[string]any)["text"].(string)
	}
	for m := range lines {
		if r, ok := m["request"].(map[string]any); ok && r["subtype"] == "set_model" { // plano 103: como o claude real (provado com a 2.1.332), responde o modelo
			out(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": m["request_id"], "response": map[string]any{"model": r["model"]}}})
			continue
		}
		if r, ok := m["request"].(map[string]any); ok && r["subtype"] == "set_permission_mode" { // como o claude real: responde e emite o status
			modo, _ := r["mode"].(string)
			if os.Getenv("CHAT_SEM_BYPASS") == "1" && modo == "bypassPermissions" {
				out(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "error", "request_id": m["request_id"], "error": "bypass não liberado nesta sessão"}})
				continue
			}
			out(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": m["request_id"], "response": map[string]any{"mode": modo}}})
			out(map[string]any{"type": "system", "subtype": "status", "status": nil, "permissionMode": modo})
			continue
		}
		if r, ok := m["request"].(map[string]any); ok && r["subtype"] == "interrupt" { // como o claude real: confirma mesmo sem turno em andamento (o negar do pedido pode chegar antes do interrupt e fechar o turno: plano 76)
			out(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": m["request_id"], "response": map[string]any{"still_queued": []any{}}}})
			continue
		}
		if m["type"] != "user" {
			continue
		}
		t := texto(m)
		initLine()
		out(map[string]any{"type": "system", "subtype": "status", "status": "requesting"})
		switch {
		case t == "morrer":
			os.Exit(3)
		case t == "oi":
			out(map[string]any{"type": "stream_event", "event": map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": "ol"}}})
			out(map[string]any{"type": "stream_event", "event": map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": "á"}}})
			asstText("olá")
			resultLine("success", "", false)
		case strings.HasPrefix(t, "pedir"), t == "dup":
			req := map[string]any{"type": "control_request", "request_id": "r1", "request": map[string]any{"subtype": "can_use_tool", "tool_name": "Write", "tool_use_id": "tu1",
				"input": map[string]any{"file_path": "/tmp/x.txt", "content": "oi"}}}
			out(req)
			if t == "dup" {
				out(req)
			}
			for n := range lines {
				if n["type"] == "control_response" {
					b, _ := json.Marshal(n["response"])
					out(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "tu1", "content": string(b)}}}})
					asstText("feito")
					resultLine("success", "", false)
					break
				}
				if r, ok := n["request"].(map[string]any); ok && r["subtype"] == "interrupt" {
					out(map[string]any{"type": "control_cancel_request", "request_id": "r1"})
					out(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": n["request_id"], "response": map[string]any{"still_queued": []any{}}}})
					resultLine("error_during_execution", "aborted_streaming", true)
					break
				}
			}
		case t == "lento":
			for n := range lines {
				if r, ok := n["request"].(map[string]any); ok && r["subtype"] == "set_model" { // plano 103: no meio do turno, como o claude real
					out(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": n["request_id"], "response": map[string]any{"model": r["model"]}}})
					continue
				}
				if r, ok := n["request"].(map[string]any); ok && r["subtype"] == "interrupt" {
					out(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": n["request_id"], "response": map[string]any{"still_queued": []any{}}}})
					resultLine("error_during_execution", "aborted_streaming", true)
					break
				}
				if n["type"] == "user" {
					asstText("eco:" + texto(n))
				}
			}
		case t == "arte":
			dir := os.Getenv("CHAT_DIR")
			p := filepath.Join(dir, "pagina.html")
			_ = os.WriteFile(p, []byte("<h1>oi</h1>"), 0o644)
			out(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "tu9", "name": "Write",
				"input": map[string]any{"file_path": p, "content": "<h1>oi</h1>"}}}}})
			out(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "tu9", "content": "ok"}}}})
			resultLine("success", "", false)
		case strings.HasPrefix(t, "bash-artifact:"):
			// Plano 27: o agente muda .podium/artifacts/ por um comando de shell SEM redirecionamento (sed -i, python, cp...):
			// o comando não diz o arquivo, só o disco mostra. "bash-artifact:<arquivo>:<conteúdo>".
			partes := strings.SplitN(strings.TrimPrefix(t, "bash-artifact:"), ":", 2)
			dir := os.Getenv("CHAT_DIR")
			_ = os.MkdirAll(filepath.Join(dir, ".podium", "artifacts"), 0o755)
			_ = os.WriteFile(filepath.Join(dir, ".podium", "artifacts", partes[0]), []byte(partes[1]), 0o644)
			out(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "tub", "name": "Bash",
				"input": map[string]any{"command": "sed -i '' 's/a/b/' pagina.txt && python3 gerar.py"}}}}})
			out(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "tub", "content": "ok"}}}})
			resultLine("success", "", false)
		case t == "bash-redirect":
			// o mesmo arquivo, declarado pelo `>` E visto na pasta: um evento só (nada de v2 fantasma)
			dir := os.Getenv("CHAT_DIR")
			_ = os.MkdirAll(filepath.Join(dir, ".podium", "artifacts"), 0o755)
			p := filepath.Join(dir, ".podium", "artifacts", "r.html")
			_ = os.WriteFile(p, []byte("<h1>r</h1>"), 0o644)
			out(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "tur", "name": "Bash",
				"input": map[string]any{"command": "cat > .podium/artifacts/r.html <<'EOF'\n<h1>r</h1>\nEOF"}}}}})
			out(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "tur", "content": "ok"}}}})
			resultLine("success", "", false)
		default:
			asstText("eco:" + t)
			resultLine("success", "", false)
		}
	}
}

// ---- Asker de teste ----

type fakeAsker struct {
	mu      sync.Mutex
	n       int
	keys    []string
	decide  chan queue.Answer
	closed  []string // motivos dos pedidos fechados sem decisão
	lastReq queue.Request
}

func newFakeAsker() *fakeAsker { return &fakeAsker{decide: make(chan queue.Answer, 4)} }

func (f *fakeAsker) Ask(ctx context.Context, sid string, r queue.Request) (api.QueueItem, func(context.Context) queue.Answer, error) {
	f.mu.Lock()
	f.n++
	id := fmt.Sprintf("q%d", f.n)
	f.keys = append(f.keys, r.Key)
	f.lastReq = r
	f.mu.Unlock()
	return api.QueueItem{ID: id, SessionID: sid, Kind: r.Kind}, func(wctx context.Context) queue.Answer {
		select {
		case a := <-f.decide:
			a.By = "dono"
			return a
		case <-wctx.Done():
			f.mu.Lock()
			f.closed = append(f.closed, queue.MotivoInterrompido)
			f.mu.Unlock()
			return queue.Answer{Behavior: "deny", Reason: queue.MotivoInterrompido, By: queue.MotivoInterrompido}
		}
	}, nil
}

func (f *fakeAsker) asks() int { f.mu.Lock(); defer f.mu.Unlock(); return f.n }

// autoAsker aprova tudo na hora (replay das gravações).
type autoAsker struct{ fakeAsker }

func (a *autoAsker) Ask(ctx context.Context, sid string, r queue.Request) (api.QueueItem, func(context.Context) queue.Answer, error) {
	it, _, err := a.fakeAsker.Ask(ctx, sid, r)
	return it, func(context.Context) queue.Answer { return queue.Answer{Behavior: "allow", By: "dono"} }, err
}

// ---- utilidades ----

func startHelper(t *testing.T, ask ChatAsker, env ...string) (*ChatRunner, chan api.ChatEvent) {
	t.Helper()
	dir := t.TempDir()
	r, err := StartChat(Command{Path: os.Args[0], Args: []string{"-test.run=TestHelperChatProcess"}, Dir: dir,
		Env: append([]string{"CHAT_HELPER=1", "CHAT_DIR=" + dir}, env...)},
		ChatOptions{SessionID: "s1", Dir: dir, Asker: ask})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Stop(time.Second) })
	back, _, sub := r.Subscribe(0)
	ch := make(chan api.ChatEvent, 4096)
	for _, e := range back {
		ch <- e
	}
	go func() {
		for e := range sub.C {
			ch <- e
		}
		close(ch)
	}()
	return r, ch
}

// espera lê eventos até um satisfazer f (e o devolve); falha no tempo.
func espera(t *testing.T, ch chan api.ChatEvent, quem string, f func(api.ChatEvent) bool) api.ChatEvent {
	t.Helper()
	to := time.After(30 * time.Second) // teto sob -race/GOMAXPROCS=1; o evento certo encerra a espera na hora
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				t.Fatalf("canal fechou esperando %s", quem)
			}
			if f(e) {
				return e
			}
		case <-to:
			t.Fatalf("tempo esgotado esperando %s", quem)
		}
	}
}

func kind(k string) func(api.ChatEvent) bool {
	return func(e api.ChatEvent) bool { return e.Kind == k }
}

func enviar(t *testing.T, r *ChatRunner, id, texto string) api.ChatMessageResponse {
	t.Helper()
	res, err := r.Send(api.ChatMessageRequest{ClientID: id, Text: texto})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// ---- testes ----

func TestChatRunnerTurnoSimples(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	enviar(t, r, "c1", "oi")
	var evs []api.ChatEvent
	espera(t, ch, "turn_end", func(e api.ChatEvent) bool { evs = append(evs, e); return e.Kind == api.ChatTurnEnd })
	kinds := ""
	for i, e := range evs {
		if e.Seq != int64(i+1) {
			t.Fatalf("seq não é contíguo: %+v", evs)
		}
		kinds += e.Kind + " "
	}
	if !strings.HasPrefix(kinds, "turn_start message ") || !strings.Contains(kinds, "text_delta") || !strings.HasSuffix(kinds, "message turn_end ") {
		t.Fatalf("sequência de eventos inesperada: %s", kinds)
	}
	te := evs[len(evs)-1].TurnEnd
	if !te.OK || te.Interrupted || te.OutputTokens != 4 || te.CostUSD != 0.001 {
		t.Fatalf("turn_end errado: %+v", te)
	}
	if r.ClaudeSessionID() != "sess-1" || r.Busy() {
		t.Fatalf("estado errado: sess=%q busy=%v", r.ClaudeSessionID(), r.Busy())
	}
	// o `message` do assistente substitui os pedaços: quem reconecta não recebe text_delta velho
	back, _, _ := r.Subscribe(0)
	for _, e := range back {
		if e.Kind == api.ChatTextDelta {
			t.Fatalf("text_delta ficou no anel depois do message: %+v", e)
		}
	}
}

func TestChatRunnerPedidoEsperaSemPrazoEDecisaoChegaAoAgente(t *testing.T) {
	t.Parallel()
	ask := newFakeAsker()
	r, ch := startHelper(t, ask)
	enviar(t, r, "c1", "pedir")
	a := espera(t, ch, "ask", kind(api.ChatAsk))
	if a.Ask.Kind != api.AskPermission || a.Ask.Tool != "Write" || a.Ask.QueueID != "q1" {
		t.Fatalf("ask errado: %+v", a.Ask)
	}
	if ask.lastReq.Key != "r1" || !strings.Contains(ask.lastReq.Command, "/tmp/x.txt") {
		t.Fatalf("pedido da fila errado: %+v", ask.lastReq)
	}
	espera(t, ch, "tool waiting", func(e api.ChatEvent) bool { return e.Kind == api.ChatTool && e.Tool.Status == api.ToolWaiting })
	// sem decisão, nada fecha: nem turno, nem pedido
	select {
	case e := <-ch:
		t.Fatalf("evento inesperado com o pedido pendente: %+v", e)
	case <-time.After(400 * time.Millisecond):
	}
	if !r.Busy() {
		t.Fatal("o turno devia seguir aberto esperando o dono")
	}
	ask.decide <- queue.Answer{Behavior: "allow"}
	res := espera(t, ch, "ask_resolved", kind(api.ChatAskResolved))
	if res.Resolved.Decision != "aprovar" || res.Resolved.By != "dono" || res.Resolved.QueueID != "q1" {
		t.Fatalf("resolved errado: %+v", res.Resolved)
	}
	tool := espera(t, ch, "tool ok", func(e api.ChatEvent) bool { return e.Kind == api.ChatTool && e.Tool.Status == api.ToolOK })
	// o helper devolve no tool_result o control_response que recebeu: prova o que chegou ao agente
	if !strings.Contains(tool.Tool.Output, `"behavior":"allow"`) || !strings.Contains(tool.Tool.Output, `"updatedInput"`) || !strings.Contains(tool.Tool.Output, `"request_id":"r1"`) {
		t.Fatalf("resposta ao agente errada: %s", tool.Tool.Output)
	}
	espera(t, ch, "turn_end", kind(api.ChatTurnEnd))
}

func TestChatRunnerNegarLevaMensagemAoAgente(t *testing.T) {
	t.Parallel()
	ask := newFakeAsker()
	r, ch := startHelper(t, ask)
	enviar(t, r, "c1", "pedir")
	espera(t, ch, "ask", kind(api.ChatAsk))
	ask.decide <- queue.Answer{Behavior: "deny", Message: "não mexa nisso"}
	tool := espera(t, ch, "tool", func(e api.ChatEvent) bool { return e.Kind == api.ChatTool && e.Tool.Status == api.ToolOK })
	if !strings.Contains(tool.Tool.Output, `"behavior":"deny"`) || !strings.Contains(tool.Tool.Output, "não mexa nisso") {
		t.Fatalf("negação não chegou ao agente: %s", tool.Tool.Output)
	}
}

func TestChatRunnerPedidoRepetidoDoClaudeNaoDuplica(t *testing.T) {
	t.Parallel()
	ask := newFakeAsker()
	r, ch := startHelper(t, ask)
	enviar(t, r, "c1", "dup")
	espera(t, ch, "ask", kind(api.ChatAsk))
	time.Sleep(200 * time.Millisecond)
	if ask.asks() != 1 {
		t.Fatalf("o mesmo request_id abriu %d pedidos", ask.asks())
	}
	ask.decide <- queue.Answer{Behavior: "allow"}
	espera(t, ch, "turn_end", kind(api.ChatTurnEnd))
}

func TestChatRunnerMensagemRepetidaPorClientIDNaoEnviaDeNovo(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	enviar(t, r, "c1", "primeira")
	espera(t, ch, "turn_end", kind(api.ChatTurnEnd))
	res := enviar(t, r, "c1", "primeira")
	if !res.Duplicate {
		t.Fatalf("a repetição devia voltar Duplicate: %+v", res)
	}
	enviar(t, r, "c2", "segunda")
	var ecos []string
	espera(t, ch, "turn_end 2", func(e api.ChatEvent) bool {
		if e.Kind == api.ChatMessage && e.Role == "assistant" {
			ecos = append(ecos, e.Blocks[0].Text)
		}
		return e.Kind == api.ChatTurnEnd
	})
	if len(ecos) != 1 || ecos[0] != "eco:segunda" {
		t.Fatalf("a primeira mensagem foi entregue de novo: %v", ecos)
	}
}

func TestChatRunnerInterrompeNoMeioDoTurno(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	enviar(t, r, "c1", "lento")
	espera(t, ch, "turn_start", kind(api.ChatTurnStart))
	ok, err := r.InterruptTurn()
	if err != nil || !ok {
		t.Fatalf("interrupt: %v %v", ok, err)
	}
	te := espera(t, ch, "turn_end", kind(api.ChatTurnEnd))
	if te.TurnEnd.OK || !te.TurnEnd.Interrupted {
		t.Fatalf("turn_end devia vir interrompido: %+v", te.TurnEnd)
	}
	if r.Busy() {
		t.Fatal("sem turno depois de interromper")
	}
	if ok, err := r.InterruptTurn(); ok || err != nil {
		t.Fatalf("sem turno, interrupt devia devolver false sem erro: %v %v", ok, err)
	}
	// o runner segue vivo: a próxima mensagem vira outro turno
	enviar(t, r, "c2", "oi")
	te = espera(t, ch, "turn_end 2", kind(api.ChatTurnEnd))
	if !te.TurnEnd.OK || te.Turn != 2 {
		t.Fatalf("segundo turno errado: %+v turn=%d", te.TurnEnd, te.Turn)
	}
}

func TestChatRunnerInterromperFechaPedidoPendenteNegado(t *testing.T) {
	t.Parallel()
	ask := newFakeAsker()
	r, ch := startHelper(t, ask)
	enviar(t, r, "c1", "pedir")
	espera(t, ch, "ask", kind(api.ChatAsk))
	if ok, err := r.InterruptTurn(); err != nil || !ok {
		t.Fatalf("interrupt: %v %v", ok, err)
	}
	res := espera(t, ch, "ask_resolved", kind(api.ChatAskResolved))
	if res.Resolved.Decision != "negar" || res.Resolved.By != queue.MotivoInterrompido {
		t.Fatalf("pedido devia fechar negado por interrupção: %+v", res.Resolved)
	}
	te := espera(t, ch, "turn_end", kind(api.ChatTurnEnd))
	if !te.TurnEnd.Interrupted {
		t.Fatalf("%+v", te.TurnEnd)
	}
}

func TestChatRunnerMensagemDuranteOTurnoEntraNaFila(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	enviar(t, r, "c1", "lento")
	espera(t, ch, "turn_start", kind(api.ChatTurnStart))
	res := enviar(t, r, "c2", "outra coisa")
	if !res.Queued {
		t.Fatalf("com turno em andamento a mensagem devia voltar Queued: %+v", res)
	}
	m := espera(t, ch, "eco", func(e api.ChatEvent) bool { return e.Kind == api.ChatMessage && e.Role == "assistant" })
	if m.Blocks[0].Text != "eco:outra coisa" {
		t.Fatalf("o agente não recebeu a mensagem do meio do turno: %+v", m.Blocks)
	}
	if _, err := r.InterruptTurn(); err != nil {
		t.Fatal(err)
	}
	espera(t, ch, "turn_end", kind(api.ChatTurnEnd))
}

func TestChatRunnerProcessoMorreNoMeioDoTurno(t *testing.T) {
	t.Parallel()
	ask := newFakeAsker()
	r, ch := startHelper(t, ask)
	enviar(t, r, "c1", "morrer")
	er := espera(t, ch, "erro fatal", kind(api.ChatError))
	if er.Error.Code != "process_died" || !er.Error.Fatal || !strings.Contains(er.Error.Message, "código 3") {
		t.Fatalf("erro: %+v", er.Error)
	}
	select {
	case <-r.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done não fechou")
	}
	if r.ExitCode() != 3 {
		t.Fatalf("exit %d", r.ExitCode())
	}
	// o turno aberto foi fechado como falha, e depois disso nada mais entra
	var temTurnEnd bool
	back, _, sub := r.Subscribe(0)
	for _, e := range back {
		if e.Kind == api.ChatTurnEnd && !e.TurnEnd.OK {
			temTurnEnd = true
		}
	}
	if !temTurnEnd {
		t.Fatalf("o turno aberto devia fechar com ok=false: %+v", back)
	}
	if _, open := <-sub.C; open {
		t.Fatal("assinatura de runner morto devia vir fechada")
	}
	if _, err := r.Send(api.ChatMessageRequest{ClientID: "c9", Text: "oi"}); err == nil {
		t.Fatal("enviar para runner morto devia dar erro")
	}
	if err := r.Interrupt(); err != nil {
		t.Fatalf("interrupt sem turno não é erro: %v", err)
	}
}

func TestChatRunnerMorteComPedidoPendenteFechaOPedido(t *testing.T) {
	t.Parallel()
	ask := newFakeAsker()
	r, ch := startHelper(t, ask)
	enviar(t, r, "c1", "pedir")
	espera(t, ch, "ask", kind(api.ChatAsk))
	r.Stop(time.Second)
	deadline := time.Now().Add(5 * time.Second)
	for {
		ask.mu.Lock()
		n := len(ask.closed)
		ask.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("o pedido pendente não foi fechado quando o processo morreu")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestChatRunnerSemCapabilityDaErroClaroEPara(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil, "CHAT_CAPS=")
	enviar(t, r, "c1", "oi")
	er := espera(t, ch, "erro", kind(api.ChatError))
	if er.Error.Code != "chat_unsupported" || !er.Error.Fatal || !strings.Contains(er.Error.Message, "interrupt_receipt_v1") {
		t.Fatalf("erro: %+v", er.Error)
	}
	select {
	case <-r.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("o processo devia ser parado")
	}
}

func TestChatRunnerArtifactDaPastaDaSessao(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	enviar(t, r, "c1", "arte")
	a := espera(t, ch, "artifact", kind(api.ChatArtifact))
	if a.Artifact.Type != "html" || a.Artifact.SizeClass != api.ArtifactInline || a.Artifact.Version != 1 || a.Artifact.Title != "pagina.html" || a.Artifact.Bytes != 11 {
		t.Fatalf("artifact: %+v", a.Artifact)
	}
}

// Plano 27 (causa raiz do "v2 nunca aparece"): `sed -i`, python, cp... mudam .podium/artifacts/ sem `>` no comando. Antes só o
// redirecionamento era visto e o painel ficava na versão antiga. Agora o daemon confere a pasta depois de cada Bash.
func TestChatRunnerBashSemRedirecaoMudaArtifactDaPasta(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	enviar(t, r, "c1", "bash-artifact:g.html:<h1>um</h1>")
	a := espera(t, ch, "artifact v1", kind(api.ChatArtifact))
	if a.Artifact.Title != "g.html" || a.Artifact.Version != 1 || a.Artifact.SizeClass != api.ArtifactPanel {
		t.Fatalf("v1: %+v", a.Artifact)
	}
	time.Sleep(20 * time.Millisecond) // mtime diferente
	enviar(t, r, "c2", "bash-artifact:g.html:<h1>dois, bem maior</h1>")
	b := espera(t, ch, "artifact v2", func(e api.ChatEvent) bool { return e.Kind == api.ChatArtifact && e.Artifact.Version == 2 })
	if b.Artifact.ID != a.Artifact.ID || b.Artifact.Bytes != int64(len("<h1>dois, bem maior</h1>")) {
		t.Fatalf("v2: %+v", b.Artifact)
	}
	enviar(t, r, "c4", "eco")
	espera(t, ch, "eco", func(e api.ChatEvent) bool {
		return e.Kind == api.ChatMessage && e.Role == "assistant" && strings.Contains(fmt.Sprint(e.Blocks), "eco:eco")
	})
}

func TestChatRunnerBashComRedirecaoEmiteUmaVezSo(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	enviar(t, r, "c1", "bash-redirect")
	enviar(t, r, "c2", "eco")
	n := 0
	for {
		e := espera(t, ch, "fim", func(e api.ChatEvent) bool {
			return e.Kind == api.ChatArtifact || (e.Kind == api.ChatMessage && e.Role == "assistant" && strings.Contains(fmt.Sprint(e.Blocks), "eco:eco"))
		})
		if e.Kind != api.ChatArtifact {
			break
		}
		n++
		if e.Artifact.Version != 1 {
			t.Fatalf("versão fantasma: %+v", e.Artifact)
		}
	}
	if n != 1 {
		t.Fatalf("eventos de artifact = %d, quer 1", n)
	}
}

func TestChatRunnerWriteEmChatNaoAceitaBytes(t *testing.T) {
	t.Parallel()
	r, _ := startHelper(t, nil)
	if _, err := r.Write([]byte("x")); !errors.Is(err, ErrNoTerminal) {
		t.Fatalf("%v", err)
	}
}

func TestChatRunnerAnexoImagemVaiComoBloco(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	_, err := r.Send(api.ChatMessageRequest{ClientID: "i1", Text: "veja", Anexos: []api.ChatAnexo{{Name: "a.png", MediaType: "image/png", Data: "aGVsbG8="}, {Name: "b.pdf", Path: "/tmp/b.pdf"}}})
	if err != nil {
		t.Fatal(err)
	}
	m := espera(t, ch, "msg", func(e api.ChatEvent) bool { return e.Kind == api.ChatMessage && e.Role == "user" })
	if len(m.Blocks) != 2 || m.Blocks[0].Type != api.BlockText || !strings.Contains(m.Blocks[0].Text, "/tmp/b.pdf") || m.Blocks[1].Type != api.BlockImage {
		t.Fatalf("blocos: %+v", m.Blocks)
	}
	for name, req := range map[string]api.ChatMessageRequest{
		"sem client_id": {Text: "x"},
		"vazia":         {ClientID: "v"},
		"tipo ruim":     {ClientID: "t", Anexos: []api.ChatAnexo{{MediaType: "image/bmp", Data: "aGVsbG8="}}},
		"base64 ruim":   {ClientID: "b", Anexos: []api.ChatAnexo{{MediaType: "image/png", Data: "@@@"}}},
	} {
		if _, err := r.Send(req); err == nil {
			t.Fatalf("%s: devia recusar", name)
		}
	}
}

// ---- gravações reais do claude (testdata/chat) ----

func replayRunner(t *testing.T, file string, ask ChatAsker) (*ChatRunner, chan api.ChatEvent) {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("testdata", "chat", file))
	if err != nil {
		t.Fatal(err)
	}
	return startHelper(t, ask, "CHAT_REPLAY="+abs)
}

func coletar(t *testing.T, file string) []api.ChatEvent {
	t.Helper()
	r, ch := replayRunner(t, file, &autoAsker{fakeAsker: *newFakeAsker()})
	enviar(t, r, "c1", "qualquer")
	var evs []api.ChatEvent
	espera(t, ch, "fim", func(e api.ChatEvent) bool {
		evs = append(evs, e)
		return e.Kind == api.ChatTurnEnd && e.Turn >= 1 && !r.Busy() || e.Kind == api.ChatError && e.Error.Fatal
	})
	time.Sleep(100 * time.Millisecond) // eventos que chegam logo depois do turn_end (background)
	back, _, _ := r.Subscribe(0)
	return back
}

func achar(evs []api.ChatEvent, f func(api.ChatEvent) bool) *api.ChatEvent {
	for i := range evs {
		if f(evs[i]) {
			return &evs[i]
		}
	}
	return nil
}

func TestGravacaoTurnoBash(t *testing.T) {
	t.Parallel()
	evs := coletar(t, "turno_bash.ndjson")
	tool := achar(evs, func(e api.ChatEvent) bool { return e.Kind == api.ChatTool && e.Tool.Status == api.ToolOK })
	if tool == nil || tool.Tool.Name != "Bash" || tool.Tool.Output != "oi-podium" || !strings.Contains(string(tool.Tool.Input), "echo oi-podium") {
		t.Fatalf("tool: %+v", tool)
	}
	msg := achar(evs, func(e api.ChatEvent) bool { return e.Kind == api.ChatMessage && e.Role == "assistant" })
	if msg == nil || msg.Blocks[0].Text != "OK" {
		t.Fatalf("message: %+v", msg)
	}
	te := achar(evs, func(e api.ChatEvent) bool { return e.Kind == api.ChatTurnEnd }).TurnEnd
	if !te.OK || te.CostUSD <= 0 || te.OutputTokens == 0 || te.InputTokens == 0 {
		t.Fatalf("turn_end: %+v", te)
	}
}

func TestGravacaoPermissaoComSugestaoEmTextoClaro(t *testing.T) {
	t.Parallel()
	evs := coletar(t, "permissao_permitida.ndjson")
	a := achar(evs, func(e api.ChatEvent) bool { return e.Kind == api.ChatAsk })
	if a == nil || a.Ask.Kind != api.AskPermission || a.Ask.Tool != "Write" || a.Ask.Risk != api.RiscoMedio {
		t.Fatalf("ask: %+v", a)
	}
	if len(a.Ask.Suggestions) != 1 || a.Ask.Suggestions[0].Label != "Aceitar edições automaticamente nesta sessão" || !strings.Contains(string(a.Ask.Suggestions[0].Raw), `"setMode"`) {
		t.Fatalf("sugestões: %+v", a.Ask.Suggestions)
	}
	if achar(evs, func(e api.ChatEvent) bool { return e.Kind == api.ChatAskResolved && e.Resolved.Decision == "aprovar" }) == nil {
		t.Fatal("falta ask_resolved")
	}
	if achar(evs, func(e api.ChatEvent) bool { return e.Kind == api.ChatTool && e.Tool.Status == api.ToolWaiting }) == nil {
		t.Fatal("a ferramenta devia passar por waiting")
	}
}

func TestGravacaoPermissaoNegadaViraToolError(t *testing.T) {
	t.Parallel()
	evs := coletar(t, "permissao_negada.ndjson")
	tool := achar(evs, func(e api.ChatEvent) bool { return e.Kind == api.ChatTool && e.Tool.Status == api.ToolError })
	if tool == nil || tool.Tool.Output != "negado no teste" {
		t.Fatalf("tool: %+v", tool)
	}
}

func TestGravacaoPerguntaEPlano(t *testing.T) {
	t.Parallel()
	evs := coletar(t, "pergunta.ndjson")
	q := achar(evs, func(e api.ChatEvent) bool { return e.Kind == api.ChatAsk && e.Ask.Kind == api.AskQuestion })
	if q == nil || len(q.Ask.Questions) != 1 || len(q.Ask.Questions[0].Options) != 2 || q.Ask.Questions[0].Options[0].Label != "Vermelho" {
		t.Fatalf("pergunta: %+v", q)
	}
	evs = coletar(t, "plano.ndjson")
	p := achar(evs, func(e api.ChatEvent) bool { return e.Kind == api.ChatAsk && e.Ask.Kind == api.AskPlan })
	if p == nil || !strings.Contains(p.Ask.Plan, "d.txt") {
		t.Fatalf("plano: %+v", p)
	}
}

func TestGravacaoInterrupcaoViraTurnEndInterrompido(t *testing.T) {
	t.Parallel()
	evs := coletar(t, "interrupcao_set_model.ndjson")
	te := achar(evs, func(e api.ChatEvent) bool { return e.Kind == api.ChatTurnEnd })
	if te == nil || te.TurnEnd.OK || !te.TurnEnd.Interrupted {
		t.Fatalf("turn_end: %+v", te)
	}
	if achar(evs, func(e api.ChatEvent) bool { return e.Kind == api.ChatError }) != nil {
		t.Fatal("interrupção do dono não é erro")
	}
}

func TestGravacaoBackgroundTrazAListaDeTarefas(t *testing.T) {
	t.Parallel()
	evs := coletar(t, "background.ndjson")
	var contagens []int
	for _, e := range evs {
		if e.Kind == api.ChatBackground {
			contagens = append(contagens, len(e.Background))
		}
	}
	if len(contagens) < 2 || contagens[0] != 1 || contagens[len(contagens)-1] != 0 {
		t.Fatalf("background: %v", contagens)
	}
	b := achar(evs, func(e api.ChatEvent) bool { return e.Kind == api.ChatBackground && len(e.Background) == 1 })
	if b.Background[0].Status != "running" || !strings.Contains(b.Background[0].Description, "Sleep") {
		t.Fatalf("%+v", b.Background)
	}
}

// ---- peças puras ----

func TestVersaoDoClaude(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		out string
		ok  bool
	}{
		{"2.1.332 (Claude Code)", true}, {"2.1.400\n", true}, {"2.2.0", true}, {"3.0.0", true},
		{"2.1.331 (Claude Code)", false}, {"2.0.999", false}, {"1.9.9999", false}, {"lixo", false}, {"", false},
	} {
		err := checarVersaoChat(c.out)
		if (err == nil) != c.ok {
			t.Errorf("%q: err=%v quer ok=%v", c.out, err, c.ok)
		}
		var cu *ChatUnsupportedError
		if err != nil && !errors.As(err, &cu) {
			t.Errorf("%q: erro devia ser ChatUnsupportedError: %T", c.out, err)
		}
	}
}

func TestArtifactClasse(t *testing.T) {
	t.Parallel()
	linhas := func(n int) []byte { return []byte(strings.Repeat("a\n", n-1) + "a") }
	for _, c := range []struct {
		nome   string
		tipo   string
		bytes  int64
		amostr []byte
		quer   string
	}{
		{"imagem 2MB", "image", 2 << 20, nil, "inline"},
		{"imagem 2MB+1", "image", 2<<20 + 1, nil, "panel"},
		{"svg 20KB", "svg", 20 << 10, nil, "inline"},
		{"svg 20KB+1", "svg", 20<<10 + 1, nil, "panel"},
		{"md 60 linhas", "md", 100, linhas(60), "inline"},
		{"md 61 linhas", "md", 100, linhas(61), "panel"},
		{"md 6KB", "md", 6 << 10, linhas(3), "inline"},
		{"md 6KB+1", "md", 6<<10 + 1, linhas(3), "panel"},
		{"html 150 linhas", "html", 100, linhas(150), "inline"},
		{"html 151 linhas", "html", 100, linhas(151), "panel"},
		{"html 12KB", "html", 12 << 10, linhas(3), "inline"},
		{"html 12KB+1", "html", 12<<10 + 1, linhas(3), "panel"},
		{"html com script externo", "html", 100, []byte(`<script src="https://cdn.x/a.js"></script>`), "panel"},
		{"html com script externo //", "html", 100, []byte(`<script type="module" src='//cdn.x/a.js'></script>`), "panel"},
		{"html com script local", "html", 100, []byte(`<script src="a.js"></script><script>1</script>`), "inline"},
	} {
		if g := artifactClasse(c.tipo, c.bytes, c.amostr); g != c.quer {
			t.Errorf("%s: %s, quer %s", c.nome, g, c.quer)
		}
	}
}

func TestArtifactEventoVersaoPainelPegajosoEForaDaPasta(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	est := map[string]*artEstado{}
	p := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(p, []byte("# oi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := artifactEvento(dir, p, est)
	if a == nil || a.Version != 1 || a.SizeClass != "inline" || a.Type != "md" {
		t.Fatalf("%+v", a)
	}
	if err := os.WriteFile(p, []byte(strings.Repeat("linha\n", 80)), 0o644); err != nil {
		t.Fatal(err)
	}
	b := artifactEvento(dir, p, est)
	if b.Version != 2 || b.SizeClass != "panel" || b.ID != a.ID {
		t.Fatalf("%+v", b)
	}
	if err := os.WriteFile(p, []byte("# curto\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if c := artifactEvento(dir, p, est); c.SizeClass != "panel" || c.Version != 3 {
		t.Fatalf("o que já foi ao painel continua no painel: %+v", c)
	}
	fora := filepath.Join(t.TempDir(), "x.html")
	_ = os.WriteFile(fora, []byte("<p>x"), 0o644)
	if artifactEvento(dir, fora, est) != nil {
		t.Fatal("arquivo fora da pasta da sessão não vira artifact")
	}
	if artifactEvento(dir, filepath.Join(dir, "nao-existe.html"), est) != nil {
		t.Fatal("arquivo inexistente não vira artifact")
	}
	if artifactEvento(dir, filepath.Join(dir, "a.go"), est) != nil {
		t.Fatal("extensão que não é prévia não vira artifact")
	}
	// link simbólico para fora da pasta não escapa
	alvo := filepath.Join(t.TempDir(), "segredo.html")
	_ = os.WriteFile(alvo, []byte("<p>s"), 0o644)
	ln := filepath.Join(dir, "ln.html")
	if err := os.Symlink(alvo, ln); err == nil && artifactEvento(dir, ln, est) != nil {
		t.Fatal("link simbólico para fora da pasta não pode virar artifact")
	}
}

func TestAnelLimitesGapEDescarteDeDeltas(t *testing.T) {
	t.Parallel()
	g := newChatRing(5, 1<<20)
	for i := int64(1); i <= 8; i++ {
		g.add(api.ChatEvent{Seq: i, Kind: api.ChatTool})
	}
	evs, gap := g.since(2, 8)
	if gap == nil || gap.OldestSeq != 4 || gap.LastSeq != 8 || len(evs) != 5 {
		t.Fatalf("gap=%+v evs=%d", gap, len(evs))
	}
	if evs, gap := g.since(5, 8); gap != nil || len(evs) != 3 {
		t.Fatalf("sem gap esperado: %+v %d", gap, len(evs))
	}
	if evs, gap := g.since(0, 8); gap != nil || len(evs) != 5 {
		t.Fatalf("cliente novo recebe o anel sem gap: %+v %d", gap, len(evs))
	}
	// limite por bytes
	b := newChatRing(100, 600)
	for i := int64(1); i <= 20; i++ {
		b.add(api.ChatEvent{Seq: i, Kind: api.ChatMessage, Role: "assistant", Blocks: []api.ChatBlock{{Type: "text", Text: strings.Repeat("x", 100)}}})
	}
	if b.bytes > 600 || len(b.entries) < 1 || len(b.entries) > 5 {
		t.Fatalf("limite de bytes: %d bytes, %d entradas", b.bytes, len(b.entries))
	}
	d := newChatRing(100, 1<<20)
	d.add(api.ChatEvent{Seq: 1, Kind: api.ChatTextDelta, Text: "a"})
	d.add(api.ChatEvent{Seq: 2, Kind: api.ChatTool})
	d.add(api.ChatEvent{Seq: 3, Kind: api.ChatTextDelta, Text: "b"})
	d.dropKind(api.ChatTextDelta)
	if len(d.entries) != 1 || d.entries[0].ev.Seq != 2 {
		t.Fatalf("%+v", d.entries)
	}
}

func TestRespostaDoPedido(t *testing.T) {
	t.Parallel()
	in := json.RawMessage(`{"questions":[{"question":"cor?"}]}`)
	got := respostaPedido(canUseTool{ToolName: "AskUserQuestion", Input: in}, queue.Answer{Behavior: "allow", Extra: queue.Extra{Answers: map[string]string{"cor?": "Azul"}}})
	b, _ := json.Marshal(got)
	if !strings.Contains(string(b), `"answers":{"cor?":"Azul"}`) || !strings.Contains(string(b), `"questions"`) || !strings.Contains(string(b), `"behavior":"allow"`) {
		t.Fatalf("%s", b)
	}
	sug := []json.RawMessage{json.RawMessage(`{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"ls"}],"behavior":"allow","destination":"session"}`)}
	got = respostaPedido(canUseTool{ToolName: "Bash", Input: json.RawMessage(`{"command":"ls"}`), Suggestions: sug}, queue.Answer{Behavior: "allow",
		Extra: queue.Extra{UpdatedPermissions: []json.RawMessage{json.RawMessage(`{ "destination":"session", "behavior":"allow", "rules":[{"ruleContent":"ls","toolName":"Bash"}], "type":"addRules" }`)}}})
	b, _ = json.Marshal(got)
	if !strings.Contains(string(b), `"updatedInput":{"command":"ls"}`) || !strings.Contains(string(b), `"updatedPermissions":[`) || !strings.Contains(string(b), `"ruleContent":"ls"`) {
		t.Fatalf("a sugestão do próprio pedido (mesmo valor, outra ordem/espaços) devia passar: %s", b)
	}
	got = respostaPedido(canUseTool{}, queue.Answer{Behavior: "deny"})
	if got["behavior"] != "deny" || got["message"] == "" {
		t.Fatalf("negar sem mensagem devia ter texto padrão: %+v", got)
	}
	if got := respostaPedido(canUseTool{}, queue.Answer{}); got["behavior"] != "deny" {
		t.Fatalf("resposta vazia nunca vira allow: %+v", got)
	}
}

func TestSaidaDeFerramentaMascaraECorta(t *testing.T) {
	t.Parallel()
	in := shrinkInput(json.RawMessage(`{"content":"`+strings.Repeat("a", 5000)+` sk-abcdefghijklmnopqrstuvwxyz0123"}`), 100)
	if len(in) > 400 || strings.Contains(string(in), "sk-abcdef") {
		t.Fatalf("input não foi cortado/mascarado: %d %s", len(in), in)
	}
	if s, cut := cortaChat(strings.Repeat("é", 10), 5); !cut || !strings.HasSuffix(s, "…") {
		t.Fatalf("%q %v", s, cut)
	}
}

// Defeito nomeado (revisão 67C): o daemon repassava updated_permissions sem conferir. Um cliente com o token do dono podia mandar
// setMode bypassPermissions ou um addRules/destino mais largo e a sessão (e a conta) passava a pular a fila, a política da mãe e o
// risco alto. Só vale o que for igual a uma permission_suggestion DO PRÓPRIO pedido.
func TestPermitirSempreSoAceitaSugestaoDoProprioPedido(t *testing.T) {
	t.Parallel()
	sug := []json.RawMessage{
		json.RawMessage(`{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"ls"}],"behavior":"allow","destination":"session"}`),
	}
	casos := []struct {
		nome   string
		pedido string
		passa  bool
	}{
		{"igual à sugestão", `{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"ls"}],"behavior":"allow","destination":"session"}`, true},
		{"setMode bypassPermissions", `{"type":"setMode","mode":"bypassPermissions","destination":"userSettings"}`, false},
		{"destino mais largo que o sugerido", `{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"ls"}],"behavior":"allow","destination":"userSettings"}`, false},
		{"regra mais ampla que a sugerida", `{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"*"}],"behavior":"allow","destination":"session"}`, false},
		{"JSON inválido", `{nope`, false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got := respostaPedido(canUseTool{ToolName: "Bash", Input: json.RawMessage(`{"command":"ls"}`), Suggestions: sug},
				queue.Answer{Behavior: "allow", Extra: queue.Extra{UpdatedPermissions: []json.RawMessage{json.RawMessage(c.pedido)}}})
			_, tem := got["updatedPermissions"]
			if tem != c.passa || got["behavior"] != "allow" {
				t.Fatalf("passa=%v esperado=%v (o pedido segue permitido uma vez): %+v", tem, c.passa, got)
			}
		})
	}
	// sem nenhuma sugestão no pedido, nada passa
	got := respostaPedido(canUseTool{ToolName: "Bash", Input: json.RawMessage(`{}`)}, queue.Answer{Behavior: "allow", Extra: queue.Extra{UpdatedPermissions: sug}})
	if _, tem := got["updatedPermissions"]; tem {
		t.Fatalf("sem sugestões no pedido não grava regra: %+v", got)
	}
}

func esperaModo(t *testing.T, r *ChatRunner, quer string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if r.PermissionMode() == quer {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("PermissionMode = %q, queria %q", r.PermissionMode(), quer)
}

func TestChatRunnerModoDePermissaoVemDoInitETrocaPelaAPI(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, newFakeAsker(), "CHAT_PERM=bypassPermissions")
	if r.PermissionMode() != "" {
		t.Fatalf("antes do init o modo devia estar vazio, veio %q", r.PermissionMode())
	}
	enviar(t, r, "c1", "oi")
	espera(t, ch, "fim do turno", kind(api.ChatTurnEnd))
	if r.PermissionMode() != "bypassPermissions" {
		t.Fatalf("o modo do init devia ser bypassPermissions, veio %q", r.PermissionMode())
	}
	if err := r.SetPermissionMode("plan"); err != nil {
		t.Fatal(err)
	}
	esperaModo(t, r, "plan")
}

func TestChatRunnerRecusaDoClaudeNaoMudaOModo(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, newFakeAsker(), "CHAT_PERM=default", "CHAT_SEM_BYPASS=1")
	enviar(t, r, "c1", "oi")
	espera(t, ch, "fim do turno", kind(api.ChatTurnEnd))
	err := r.SetPermissionMode("bypassPermissions")
	if err == nil || !strings.Contains(err.Error(), "bypass não liberado") {
		t.Fatalf("devia devolver a causa do claude, veio %v", err)
	}
	if r.PermissionMode() != "default" {
		t.Fatalf("o modo não podia mudar na recusa: %q", r.PermissionMode())
	}
}
