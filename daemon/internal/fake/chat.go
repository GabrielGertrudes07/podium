package fake

// Chat do fake (plano 67a): uma sessão com mode "chat" conversa por um roteiro, sem agente nenhum. O roteiro cobre tudo que o
// app precisa desenhar: texto em streaming, pensamento, leituras seguidas, Edit com diff, Bash, os três cartões de decisão
// (permissão, pergunta, plano), artifact pequeno e grande, tarefa em segundo plano e compactação. Mensagem, interrupção e
// decisão mudam o estado como no daemon real. Nada aqui lê ou grava disco.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/artifact"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
)

// IDChat é a sessão de chat do seed (só com Options.ChatSeed, PODIUM_FAKE_CHAT=1): abre já com a conversa completa.
const IDChat = "019357a0-0000-7000-8000-000000000c01"

const (
	chatRingMax    = 2000
	chatImagemMax  = 5 << 20
	chatClientIDMx = 100
)

type fakeAsk struct {
	decisao chan chatDecisao
}

type chatDecisao struct {
	decision string
	by       string
	req      api.DecideRequest
}

type fakeChat struct {
	mu        sync.Mutex
	sid       string
	events    []api.ChatEvent
	seq       int64
	subs      map[chan api.ChatEvent]struct{}
	turn      int
	running   bool
	stop      chan struct{} // fechado = interromper o turno atual
	done      chan struct{} // fechado quando o turno atual acaba
	clientIDs map[string]bool
	fila      []api.ChatMessageRequest
	asks      map[string]*fakeAsk
	versoes   map[string]int
	delay     time.Duration
	filaVer   int64 // plano 92: versão do retrato da fila (o ChatQueueEvent)
}

func (s *Server) chatDelay() time.Duration {
	if s.opts.ChatDelay != 0 {
		if s.opts.ChatDelay < 0 {
			return 0
		}
		return s.opts.ChatDelay
	}
	return 35 * time.Millisecond
}

// chatDe devolve o chat da sessão (nil se ela não está em modo chat). Chamar com Server.mu seguro ou não: só lê o mapa sob chatsMu.
func (s *Server) chatDe(id string) *fakeChat {
	s.chatsMu.Lock()
	defer s.chatsMu.Unlock()
	return s.chats[id]
}

func (s *Server) novoChat(id string) *fakeChat {
	s.chatsMu.Lock()
	defer s.chatsMu.Unlock()
	if s.chats == nil {
		s.chats = map[string]*fakeChat{}
	}
	if c := s.chats[id]; c != nil {
		return c
	}
	c := &fakeChat{sid: id, subs: map[chan api.ChatEvent]struct{}{}, clientIDs: map[string]bool{}, asks: map[string]*fakeAsk{},
		versoes: map[string]int{}, delay: s.chatDelay()}
	s.chats[id] = c
	return c
}

// ---- anel e assinantes ----

func (c *fakeChat) emit(ev api.ChatEvent) api.ChatEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	ev.Seq, ev.TS = c.seq, api.NowUTC()
	if ev.Turn == 0 && c.running {
		ev.Turn = c.turn
	}
	c.events = append(c.events, ev)
	if len(c.events) > chatRingMax {
		c.events = append([]api.ChatEvent(nil), c.events[len(c.events)-chatRingMax:]...)
	}
	for ch := range c.subs {
		select {
		case ch <- ev:
		default: // assinante lento: solta (ele reconecta com ?since)
			delete(c.subs, ch)
			close(ch)
		}
	}
	return ev
}

// assinar devolve o que o cliente perdeu (seq > since) e o canal ao vivo, sem buraco nem repetição. since fora do anel (ou de
// um daemon que reiniciou) começa por um gap.
func (c *fakeChat) assinar(since int64) ([]api.ChatEvent, chan api.ChatEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var past []api.ChatEvent
	if since > 0 {
		oldest := int64(1)
		if len(c.events) > 0 {
			oldest = c.events[0].Seq
		}
		if since > c.seq || since+1 < oldest {
			past = append(past, api.ChatEvent{Seq: c.seq, TS: api.NowUTC(), Kind: api.ChatGap, Gap: &api.ChatGapEvent{OldestSeq: oldest, LastSeq: c.seq}})
		} else {
			for _, e := range c.events {
				if e.Seq > since {
					past = append(past, e)
				}
			}
		}
	}
	if c.filaVer > 0 {
		past = append(past, c.retratoFilaLocked(api.QueueSnapshot))
	}
	ch := make(chan api.ChatEvent, 256)
	c.subs[ch] = struct{}{}
	return past, ch
}

// retratoFilaLocked é o evento "queue" (sem seq, fora do anel): sempre a fila inteira (plano 92).
func (c *fakeChat) retratoFilaLocked(action string, ids ...string) api.ChatEvent {
	items := make([]api.ChatQueued, 0, len(c.fila))
	for _, m := range c.fila {
		q := api.ChatQueued{ID: m.ClientID, Text: m.Text, TS: api.NowUTC()}
		for _, a := range m.Anexos {
			q.Anexos = append(q.Anexos, api.ChatQueuedAnexo{Name: a.Name, MediaType: a.MediaType, Path: a.Path})
		}
		items = append(items, q)
	}
	return api.ChatEvent{Kind: api.ChatQueue, TS: api.NowUTC(), Queue: &api.ChatQueueEvent{Action: action, Version: c.filaVer, IDs: ids, Items: items}}
}

func (c *fakeChat) emitFilaLocked(action string, ids ...string) {
	c.filaVer++
	ev := c.retratoFilaLocked(action, ids...)
	for ch := range c.subs {
		select {
		case ch <- ev:
		default:
			delete(c.subs, ch)
			close(ch)
		}
	}
}

func (c *fakeChat) desassinar(ch chan api.ChatEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.subs[ch]; ok {
		delete(c.subs, ch)
		close(ch)
	}
}

// ---- rotas ----

func (s *Server) chatSessao(w http.ResponseWriter, id string) (*api.Session, *fakeChat, bool) {
	s.mu.Lock()
	x := s.st.session(id)
	var ended bool
	if x != nil {
		ended = x.Status == api.StatusEncerrada
	}
	s.mu.Unlock()
	if x == nil {
		notFound(w, "sessão")
		return nil, nil, false
	}
	if ended {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada: use /resume")
		return nil, nil, false
	}
	c := s.chatDe(id)
	if c == nil {
		api.WriteError(w, http.StatusConflict, api.CodeConflict, "a sessão não está em modo chat")
		return nil, nil, false
	}
	return x, c, true
}

func (s *Server) chatWS(w http.ResponseWriter, r *http.Request) {
	_, c, ok := s.chatSessao(w, r.PathValue("id"))
	if !ok {
		return
	}
	var since int64
	if v := r.URL.Query().Get("since"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "since deve ser um inteiro >= 0")
			return
		}
		since = n
	}
	conn, err := s.accept(w, r)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx := conn.CloseRead(r.Context()) // o cliente não manda nada neste canal
	past, ch := c.assinar(since)
	defer c.desassinar(ch)
	send := func(ev api.ChatEvent) bool {
		b, _ := json.Marshal(ev)
		wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return conn.Write(wctx, websocket.MessageText, b) == nil
	}
	for _, ev := range past {
		if !send(ev) {
			return
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				conn.Close(websocket.StatusTryAgainLater, "cliente lento: reconecte com ?since")
				return
			}
			if !send(ev) {
				return
			}
		}
	}
}

func imagemValida(a api.ChatAnexo) bool {
	if !oneOf(a.MediaType, "image/png", "image/jpeg", "image/gif", "image/webp") {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(a.Data)
	return err == nil && len(b) > 0 && len(b) <= chatImagemMax
}

func (s *Server) chatMessages(w http.ResponseWriter, r *http.Request) {
	var req api.ChatMessageRequest
	if !decodeBody(w, r, &req) {
		return
	}
	bad := func(m string) { api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, m) }
	switch {
	case req.ClientID == "" || len(req.ClientID) > chatClientIDMx:
		bad("client_id é obrigatório (até 100 bytes)")
		return
	case strings.TrimSpace(req.Text) == "" && len(req.Anexos) == 0:
		bad("a mensagem precisa de texto ou anexo")
		return
	case len(req.Text) > 100_000:
		bad("text passa de 100000 caracteres")
		return
	}
	for _, a := range req.Anexos {
		if a.Data != "" && !imagemValida(a) {
			bad("imagem inválida: use png, jpeg, gif ou webp em base64, até 5 MB")
			return
		}
		if a.Data == "" && a.Path == "" {
			bad("anexo sem data nem path")
			return
		}
	}
	_, c, ok := s.chatSessao(w, r.PathValue("id"))
	if !ok {
		return
	}
	api.WriteJSON(w, http.StatusAccepted, s.enviarChat(c, req))
}

// enviarChat aceita a mensagem: repetida (mesmo client_id) não faz nada; com turno em andamento fica na fila do "daemon"
// (cancelável) e sai junto com as outras quando o turno fecha (plano 92).
func (s *Server) enviarChat(c *fakeChat, req api.ChatMessageRequest) api.ChatMessageResponse {
	c.mu.Lock()
	if c.clientIDs[req.ClientID] {
		c.mu.Unlock()
		return api.ChatMessageResponse{ClientID: req.ClientID, Duplicate: true}
	}
	c.clientIDs[req.ClientID] = true
	if c.running {
		c.fila = append(c.fila, req)
		c.emitFilaLocked(api.QueueEnqueued, req.ClientID)
		c.mu.Unlock()
		return api.ChatMessageResponse{ClientID: req.ClientID, Queued: true, ID: req.ClientID}
	}
	c.running = true
	c.turn++
	c.stop, c.done = make(chan struct{}), make(chan struct{})
	c.mu.Unlock()
	c.emit(api.ChatEvent{Kind: api.ChatMessage, Role: "user", Blocks: blocosDe(req)})
	go s.turnos(c, req)
	return api.ChatMessageResponse{ClientID: req.ClientID}
}

func blocosDe(req api.ChatMessageRequest) []api.ChatBlock {
	blocks := []api.ChatBlock{{Type: api.BlockText, Text: req.Text}}
	for _, a := range req.Anexos {
		if a.Data != "" {
			blocks = append(blocks, api.ChatBlock{Type: api.BlockImage, MediaType: a.MediaType, Data: a.Data})
		}
	}
	return blocks
}

// chatCancelarFila: DELETE /messages/{mid} (204; 404 se já saiu).
func (s *Server) chatCancelarFila(w http.ResponseWriter, r *http.Request) {
	_, c, ok := s.chatSessao(w, r.PathValue("id"))
	if !ok {
		return
	}
	mid := r.PathValue("mid")
	c.mu.Lock()
	for i, m := range c.fila {
		if m.ClientID == mid {
			c.fila = append(c.fila[:i:i], c.fila[i+1:]...)
			c.emitFilaLocked(api.QueueCanceled, mid)
			c.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	c.mu.Unlock()
	api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "a mensagem não está na fila: já foi enviada ou cancelada")
}

func (s *Server) chatInterrupt(w http.ResponseWriter, r *http.Request) {
	_, c, ok := s.chatSessao(w, r.PathValue("id"))
	if !ok {
		return
	}
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		api.WriteJSON(w, http.StatusOK, api.ChatInterruptResponse{Interrupted: false})
		return
	}
	stop, done := c.stop, c.done
	select {
	case <-stop:
	default:
		close(stop)
	}
	c.mu.Unlock()
	select { // só responde depois de o turno fechar (a confirmação do claude, no daemon real)
	case <-done:
	case <-time.After(5 * time.Second):
	}
	api.WriteJSON(w, http.StatusOK, api.ChatInterruptResponse{Interrupted: true})
}

func (s *Server) chatMode(w http.ResponseWriter, r *http.Request) {
	var req api.ModeRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if !oneOf(req.Mode, api.ModeTerminal, api.ModeChat) {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "mode deve ser terminal ou chat")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if x.Status == api.StatusEncerrada {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada: use /resume")
		return
	}
	if x.Agent != api.AgentClaude && req.Mode == api.ModeChat {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "mode chat só existe no Claude: o Codex segue no terminal")
		return
	}
	atual := x.Mode
	if atual == "" {
		atual = api.ModeTerminal
	}
	if atual == req.Mode { // repetir é idempotente
		api.WriteJSON(w, http.StatusOK, x)
		return
	}
	if x.Status != api.StatusParada {
		api.WriteError(w, http.StatusConflict, api.CodeSessionBusy, "a sessão não está parada: espere o turno acabar para trocar de modo")
		return
	}
	x.Mode, x.UpdatedAt = req.Mode, api.NowUTC()
	if req.Mode == api.ModeChat {
		s.novoChat(x.ID)
	} else {
		s.chatsMu.Lock()
		delete(s.chats, x.ID)
		s.chatsMu.Unlock()
	}
	s.hub.emit(api.EventSessionUpdated, x)
	api.WriteJSON(w, http.StatusOK, x)
}

// chatPermissionMode (plano 16): o fake guarda o modo na sessão e recusa como o daemon (400 valor, 409 sem chat/encerrada).
func (s *Server) chatPermissionMode(w http.ResponseWriter, r *http.Request) {
	var req api.PermissionModeRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if !oneOf(req.Mode, "default", "acceptEdits", "plan", "auto", "bypassPermissions") {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "mode deve ser um de default, acceptEdits, plan, auto, bypassPermissions")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if x.Status == api.StatusEncerrada {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada: use /resume")
		return
	}
	if x.Mode != api.ModeChat {
		api.WriteError(w, http.StatusConflict, api.CodeConflict, "a sessão não está em modo chat")
		return
	}
	x.PermissionMode, x.UpdatedAt = req.Mode, api.NowUTC()
	s.hub.emit(api.EventSessionUpdated, x)
	api.WriteJSON(w, http.StatusOK, x)
}

// patchSession (plano 88): o fake troca modelo e esforço com as mesmas recusas do daemon (400 fora do catálogo; plano 103: trabalhando troca o modelo na hora e agenda o esforço).
func (s *Server) patchSession(w http.ResponseWriter, r *http.Request) {
	var req api.UpdateSessionRequest
	if !decodeBody(w, r, &req) {
		return
	}
	bad := func(m string) { api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, m) }
	if req.Model == nil && req.Effort == nil {
		bad("informe model e/ou effort")
		return
	}
	if req.Effort != nil && !oneOf(*req.Effort, api.EffortLow, api.EffortMedium, api.EffortHigh, api.EffortXHigh, api.EffortMax) {
		bad("effort inválido: use low, medium, high, xhigh ou max")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if req.Model != nil {
		p, err := cost.DefaultPrices()
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "tabela de preços indisponível")
			return
		}
		if m := strings.TrimSpace(*req.Model); m == "" || !p.Valido(m, x.Agent) {
			bad("model fora do catálogo: escolha um modelo da lista (GET /v1/models)")
			return
		}
	}
	novoModel, novoEffort := x.Model, x.Effort
	if req.Model != nil {
		novoModel = strings.TrimSpace(*req.Model)
	}
	if req.Effort != nil {
		novoEffort = *req.Effort
	}
	if pr, err := cost.DefaultPrices(); err == nil {
		if lista, ok := pr.EsforcosDe(novoModel, x.Agent); ok && !api.EffortAceito(lista, novoEffort) {
			bad("o modelo " + novoModel + " não aceita o esforço " + novoEffort + ": use " + strings.Join(lista, ", "))
			return
		}
	}
	if novoModel != x.Model || novoEffort != x.Effort {
		busy := x.Status == api.StatusAtiva || x.Status == api.StatusPrecisaVoce
		if busy { // plano 103: o modelo troca na hora; o esforço fica agendado para o fim do turno
			x.Model, x.UpdatedAt = novoModel, api.NowUTC()
			x.PendingChange = nil
			if novoEffort != x.Effort {
				x.PendingChange = &api.UpdateSessionRequest{Effort: &novoEffort}
			}
		} else {
			x.Model, x.Effort, x.PendingChange, x.UpdatedAt = novoModel, novoEffort, nil, api.NowUTC()
		}
		s.hub.emit(api.EventSessionUpdated, x)
	}
	api.WriteJSON(w, http.StatusOK, x)
}

func (s *Server) chatConversation(w http.ResponseWriter, r *http.Request) {
	_, c, ok := s.chatSessao(w, r.PathValue("id"))
	if !ok {
		return
	}
	q := r.URL.Query()
	before := int64(1<<62 - 1)
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "cursor inválido")
			return
		}
		before = n
	}
	limit := 200
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "limit deve ir de 1 a 500")
			return
		}
		limit = n
	}
	c.mu.Lock()
	var sel []api.ChatEvent
	for _, e := range c.events {
		if e.Seq < before && e.Kind != api.ChatTextDelta && e.Kind != api.ChatGap { // histórico = o consolidado, sem os pedaços do streaming
			sel = append(sel, e)
		}
	}
	c.mu.Unlock()
	out := api.ChatHistory{Events: []api.ChatEvent{}}
	if len(sel) > limit {
		out.Before = strconv.FormatInt(sel[len(sel)-limit].Seq, 10)
		sel = sel[len(sel)-limit:]
	}
	out.Events = append(out.Events, sel...)
	api.WriteJSON(w, http.StatusOK, out)
}

// chatInput: POST /input numa sessão chat vira uma mensagem (com client_id próprio).
func (s *Server) chatInput(c *fakeChat, text string) {
	s.enviarChat(c, api.ChatMessageRequest{ClientID: "input-" + api.NewUUIDv7(), Text: text})
}

// ---- decisão dos cartões ----

// chatDecidido avisa o turno que espera o item. Chamado por decide (com Server.mu): não toma Server.mu.
func (s *Server) chatDecidido(q *api.QueueItem, req api.DecideRequest) {
	c := s.chatDe(q.SessionID)
	if c == nil {
		return
	}
	c.mu.Lock()
	a := c.asks[q.ID]
	delete(c.asks, q.ID)
	c.mu.Unlock()
	if a == nil {
		return
	}
	a.decisao <- chatDecisao{decision: req.Decision, by: "dono", req: req}
}

// perguntar cria o item na fila e o cartão no chat, e espera a decisão (ou a interrupção do turno).
func (s *Server) perguntar(c *fakeChat, kind, filaKind, comando, preview, risco string, ask api.ChatAskEvent) (chatDecisao, bool) {
	qid := api.NewUUIDv7()
	a := &fakeAsk{decisao: make(chan chatDecisao, 1)}
	c.mu.Lock()
	c.asks[qid] = a
	stop := c.stop
	c.mu.Unlock()
	ask.QueueID, ask.Kind, ask.Risk = qid, kind, risco
	item := &api.QueueItem{ID: qid, SessionID: c.sid, Kind: filaKind, Command: comando, Risk: risco, Preview: preview,
		Status: api.QueuePendente, CreatedAt: api.NowUTC()}
	s.mu.Lock()
	s.st.queue = append(s.st.queue, item)
	if x := s.st.session(c.sid); x != nil {
		s.setStatus(x, api.StatusPrecisaVoce)
	}
	s.hub.emit(api.EventQueueAdded, item)
	s.mu.Unlock()
	c.emit(api.ChatEvent{Kind: api.ChatAsk, Ask: &ask})
	select {
	case d := <-a.decisao:
		s.mu.Lock()
		if x := s.st.session(c.sid); x != nil && x.Status == api.StatusPrecisaVoce {
			s.setStatus(x, api.StatusAtiva)
		}
		s.mu.Unlock()
		c.emit(api.ChatEvent{Kind: api.ChatAskResolved, Resolved: &api.ChatResolved{QueueID: qid, Decision: d.decision, By: d.by}})
		return d, true
	case <-stop:
		c.mu.Lock()
		delete(c.asks, qid)
		c.mu.Unlock()
		s.mu.Lock()
		now := api.NowUTC()
		item.Status, item.Reason, item.DecidedAt = api.QueueNegado, "interrompido", &now
		s.hub.emit(api.EventQueueDecided, item)
		s.mu.Unlock()
		c.emit(api.ChatEvent{Kind: api.ChatAskResolved, Resolved: &api.ChatResolved{QueueID: qid, Decision: api.DecisaoNegar, By: "interrompido"}})
		return chatDecisao{}, false
	}
}

// ---- roteiro ----

func (c *fakeChat) parado() bool {
	c.mu.Lock()
	stop := c.stop
	c.mu.Unlock()
	select {
	case <-stop:
		return true
	default:
		return false
	}
}

// pausa dorme `d` (zero = não dorme) e diz false se o turno foi interrompido.
func (c *fakeChat) pausa(d time.Duration) bool {
	if d <= 0 {
		return !c.parado()
	}
	c.mu.Lock()
	stop := c.stop
	c.mu.Unlock()
	select {
	case <-stop:
		return false
	case <-time.After(d):
		return true
	}
}

// fala emite o texto em pedaços (text_delta) e fecha com a mensagem do assistente. false = interrompido no meio.
func (c *fakeChat) fala(texto string) bool {
	palavras := strings.SplitAfter(texto, " ")
	var acc strings.Builder
	for i := 0; i < len(palavras); i += 3 {
		fim := i + 3
		if fim > len(palavras) {
			fim = len(palavras)
		}
		pedaco := strings.Join(palavras[i:fim], "")
		acc.WriteString(pedaco)
		c.emit(api.ChatEvent{Kind: api.ChatTextDelta, Block: 0, Text: pedaco})
		if !c.pausa(c.delay) {
			c.emit(api.ChatEvent{Kind: api.ChatMessage, Role: "assistant", Blocks: []api.ChatBlock{{Type: api.BlockText, Text: acc.String()}}})
			return false
		}
	}
	c.emit(api.ChatEvent{Kind: api.ChatMessage, Role: "assistant", Blocks: []api.ChatBlock{{Type: api.BlockText, Text: acc.String()}}})
	return true
}

var chatToolSeq int

// ferramenta emite a chamada (running) e o resultado (ok), com o input em JSON.
func (c *fakeChat) ferramenta(nome string, input any, saida string) bool {
	chatToolSeq++
	id := fmt.Sprintf("toolu_fake_%d", chatToolSeq)
	b, _ := json.Marshal(input)
	c.emit(api.ChatEvent{Kind: api.ChatTool, Tool: &api.ChatToolEvent{ID: id, Name: nome, Input: b, Status: api.ToolRunning}})
	if !c.pausa(c.delay * 4) {
		c.emit(api.ChatEvent{Kind: api.ChatTool, Tool: &api.ChatToolEvent{ID: id, Name: nome, Status: api.ToolError, Output: "interrompido"}})
		return false
	}
	c.emit(api.ChatEvent{Kind: api.ChatTool, Tool: &api.ChatToolEvent{ID: id, Name: nome, Status: api.ToolOK, Output: saida}})
	return true
}

// artifact emite a gravação de um arquivo de prévia; a classe de tamanho segue o critério do plano 67 (§6.4) para html e md.
func (c *fakeChat) artifact(caminho, titulo, tipo string, linhas, bytes int) {
	c.mu.Lock()
	c.versoes[caminho]++
	v := c.versoes[caminho]
	c.mu.Unlock()
	classe := api.ArtifactInline
	switch tipo {
	case "html":
		if linhas > 150 || bytes > 12<<10 {
			classe = api.ArtifactPanel
		}
	case "md":
		if linhas > 60 || bytes > 6<<10 {
			classe = api.ArtifactPanel
		}
	}
	c.emit(api.ChatEvent{Kind: api.ChatArtifact, Artifact: &api.ChatArtifactEvent{ID: artifact.ID(caminho),
		Path: caminho, Title: titulo, Type: tipo, Version: v, SizeClass: classe, Bytes: int64(bytes)}})
}

func (s *Server) turnos(c *fakeChat, req api.ChatMessageRequest) {
	for {
		s.turno(c, req)
		c.mu.Lock()
		if len(c.fila) == 0 {
			c.running = false
			c.mu.Unlock()
			return
		}
		// o turno fechou: a fila sai JUNTA numa mensagem só, em ordem (plano 92)
		var textos []string
		ids := make([]string, 0, len(c.fila))
		req = api.ChatMessageRequest{ClientID: "fila-" + c.fila[0].ClientID}
		for _, m := range c.fila {
			if t := strings.TrimSpace(m.Text); t != "" {
				textos = append(textos, t)
			}
			req.Anexos = append(req.Anexos, m.Anexos...)
			ids = append(ids, m.ClientID)
		}
		req.Text = strings.Join(textos, "\n\n")
		c.fila = nil
		c.turn++
		c.stop, c.done = make(chan struct{}), make(chan struct{})
		c.emitFilaLocked(api.QueueSent, ids...)
		c.mu.Unlock()
		c.emit(api.ChatEvent{Kind: api.ChatMessage, Role: "user", Blocks: blocosDe(req)})
	}
}

func (s *Server) turno(c *fakeChat, req api.ChatMessageRequest) {
	ini := time.Now()
	s.mu.Lock()
	if x := s.st.session(c.sid); x != nil && x.Status != api.StatusEncerrada {
		s.setStatus(x, api.StatusAtiva)
	}
	s.mu.Unlock()
	c.emit(api.ChatEvent{Kind: api.ChatTurnStart})
	ok := s.roteiro(c, strings.ToLower(req.Text))
	interrompido := c.parado()
	c.emit(api.ChatEvent{Kind: api.ChatTurnEnd, TurnEnd: &api.ChatTurnEndEvent{OK: ok && !interrompido, Interrupted: interrompido,
		CostUSD: 0.0042, InputTokens: 1800, OutputTokens: 240, DurationMS: time.Since(ini).Milliseconds()}})
	s.mu.Lock()
	if x := s.st.session(c.sid); x != nil && x.Status != api.StatusEncerrada {
		s.setStatus(x, api.StatusParada)
	}
	s.mu.Unlock()
	c.mu.Lock()
	done := c.done
	c.mu.Unlock()
	close(done)
}

// roteiro escolhe o que responder pelo texto do dono. false = o turno foi interrompido.
func (s *Server) roteiro(c *fakeChat, t string) bool {
	has := func(ks ...string) bool {
		for _, k := range ks {
			if strings.Contains(t, k) {
				return true
			}
		}
		return false
	}
	switch {
	case has("completo"):
		return s.roteiroCompleto(c)
	case has("lento"):
		return c.fala(strings.Repeat("Resposta longa de propósito para dar tempo de interromper. ", 12))
	case has("permiss"):
		return s.fluxoPermissao(c)
	case has("pergunta"):
		return s.fluxoPergunta(c)
	case has("plano"):
		return s.fluxoPlano(c)
	case has("sonda"):
		return fluxoSonda(c)
	case has("artifact", "prévia", "previa"):
		return fluxoArtifacts(c)
	case has("segundo plano", "background"):
		return fluxoSegundoPlano(c)
	case has("erro"):
		c.emit(api.ChatEvent{Kind: api.ChatError, Error: &api.ChatErrorEvent{Code: "tool_failed", Message: "A ferramenta falhou (erro de exemplo do fake)."}})
		return true
	}
	return c.fala("Recebi sua mensagem. Esta é uma resposta curta do podiumd --fake: nenhum agente real roda aqui.")
}

func (s *Server) fluxoPermissao(c *fakeChat) bool {
	if !c.fala("Vou rodar os testes do pacote. Preciso da sua permissão para o comando abaixo.") {
		return false
	}
	input, _ := json.Marshal(map[string]string{"command": "go test ./internal/session/...", "description": "Roda os testes do pacote session"})
	sug, _ := json.Marshal(map[string]any{"type": "addRules", "rules": []map[string]string{{"toolName": "Bash", "ruleContent": "go test *"}}, "behavior": "allow", "destination": "localSettings"})
	d, ok := s.perguntar(c, api.AskPermission, api.QueueAprovacao, "go test ./internal/session/...", "Roda os testes do pacote session. Não altera arquivos.", api.RiscoBaixo,
		api.ChatAskEvent{Tool: "Bash", Input: input, Description: "Roda os testes do pacote session",
			Suggestions: []api.ChatSuggestion{{Label: "sempre permitir `go test *` nesta pasta", Raw: sug}}})
	if !ok {
		return false
	}
	if d.decision == api.DecisaoNegar {
		return c.fala("Entendido, não rodei o comando. " + d.req.Note)
	}
	if !c.ferramenta("Bash", map[string]string{"command": "go test ./internal/session/..."}, "ok  \tgithub.com/exemplo/podium/internal/session\t1.2s") {
		return false
	}
	return c.fala("Os testes passaram.")
}

func (s *Server) fluxoPergunta(c *fakeChat) bool {
	qs := []api.ChatQuestion{
		{Question: "Qual abordagem seguimos para o histórico?", Header: "Histórico", Options: []api.ChatOption{
			{Label: "jsonl do claude", Description: "Fonte da verdade já existente; sem duplicar.", Preview: "GET /conversation\n  └─ lê o jsonl\n  └─ anel em memória para o recente"},
			{Label: "Tabela própria", Description: "Mais rápida de consultar, mas duplica a conversa."}}},
		{Question: "Quais telas entram na v1?", Header: "Escopo", MultiSelect: true, Options: []api.ChatOption{
			{Label: "Desktop"}, {Label: "Celular (PWA)"}, {Label: "Artifacts"}}},
	}
	if !c.fala("Antes de seguir, preciso decidir duas coisas com você.") {
		return false
	}
	d, ok := s.perguntar(c, api.AskQuestion, api.QueuePergunta, "O agente fez 2 perguntas.", "As respostas voltam ao agente como se ele as tivesse feito no terminal.", api.RiscoBaixo,
		api.ChatAskEvent{Tool: "AskUserQuestion", Questions: qs})
	if !ok {
		return false
	}
	if d.decision == api.DecisaoNegar {
		return c.fala("Certo, sigo sem as respostas.")
	}
	return c.fala(fmt.Sprintf("Anotado: %s.", resumoRespostas(d.req.Answers)))
}

func resumoRespostas(a map[string]string) string {
	var ps []string
	for _, k := range sortedKeys(a) {
		ps = append(ps, k+" → "+a[k])
	}
	return strings.Join(ps, "; ")
}

func sortedKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	for i := 1; i < len(ks); i++ {
		for j := i; j > 0 && ks[j] < ks[j-1]; j-- {
			ks[j], ks[j-1] = ks[j-1], ks[j]
		}
	}
	return ks
}

func (s *Server) fluxoPlano(c *fakeChat) bool {
	plano := "## Plano\n\n1. Extrair a interface `Runner` do `Process`.\n2. Migration `session.mode` (padrão `terminal`).\n3. Contrato aditivo em `docs/API.md`.\n\n**Risco:** baixo, sem mudar o comportamento do PTY."
	input, _ := json.Marshal(map[string]string{"plan": plano})
	d, ok := s.perguntar(c, api.AskPlan, api.QueuePlano, "O agente propõe um plano.", "Aprovar libera a execução; Ajustar volta ao agente com o seu texto.", api.RiscoBaixo,
		api.ChatAskEvent{Tool: "ExitPlanMode", Input: input, Plan: plano})
	if !ok {
		return false
	}
	if d.decision == api.DecisaoNegar {
		return c.fala("Vou ajustar o plano. " + d.req.Note)
	}
	return c.fala("Plano aprovado. Começando pela interface `Runner`.")
}

// fluxoSonda grava um HTML pequeno que tenta fugir do isolamento (plano 67d): o e2e confere o que ele conseguiu ler.
func fluxoSonda(c *fakeChat) bool {
	if !c.fala("Gravei uma página pequena que tenta ler o que não deveria.") {
		return false
	}
	if !c.ferramenta("Write", map[string]string{"file_path": caminhoSonda, "content": "<!doctype html>…"}, "Arquivo criado") {
		return false
	}
	c.artifact(caminhoSonda, "sonda.html", "html", 20, 1500)
	return true
}

func fluxoArtifacts(c *fakeChat) bool {
	if !c.fala("Gravei duas prévias: um resumo curto e uma tela maior.") {
		return false
	}
	if !c.ferramenta("Write", map[string]string{"file_path": "/Users/voce/projetos/podium/docs/resumo.md", "content": "# Resumo\n\n- item 1\n- item 2\n"}, "Arquivo criado") {
		return false
	}
	c.artifact("/Users/voce/projetos/podium/docs/resumo.md", "resumo.md", "md", 4, 40)
	if !c.ferramenta("Write", map[string]string{"file_path": "/Users/voce/projetos/podium/docs/tela-login.html", "content": "<!doctype html>…"}, "Arquivo criado") {
		return false
	}
	c.artifact("/Users/voce/projetos/podium/docs/tela-login.html", "tela-login.html", "html", 320, 18<<10)
	c.artifact("/Users/voce/projetos/podium/docs/tela-login.html", "tela-login.html", "html", 330, 19<<10) // v2: continua no painel
	c.artifact("/Users/voce/projetos/podium/docs/mini.svg", "mini.svg", "svg", 6, 600)
	return true
}

func fluxoSegundoPlano(c *fakeChat) bool {
	if !c.fala("Vou rodar o preflight em segundo plano e te aviso quando terminar.") {
		return false
	}
	c.emit(api.ChatEvent{Kind: api.ChatBackground, Background: []api.ChatBgTask{{ID: "bg1", Description: "scripts/preflight.sh", Status: "running"}}})
	if !c.pausa(c.delay * 10) {
		return false
	}
	c.emit(api.ChatEvent{Kind: api.ChatBackground, Background: []api.ChatBgTask{{ID: "bg1", Description: "scripts/preflight.sh", Status: "done"}}})
	return c.fala("O preflight terminou sem falhas.")
}

func (s *Server) roteiroCompleto(c *fakeChat) bool {
	c.emit(api.ChatEvent{Kind: api.ChatThinking, Tokens: 312})
	if !c.fala("Vou ler o código, ajustar o que for preciso e te mostrar o resultado.") {
		return false
	}
	for _, f := range []string{"daemon/internal/session/process.go", "daemon/internal/session/manager.go", "daemon/internal/launcher/launcher.go"} {
		if !c.ferramenta("Read", map[string]string{"file_path": f}, "(conteúdo de "+f+")") {
			return false
		}
	}
	if !c.ferramenta("Grep", map[string]string{"pattern": "l.proc"}, "manager.go:839\nmanager.go:876") {
		return false
	}
	if !c.ferramenta("Edit", map[string]string{"file_path": "daemon/internal/session/manager.go", "old_string": "proc  *Process", "new_string": "proc  Runner"}, "Arquivo editado") {
		return false
	}
	if !c.ferramenta("Bash", map[string]string{"command": "cd daemon && go build ./..."}, "") {
		return false
	}
	if !s.fluxoPermissao(c) || !s.fluxoPergunta(c) || !s.fluxoPlano(c) || !fluxoArtifacts(c) || !fluxoSegundoPlano(c) {
		return false
	}
	c.emit(api.ChatEvent{Kind: api.ChatCompact, Compact: &api.ChatCompactEvent{Trigger: "auto", PreTokens: 22543, PostTokens: 4027}})
	return c.fala("Pronto. Esse foi o roteiro completo do chat do podiumd --fake.")
}

// semearChat cria a sessão de chat do seed e deixa o roteiro completo rodando (só com Options.ChatSeed).
func (s *Server) semearChat() {
	now := api.NowUTC()
	x := &api.Session{ID: IDChat, Title: "Chat de exemplo", Subtitle: "Conversa completa do fake", Area: api.AreaPessoal, Agent: api.AgentClaude,
		Model: "claude-sonnet-5-5", Effort: api.EffortHigh, Account: "pessoal", Folder: "/Users/voce/projetos/podium", Status: api.StatusParada,
		Skills: true, CreatedAt: now, UpdatedAt: now, Mode: api.ModeChat}
	s.mu.Lock()
	s.st.sessions = append([]*api.Session{x}, s.st.sessions...)
	s.st.costs[x.ID] = costInfo{}
	s.st.decorate()
	s.mu.Unlock()
	c := s.novoChat(x.ID)
	s.enviarChat(c, api.ChatMessageRequest{ClientID: "seed", Text: "Faça o roteiro completo"})
}

// anteriores (plano 199): a cadeia renewed_from da sessão, da mais antiga para a mais próxima (o fake não guarda transcrição das
// encerradas: disponivel=false).
func (s *Server) anteriores(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cur := s.st.session(r.PathValue("id"))
	var rev []api.SessionAnterior
	vistos := map[string]bool{}
	for cur != nil && cur.RenewedFrom != nil && len(rev) < 50 && !vistos[*cur.RenewedFrom] {
		vistos[*cur.RenewedFrom] = true
		prev := s.st.session(*cur.RenewedFrom)
		it := api.SessionAnterior{ID: *cur.RenewedFrom, ParaID: cur.ID, ParaTitle: cur.Title, TrocouEm: cur.CreatedAt, Motivo: api.TrocaContexto}
		if prev != nil {
			it.Title = prev.Title
		}
		rev = append(rev, it)
		cur = prev
	}
	found := s.st.session(r.PathValue("id")) != nil
	s.mu.Unlock()
	if !found {
		notFound(w, "sessão")
		return
	}
	out := api.SessionAnteriores{Items: []api.SessionAnterior{}}
	for i := len(rev) - 1; i >= 0; i-- {
		out.Items = append(out.Items, rev[i])
	}
	api.WriteJSON(w, http.StatusOK, out)
}
