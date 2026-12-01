package fake

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Testes do chat do fake (plano 67a): o 67b desenha em cima disto, então cada fluxo precisa se comportar como o daemon real.

func chatServer(t *testing.T, delay time.Duration) (*httptest.Server, *Server) {
	t.Helper()
	f := New(Options{Token: testToken, Version: "teste", ChatDelay: delay})
	ts := httptest.NewServer(f.Handler())
	t.Cleanup(ts.Close)
	return ts, f
}

func novaSessaoChat(t *testing.T, ts *httptest.Server, prompt string) string {
	t.Helper()
	r := call(t, ts, "POST", "/v1/sessions", testToken, api.CreateSessionRequest{Title: "Chat", Area: api.AreaPessoal, Agent: api.AgentClaude,
		Model: "m", Effort: api.EffortLow, Account: "principal", Folder: "/tmp/x", Mode: api.ModeChat, Prompt: prompt}, nil)
	if r.status != 201 {
		t.Fatalf("criar chat = %d %s", r.status, r.body)
	}
	o := obj(t, r)
	if o["mode"] != api.ModeChat {
		t.Fatalf("mode = %v, quer chat", o["mode"])
	}
	return o["id"].(string)
}

func msg(t *testing.T, ts *httptest.Server, sid, clientID, texto string) api.ChatMessageResponse {
	t.Helper()
	r := call(t, ts, "POST", "/v1/sessions/"+sid+"/messages", testToken, api.ChatMessageRequest{ClientID: clientID, Text: texto}, nil)
	if r.status != 202 {
		t.Fatalf("messages = %d %s", r.status, r.body)
	}
	var out api.ChatMessageResponse
	_ = json.Unmarshal(r.body, &out)
	return out
}

func eventos(f *Server, sid string) []api.ChatEvent {
	c := f.chatDe(sid)
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]api.ChatEvent(nil), c.events...)
}

func conta(evs []api.ChatEvent, kind string) int {
	n := 0
	for _, e := range evs {
		if e.Kind == kind {
			n++
		}
	}
	return n
}

func esperar(t *testing.T, f *Server, sid, o string, ok func([]api.ChatEvent) bool) []api.ChatEvent {
	t.Helper()
	fim := time.Now().Add(8 * time.Second)
	for time.Now().Before(fim) {
		if evs := eventos(f, sid); ok(evs) {
			return evs
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("esperando %s: não aconteceu em 8s (eventos: %d)", o, len(eventos(f, sid)))
	return nil
}

func filaPendente(t *testing.T, ts *httptest.Server, sid string) []api.QueueItem {
	t.Helper()
	var l struct {
		Items []api.QueueItem `json:"items"`
	}
	r := call(t, ts, "GET", "/v1/queue?status=pendente", testToken, nil, nil)
	_ = json.Unmarshal(r.body, &l)
	var out []api.QueueItem
	for _, q := range l.Items {
		if q.SessionID == sid {
			out = append(out, q)
		}
	}
	return out
}

func statusDe(t *testing.T, ts *httptest.Server, sid string) string {
	t.Helper()
	return obj(t, call(t, ts, "GET", "/v1/sessions/"+sid, testToken, nil, nil))["status"].(string)
}

// A conversa completa passa por tudo que o app precisa desenhar, decidindo os três cartões como o dono faria.
func TestChatConversaCompleta(t *testing.T) {
	ts, f := chatServer(t, -1)
	sid := novaSessaoChat(t, ts, "Faça o roteiro completo")
	decididos := map[string]bool{}
	fim := time.Now().Add(10 * time.Second)
	for time.Now().Before(fim) && conta(eventos(f, sid), api.ChatTurnEnd) == 0 {
		for _, q := range filaPendente(t, ts, sid) {
			if decididos[q.ID] {
				continue
			}
			decididos[q.ID] = true
			body := api.DecideRequest{Decision: api.DecisaoAprovar}
			if q.Kind == api.QueuePergunta {
				body.Answers = map[string]string{"Qual abordagem seguimos para o histórico?": "jsonl do claude", "Quais telas entram na v1?": "Desktop, Artifacts"}
			}
			if r := call(t, ts, "POST", "/v1/queue/"+q.ID+"/decide", testToken, body, nil); r.status != 200 {
				t.Fatalf("decidir %s = %d %s", q.Kind, r.status, r.body)
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	evs := esperar(t, f, sid, "turn_end", func(e []api.ChatEvent) bool { return conta(e, api.ChatTurnEnd) == 1 })
	for kind, min := range map[string]int{api.ChatTurnStart: 1, api.ChatMessage: 2, api.ChatTextDelta: 3, api.ChatThinking: 1, api.ChatTool: 8,
		api.ChatAsk: 3, api.ChatAskResolved: 3, api.ChatArtifact: 4, api.ChatBackground: 2, api.ChatCompact: 1} {
		if n := conta(evs, kind); n < min {
			t.Errorf("%s: %d eventos, quer >= %d", kind, n, min)
		}
	}
	asks := map[string]bool{}
	var inline, panel bool
	for i, e := range evs {
		if e.Seq != int64(i+1) {
			t.Fatalf("seq não é contínuo: posição %d tem seq %d", i, e.Seq)
		}
		if e.Ask != nil {
			asks[e.Ask.Kind] = true
		}
		if e.Artifact != nil {
			inline = inline || e.Artifact.SizeClass == api.ArtifactInline
			panel = panel || e.Artifact.SizeClass == api.ArtifactPanel
		}
	}
	if !asks[api.AskPermission] || !asks[api.AskQuestion] || !asks[api.AskPlan] {
		t.Errorf("cartões = %v, quer permission, question e plan", asks)
	}
	if !inline || !panel {
		t.Errorf("artifacts: inline=%v panel=%v, quer os dois", inline, panel)
	}
	if last := evs[len(evs)-1]; last.Kind != api.ChatTurnEnd || last.TurnEnd == nil || !last.TurnEnd.OK || last.TurnEnd.Interrupted {
		t.Errorf("último evento = %+v, quer turn_end ok", last)
	}
	if got := statusDe(t, ts, sid); got != api.StatusParada {
		t.Errorf("status ao fim = %s, quer parada", got)
	}
}

// Pedido sem prazo: o cartão fica pendente e o turno parado esperando, a sessão em "precisa de você", até a decisão chegar.
// Decidir de novo igual é idempotente; decidir diferente é conflito.
func TestChatPermissaoEsperaSemPrazoEDecisaoIdempotente(t *testing.T) {
	ts, f := chatServer(t, -1)
	sid := novaSessaoChat(t, ts, "preciso de permissão")
	esperar(t, f, sid, "ask", func(e []api.ChatEvent) bool { return conta(e, api.ChatAsk) == 1 })
	time.Sleep(300 * time.Millisecond)
	if conta(eventos(f, sid), api.ChatTurnEnd) != 0 {
		t.Fatal("o turno acabou sem decisão")
	}
	if got := statusDe(t, ts, sid); got != api.StatusPrecisaVoce {
		t.Errorf("status = %s, quer precisa_voce", got)
	}
	p := filaPendente(t, ts, sid)
	if len(p) != 1 || p[0].Kind != api.QueueAprovacao || p[0].ExpiresAt != nil {
		t.Fatalf("fila = %+v, quer 1 aprovação sem expires_at", p)
	}
	dec := func(d string) resp {
		return call(t, ts, "POST", "/v1/queue/"+p[0].ID+"/decide", testToken, api.DecideRequest{Decision: d}, nil)
	}
	if r := dec(api.DecisaoAprovar); r.status != 200 {
		t.Fatalf("aprovar = %d %s", r.status, r.body)
	}
	if r := dec(api.DecisaoAprovar); r.status != 200 {
		t.Errorf("aprovar de novo = %d, quer 200 (idempotente)", r.status)
	}
	if r := dec(api.DecisaoNegar); r.status != 409 {
		t.Errorf("negar depois de aprovar = %d, quer 409", r.status)
	}
	evs := esperar(t, f, sid, "turn_end", func(e []api.ChatEvent) bool { return conta(e, api.ChatTurnEnd) == 1 })
	if n := conta(evs, api.ChatAskResolved); n != 1 {
		t.Errorf("ask_resolved = %d, quer 1 (a decisão repetida não gera outro)", n)
	}
}

func TestChatNegarVoltaAoAgente(t *testing.T) {
	ts, f := chatServer(t, -1)
	sid := novaSessaoChat(t, ts, "preciso de permissão")
	esperar(t, f, sid, "ask", func(e []api.ChatEvent) bool { return conta(e, api.ChatAsk) == 1 })
	q := filaPendente(t, ts, sid)[0]
	call(t, ts, "POST", "/v1/queue/"+q.ID+"/decide", testToken, api.DecideRequest{Decision: api.DecisaoNegar, Note: "use o make"}, nil)
	evs := esperar(t, f, sid, "turn_end", func(e []api.ChatEvent) bool { return conta(e, api.ChatTurnEnd) == 1 })
	if conta(evs, api.ChatTool) != 0 {
		t.Error("o comando negado rodou")
	}
	var achou bool
	for _, e := range evs {
		if e.Role == "assistant" && strings.Contains(e.Blocks[0].Text, "use o make") {
			achou = true
		}
	}
	if !achou {
		t.Error("a nota da negação não chegou ao agente")
	}
}

func TestChatPerguntaExigeAnswers(t *testing.T) {
	ts, f := chatServer(t, -1)
	sid := novaSessaoChat(t, ts, "tenho uma pergunta")
	esperar(t, f, sid, "ask", func(e []api.ChatEvent) bool { return conta(e, api.ChatAsk) == 1 })
	q := filaPendente(t, ts, sid)[0]
	if q.Kind != api.QueuePergunta {
		t.Fatalf("kind = %s, quer pergunta", q.Kind)
	}
	if r := call(t, ts, "POST", "/v1/queue/"+q.ID+"/decide", testToken, api.DecideRequest{Decision: api.DecisaoAprovar}, nil); r.status != 400 {
		t.Errorf("aprovar sem answers = %d, quer 400", r.status)
	}
	if r := call(t, ts, "POST", "/v1/queue/"+q.ID+"/decide", testToken,
		api.DecideRequest{Decision: api.DecisaoAprovar, Answers: map[string]string{"Qual abordagem seguimos para o histórico?": "Tabela própria"}}, nil); r.status != 200 {
		t.Fatalf("aprovar com answers = %d %s", r.status, r.body)
	}
	evs := esperar(t, f, sid, "turn_end", func(e []api.ChatEvent) bool { return conta(e, api.ChatTurnEnd) == 1 })
	if !strings.Contains(evs[len(evs)-2].Blocks[0].Text, "Tabela própria") {
		t.Errorf("a resposta não voltou ao agente: %+v", evs[len(evs)-2])
	}
}

// Interromper no meio do turno: a resposta só vem depois do turn_end interrompido; sem turno devolve false.
func TestChatInterromperNoMeio(t *testing.T) {
	ts, f := chatServer(t, 20*time.Millisecond)
	sid := novaSessaoChat(t, ts, "resposta lenta")
	esperar(t, f, sid, "text_delta", func(e []api.ChatEvent) bool { return conta(e, api.ChatTextDelta) >= 2 })
	r := call(t, ts, "POST", "/v1/sessions/"+sid+"/interrupt", testToken, nil, nil)
	if r.status != 200 || !strings.Contains(string(r.body), `"interrupted":true`) {
		t.Fatalf("interrupt = %d %s", r.status, r.body)
	}
	evs := eventos(f, sid)
	last := evs[len(evs)-1]
	if last.Kind != api.ChatTurnEnd || last.TurnEnd == nil || !last.TurnEnd.Interrupted || last.TurnEnd.OK {
		t.Errorf("a resposta voltou antes do turn_end interrompido: %+v", last)
	}
	if got := statusDe(t, ts, sid); got != api.StatusParada {
		t.Errorf("status = %s, quer parada", got)
	}
	r = call(t, ts, "POST", "/v1/sessions/"+sid+"/interrupt", testToken, nil, nil)
	if r.status != 200 || !strings.Contains(string(r.body), `"interrupted":false`) {
		t.Errorf("interrupt sem turno = %d %s, quer interrupted:false", r.status, r.body)
	}
}

func TestChatInterromperLiberaPedidoPendente(t *testing.T) {
	ts, f := chatServer(t, -1)
	sid := novaSessaoChat(t, ts, "preciso de permissão")
	esperar(t, f, sid, "ask", func(e []api.ChatEvent) bool { return conta(e, api.ChatAsk) == 1 })
	q := filaPendente(t, ts, sid)[0]
	if r := call(t, ts, "POST", "/v1/sessions/"+sid+"/interrupt", testToken, nil, nil); r.status != 200 {
		t.Fatalf("interrupt = %d %s", r.status, r.body)
	}
	if left := filaPendente(t, ts, sid); len(left) != 0 {
		t.Errorf("o pedido %s continuou na fila depois do interrupt", q.ID)
	}
	if r := call(t, ts, "POST", "/v1/queue/"+q.ID+"/decide", testToken, api.DecideRequest{Decision: api.DecisaoAprovar}, nil); r.status != 409 {
		t.Errorf("aprovar pedido interrompido = %d, quer 409", r.status)
	}
}

// Mensagem durante o turno entra na fila e roda depois, em outro turno; client_id repetido não duplica.
func TestChatMensagemDuranteOTurnoEClientID(t *testing.T) {
	ts, f := chatServer(t, 20*time.Millisecond)
	sid := novaSessaoChat(t, ts, "resposta lenta")
	esperar(t, f, sid, "text_delta", func(e []api.ChatEvent) bool { return conta(e, api.ChatTextDelta) >= 1 })
	if m := msg(t, ts, sid, "c-1", "segue para o próximo"); !m.Queued || m.Duplicate {
		t.Fatalf("durante o turno = %+v, quer queued", m)
	}
	if m := msg(t, ts, sid, "c-1", "segue para o próximo"); !m.Duplicate {
		t.Errorf("repetida = %+v, quer duplicate", m)
	}
	call(t, ts, "POST", "/v1/sessions/"+sid+"/interrupt", testToken, nil, nil)
	evs := esperar(t, f, sid, "segundo turno", func(e []api.ChatEvent) bool { return conta(e, api.ChatTurnEnd) == 2 })
	users := 0
	for _, e := range evs {
		if e.Kind == api.ChatMessage && e.Role == "user" && e.Blocks[0].Text == "segue para o próximo" {
			users++
		}
	}
	if users != 1 {
		t.Errorf("mensagem do dono apareceu %d vezes, quer 1", users)
	}
	if last := evs[len(evs)-1]; !last.TurnEnd.OK || last.Turn != 2 {
		t.Errorf("segundo turno = %+v, quer ok no turno 2", last)
	}
}

func TestChatValidaMensagem(t *testing.T) {
	ts, _ := chatServer(t, -1)
	sid := novaSessaoChat(t, ts, "")
	casos := map[string]any{
		"sem client_id":    api.ChatMessageRequest{Text: "oi"},
		"client_id enorme": api.ChatMessageRequest{ClientID: strings.Repeat("x", 101), Text: "oi"},
		"vazia":            api.ChatMessageRequest{ClientID: "a", Text: "  "},
		"imagem inválida":  api.ChatMessageRequest{ClientID: "b", Anexos: []api.ChatAnexo{{MediaType: "image/png", Data: "isto não é base64!"}}},
		"tipo inválido":    api.ChatMessageRequest{ClientID: "c", Anexos: []api.ChatAnexo{{MediaType: "image/bmp", Data: "AAAA"}}},
	}
	for nome, b := range casos {
		if r := call(t, ts, "POST", "/v1/sessions/"+sid+"/messages", testToken, b, nil); r.status != 400 {
			t.Errorf("%s = %d, quer 400", nome, r.status)
		}
	}
	png := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="
	if r := call(t, ts, "POST", "/v1/sessions/"+sid+"/messages", testToken,
		api.ChatMessageRequest{ClientID: "d", Anexos: []api.ChatAnexo{{MediaType: "image/png", Data: png}}}, nil); r.status != 202 {
		t.Errorf("imagem válida sem texto = %d %s, quer 202", r.status, r.body)
	}
}

// Troca de modo: só parada; repetir é idempotente; /stream e terminal não servem a sessão chat.
func TestChatModoEIsolamentoDosCanais(t *testing.T) {
	ts, f := chatServer(t, 20*time.Millisecond)
	sid := novaSessaoChat(t, ts, "")
	modo := func(m string) resp {
		return call(t, ts, "POST", "/v1/sessions/"+sid+"/mode", testToken, api.ModeRequest{Mode: m}, nil)
	}
	if r := call(t, ts, "GET", "/v1/sessions/"+sid+"/stream", testToken, nil, nil); r.status != 409 || !strings.Contains(string(r.body), api.CodeSessionChat) {
		t.Errorf("/stream em chat = %d %s, quer 409 session_in_chat_mode", r.status, r.body)
	}
	if r := modo("chat"); r.status != 200 {
		t.Errorf("repetir chat = %d, quer 200", r.status)
	}
	if r := modo("voo"); r.status != 400 {
		t.Errorf("modo inválido = %d, quer 400", r.status)
	}
	msg(t, ts, sid, "m1", "resposta lenta")
	esperar(t, f, sid, "turno", func(e []api.ChatEvent) bool { return conta(e, api.ChatTextDelta) >= 1 })
	if r := modo("terminal"); r.status != 409 || !strings.Contains(string(r.body), api.CodeSessionBusy) {
		t.Errorf("trocar com turno rodando = %d %s, quer 409 session_busy", r.status, r.body)
	}
	call(t, ts, "POST", "/v1/sessions/"+sid+"/interrupt", testToken, nil, nil)
	if r := modo("terminal"); r.status != 200 || obj(t, r)["mode"] != api.ModeTerminal {
		t.Fatalf("voltar ao terminal = %d %s", r.status, r.body)
	}
	if r := call(t, ts, "POST", "/v1/sessions/"+sid+"/messages", testToken, api.ChatMessageRequest{ClientID: "z", Text: "oi"}, nil); r.status != 409 {
		t.Errorf("/messages em terminal = %d, quer 409", r.status)
	}
	// Codex não tem chat
	r := call(t, ts, "POST", "/v1/sessions", testToken, api.CreateSessionRequest{Title: "x", Area: api.AreaPessoal, Agent: api.AgentCodex,
		Model: "m", Effort: api.EffortLow, Account: "principal", Folder: "/tmp/x", Mode: api.ModeChat}, nil)
	if r.status != 400 {
		t.Errorf("codex com mode chat = %d, quer 400", r.status)
	}
	// o seed é terminal
	var l struct {
		Items []api.Session `json:"items"`
	}
	_ = json.Unmarshal(call(t, ts, "GET", "/v1/sessions", testToken, nil, nil).body, &l)
	for _, x := range l.Items {
		if x.Mode == "" {
			t.Errorf("sessão %s sem mode", x.ID)
		}
	}
}

func TestChatInputViraMensagem(t *testing.T) {
	ts, f := chatServer(t, -1)
	sid := novaSessaoChat(t, ts, "")
	if r := call(t, ts, "POST", "/v1/sessions/"+sid+"/input", testToken, api.InputRequest{Text: "olá pelo input"}, nil); r.status != 202 {
		t.Fatalf("input = %d %s", r.status, r.body)
	}
	evs := esperar(t, f, sid, "turn_end", func(e []api.ChatEvent) bool { return conta(e, api.ChatTurnEnd) == 1 })
	if evs[0].Role != "user" || evs[0].Blocks[0].Text != "olá pelo input" {
		t.Errorf("primeiro evento = %+v, quer a mensagem do dono", evs[0])
	}
}

// Reconexão: since dentro do anel repete só o que faltou; since de um daemon que reiniciou (maior que o último) ou fora do anel vem como gap.
func TestChatReplayEGap(t *testing.T) {
	ts, f := chatServer(t, -1)
	sid := novaSessaoChat(t, ts, "oi")
	evs := esperar(t, f, sid, "turn_end", func(e []api.ChatEvent) bool { return conta(e, api.ChatTurnEnd) == 1 })
	last := evs[len(evs)-1].Seq
	c := f.chatDe(sid)

	past, ch := c.assinar(last - 2)
	c.desassinar(ch)
	if len(past) != 2 || past[0].Seq != last-1 || past[1].Seq != last {
		t.Errorf("replay = %+v, quer os 2 últimos", past)
	}
	past, ch = c.assinar(last + 50)
	c.desassinar(ch)
	if len(past) != 1 || past[0].Kind != api.ChatGap || past[0].Gap.LastSeq != last {
		t.Errorf("since futuro = %+v, quer gap", past)
	}
	c.mu.Lock()
	c.events = c.events[3:] // simula o anel que já descartou o começo
	c.mu.Unlock()
	past, ch = c.assinar(1)
	c.desassinar(ch)
	if len(past) != 1 || past[0].Kind != api.ChatGap || past[0].Gap.OldestSeq != 4 {
		t.Errorf("since fora do anel = %+v, quer gap com oldest_seq 4", past)
	}
	past, ch = c.assinar(0) // sem since: só o ao vivo
	c.desassinar(ch)
	if len(past) != 0 {
		t.Errorf("sem since = %d eventos, quer 0", len(past))
	}
}

func TestChatWebSocketRecebeAoVivoEExigeToken(t *testing.T) {
	ts, f := chatServer(t, -1)
	sid := novaSessaoChat(t, ts, "")
	if c, resp, err := wsDial(t, ts, "/v1/sessions/"+sid+"/chat", ""); err == nil {
		c.CloseNow()
		t.Error("o /chat aceitou sem token")
	} else if resp == nil || resp.StatusCode != 401 {
		t.Errorf("sem token: resp = %v", resp)
	}
	c, _, err := wsDial(t, ts, "/v1/sessions/"+sid+"/chat?since=0", testToken)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	msg(t, ts, sid, "ws-1", "oi")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var kinds []string
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("lendo o WS: %v (recebi %v)", err, kinds)
		}
		var e api.ChatEvent
		if json.Unmarshal(data, &e) != nil {
			t.Fatalf("evento inválido: %s", data)
		}
		kinds = append(kinds, e.Kind)
		if e.Kind == api.ChatTurnEnd {
			break
		}
	}
	if kinds[0] != api.ChatMessage || kinds[1] != api.ChatTurnStart {
		t.Errorf("ordem = %v, quer message, turn_start, ...", kinds)
	}
	// reconectar com since=0 não repete o passado; since=1 repete do 2 em diante
	c2, _, err := wsDial(t, ts, "/v1/sessions/"+sid+"/chat?since=1", testToken)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.CloseNow()
	_, data, err := c2.Read(ctx)
	var e api.ChatEvent
	if err != nil || json.Unmarshal(data, &e) != nil || e.Seq != 2 {
		t.Errorf("primeiro evento do replay = %s (%v), quer seq 2", data, err)
	}
	_ = websocket.StatusNormalClosure
	_ = f
}

func TestChatConversationPagina(t *testing.T) {
	ts, f := chatServer(t, -1)
	sid := novaSessaoChat(t, ts, "oi")
	esperar(t, f, sid, "turn_end", func(e []api.ChatEvent) bool { return conta(e, api.ChatTurnEnd) == 1 })
	var h api.ChatHistory
	r := call(t, ts, "GET", "/v1/sessions/"+sid+"/conversation?limit=2", testToken, nil, nil)
	if r.status != 200 || json.Unmarshal(r.body, &h) != nil || len(h.Events) != 2 || h.Before == "" {
		t.Fatalf("página = %d %s, quer 2 eventos e cursor", r.status, r.body)
	}
	for _, e := range h.Events {
		if e.Kind == api.ChatTextDelta {
			t.Error("o histórico trouxe text_delta: deveria trazer só o consolidado")
		}
	}
	var h2 api.ChatHistory
	r = call(t, ts, "GET", "/v1/sessions/"+sid+"/conversation?limit=50&before="+h.Before, testToken, nil, nil)
	if r.status != 200 || json.Unmarshal(r.body, &h2) != nil || len(h2.Events) == 0 || h2.Events[len(h2.Events)-1].Seq >= h.Events[0].Seq {
		t.Errorf("página anterior = %s, quer eventos anteriores ao cursor", r.body)
	}
	if r := call(t, ts, "GET", "/v1/sessions/"+sid+"/conversation?before=abc", testToken, nil, nil); r.status != 400 {
		t.Errorf("cursor inválido = %d, quer 400", r.status)
	}
}

func TestChatSeedOptIn(t *testing.T) {
	if f := New(Options{Token: testToken}); f.chatDe(IDChat) != nil {
		t.Error("o seed padrão não deve ter sessão de chat (contagens dos outros testes)")
	}
	f := New(Options{Token: testToken, ChatSeed: true, ChatDelay: -1})
	if f.chatDe(IDChat) == nil {
		t.Fatal("ChatSeed não criou a sessão de chat")
	}
	esperar(t, f, IDChat, "ask do seed", func(e []api.ChatEvent) bool { return conta(e, api.ChatAsk) >= 1 })
}

// Plano 88: o PATCH do fake tem as mesmas recusas do daemon (o app e os e2e dependem do contrato).
func TestChatPatchTrocaModeloEEsforco(t *testing.T) {
	ts, f := chatServer(t, 20*time.Millisecond)
	sid := novaSessaoChat(t, ts, "")
	patch := func(body string) resp {
		return call(t, ts, "PATCH", "/v1/sessions/"+sid, testToken, json.RawMessage(body), nil)
	}
	if r := patch(`{"effort":"xhigh"}`); r.status != 200 || !strings.Contains(string(r.body), `"effort":"xhigh"`) {
		t.Fatalf("trocar esforço = %d %s, quer 200 com xhigh", r.status, r.body)
	}
	if r := patch(`{"model":"claude-opus-5-5"}`); r.status != 200 || !strings.Contains(string(r.body), `"model":"claude-opus-5-5"`) {
		t.Fatalf("trocar modelo = %d %s, quer 200 com opus", r.status, r.body)
	}
	for nome, corpo := range map[string]string{
		"corpo vazio":        `{}`,
		"modelo fora":        `{"model":"gpt-5.5"}`, // existe no catálogo, mas é do Codex: a sessão é Claude
		"modelo inventado":   `{"model":"claude-nao-existe"}`,
		"esforço inválido":   `{"effort":"altissimo"}`,
		"campo desconhecido": `{"modelo":"x"}`,
	} {
		if r := patch(corpo); r.status != 400 {
			t.Errorf("%s = %d %s, quer 400", nome, r.status, r.body)
		}
	}
	if r := call(t, ts, "PATCH", "/v1/sessions/nao-existe", testToken, json.RawMessage(`{"effort":"low"}`), nil); r.status != 404 {
		t.Errorf("sessão inexistente = %d, quer 404", r.status)
	}
	msg(t, ts, sid, "m1", "resposta lenta")
	esperar(t, f, sid, "turno", func(e []api.ChatEvent) bool { return conta(e, api.ChatTextDelta) >= 1 })
	// plano 103 (mudou de propósito: antes 409 session_busy): com turno rodando o modelo troca já e o esforço fica agendado
	r := patch(`{"model":"claude-sonnet-5-5","effort":"low"}`)
	if r.status != 200 || !strings.Contains(string(r.body), `"model":"claude-sonnet-5-5"`) || !strings.Contains(string(r.body), `"pending_change":{"effort":"low"}`) || !strings.Contains(string(r.body), `"effort":"xhigh"`) {
		t.Errorf("trocar com turno rodando = %d %s, quer 200 com modelo novo, esforço xhigh e pending_change low", r.status, r.body)
	}
	if r := patch(`{"effort":"xhigh"}`); r.status != 200 { // repetir o valor atual é idempotente, mesmo trabalhando
		t.Errorf("repetir o valor atual = %d, quer 200", r.status)
	}
}

// Plano 14: o fake aceita effort=max no PATCH (o catálogo declara max para os modelos 5.5) e recusa nível desconhecido.
func TestChatPatchAceitaMaxERecusaNivelDesconhecido(t *testing.T) {
	ts, _ := chatServer(t, 20*time.Millisecond)
	sid := novaSessaoChat(t, ts, "")
	patch := func(body string) resp {
		return call(t, ts, "PATCH", "/v1/sessions/"+sid, testToken, json.RawMessage(body), nil)
	}
	if r := patch(`{"effort":"max"}`); r.status != 200 || !strings.Contains(string(r.body), `"effort":"max"`) {
		t.Fatalf("trocar para max = %d %s", r.status, r.body)
	}
	if r := patch(`{"effort":"ultra"}`); r.status != 400 {
		t.Fatalf("effort ultra = %d, quer 400", r.status)
	}
}
