package session

import (
	"context"
	"encoding/json"
	"log"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
)

// Normalização do stream-json do claude para api.ChatEvent (plano 67a). Tudo o que o app vê passa por aqui: campo que não é
// mapeado aqui não sai do daemon.

const (
	maxSaidaFerramenta = 8 << 10  // saída de ferramenta no evento (o resto fica no jsonl do claude)
	maxCampoEntrada    = 2000     // cada texto do input de uma ferramenta no evento `tool`
	maxCampoPedido     = 16 << 10 // idem no cartão de pedido (o dono precisa ler o que vai aprovar)
)

type chatLine struct {
	Type      string          `json:"type"`
	Subtype   string          `json:"subtype"`
	RequestID string          `json:"request_id"`
	Request   json.RawMessage `json:"request"`
	Response  json.RawMessage `json:"response"`
	Event     json.RawMessage `json:"event"`
	Message   json.RawMessage `json:"message"`
	Parent    *string         `json:"parent_tool_use_id"`

	SessionID    string   `json:"session_id"`
	Capabilities []string `json:"capabilities"`
	Status       string   `json:"status"`
	PermMode     string   `json:"permissionMode"` // init e status trazem o modo de permissão real do claude
	Estimated    int      `json:"estimated_tokens"`
	Tasks        []struct {
		ID          string `json:"task_id"`
		Description string `json:"description"`
	} `json:"tasks"`
	Compact *struct {
		Trigger    string `json:"trigger"`
		PreTokens  int    `json:"pre_tokens"`
		PostTokens int    `json:"post_tokens"`
	} `json:"compact_metadata"`

	IsError        bool    `json:"is_error"`
	TerminalReason string  `json:"terminal_reason"`
	DurationMS     int64   `json:"duration_ms"`
	TotalCost      float64 `json:"total_cost_usd"`
	ResultText     string  `json:"result"`
	Usage          struct {
		In     int `json:"input_tokens"`
		CacheW int `json:"cache_creation_input_tokens"`
		CacheR int `json:"cache_read_input_tokens"`
		Out    int `json:"output_tokens"`
	} `json:"usage"`
}

func (r *ChatRunner) handleLine(line []byte) {
	var l chatLine
	if json.Unmarshal(line, &l) != nil {
		return
	}
	defer r.flushStates()
	switch l.Type {
	case "system":
		r.handleSystem(&l)
	case "stream_event":
		r.handleStream(&l)
	case "assistant":
		r.handleAssistant(&l)
	case "user":
		r.handleUser(&l)
	case "result":
		r.handleResult(&l)
	case "control_request":
		r.handleControlRequest(&l)
	case "control_cancel_request":
		r.mu.Lock()
		a := r.asks[l.RequestID]
		if a != nil {
			a.byClaude = true
		}
		r.mu.Unlock()
		if a != nil {
			a.cancel()
		}
	case "control_response":
		r.handleControlResponse(&l)
	}
	// rate_limit_event e o resto: não vão ao app.
}

func (r *ChatRunner) handleSystem(l *chatLine) {
	switch l.Subtype {
	case "init":
		r.setPermMode(l.PermMode)
		r.mu.Lock()
		r.claudeSession = l.SessionID
		ok := r.capsOK
		if !ok {
			ok = temTodas(l.Capabilities, r.opt.Caps)
			r.capsOK = ok
		}
		r.mu.Unlock()
		if !ok {
			r.emit(api.ChatEvent{Kind: api.ChatError, Error: &api.ChatErrorEvent{
				Code:    "chat_unsupported",
				Message: "Esta versão do claude não tem o protocolo de controle que o modo chat precisa (falta " + strings.Join(r.opt.Caps, ", ") + "). Atualize o claude ou use o modo terminal.",
				Fatal:   true,
			}})
			go r.Stop(2 * time.Second)
		}
	case "status":
		r.setPermMode(l.PermMode)
		if l.Status == "requesting" {
			r.mu.Lock()
			r.beginTurnLocked() // turno que o claude abriu sozinho (tarefa de segundo plano que terminou, mensagem da fila)
			r.mu.Unlock()
		}
	case "thinking_tokens":
		r.mu.Lock()
		r.beginTurnLocked()
		r.thinking = l.Estimated
		r.emitLocked(api.ChatEvent{Kind: api.ChatThinking, Tokens: l.Estimated})
		r.mu.Unlock()
	case "compact_boundary":
		ev := &api.ChatCompactEvent{Trigger: "auto"}
		if l.Compact != nil {
			ev = &api.ChatCompactEvent{Trigger: l.Compact.Trigger, PreTokens: l.Compact.PreTokens, PostTokens: l.Compact.PostTokens}
		}
		r.emit(api.ChatEvent{Kind: api.ChatCompact, Compact: ev})
	case "background_tasks_changed":
		tasks := make([]api.ChatBgTask, 0, len(l.Tasks))
		for _, t := range l.Tasks {
			tasks = append(tasks, api.ChatBgTask{ID: t.ID, Description: clipTexto(MaskSecrets(t.Description), 200), Status: "running"})
		}
		r.mu.Lock()
		r.emitLocked(api.ChatEvent{Kind: api.ChatBackground, Background: tasks})
		r.stateLocked(ChatState{Kind: ChatStateBackground, Background: len(tasks)})
		r.mu.Unlock()
	}
}

func temTodas(have, need []string) bool {
	set := make(map[string]bool, len(have))
	for _, h := range have {
		set[h] = true
	}
	for _, n := range need {
		if !set[n] {
			return false
		}
	}
	return true
}

func (r *ChatRunner) handleStream(l *chatLine) {
	if l.Parent != nil { // fala de subagente: o app vê só o resultado
		return
	}
	var e struct {
		Type  string `json:"type"`
		Index int    `json:"index"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
	}
	if json.Unmarshal(l.Event, &e) != nil {
		return
	}
	if e.Type == "content_block_delta" && e.Delta.Type == "text_delta" && e.Delta.Text != "" {
		r.mu.Lock()
		r.beginTurnLocked()
		r.emitLocked(api.ChatEvent{Kind: api.ChatTextDelta, Block: e.Index, Text: e.Delta.Text})
		r.mu.Unlock()
	}
}

type msgBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

func parseBlocks(raw json.RawMessage) []msgBlock {
	var m struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &m) != nil || len(m.Content) == 0 {
		return nil
	}
	if m.Content[0] == '"' { // content pode ser só texto
		var s string
		_ = json.Unmarshal(m.Content, &s)
		return []msgBlock{{Type: "text", Text: s}}
	}
	var bs []msgBlock
	_ = json.Unmarshal(m.Content, &bs)
	return bs
}

func (r *ChatRunner) handleAssistant(l *chatLine) {
	if l.Parent != nil {
		return
	}
	var texts []api.ChatBlock
	var tools []msgBlock
	for _, b := range parseBlocks(l.Message) {
		switch b.Type {
		case "text":
			if strings.TrimSpace(b.Text) != "" {
				texts = append(texts, api.ChatBlock{Type: api.BlockText, Text: b.Text})
			}
		case "tool_use":
			tools = append(tools, b)
		}
	}
	r.mu.Lock()
	r.beginTurnLocked()
	if len(texts) > 0 {
		r.emitLocked(api.ChatEvent{Kind: api.ChatMessage, Role: "assistant", Blocks: texts})
	}
	for _, t := range tools {
		in := shrinkInput(t.Input, maxCampoEntrada)
		r.tools[t.ID] = &chatTool{name: t.Name, input: in}
		if ps := arquivosGravados(t.Name, t.Input, r.opt.Dir); len(ps) > 0 {
			r.artPend[t.ID] = ps
		}
		r.emitLocked(api.ChatEvent{Kind: api.ChatTool, Tool: &api.ChatToolEvent{ID: t.ID, Name: t.Name, Input: in, Status: api.ToolRunning}})
	}
	r.mu.Unlock()
}

// arquivoGravado devolve o caminho que a ferramenta grava (Write/Edit/MultiEdit/NotebookEdit), ou "".
func arquivoGravado(tool string, input json.RawMessage) string {
	switch tool {
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		var m struct {
			FilePath     string `json:"file_path"`
			NotebookPath string `json:"notebook_path"`
		}
		if json.Unmarshal(input, &m) == nil {
			if m.FilePath != "" {
				return m.FilePath
			}
			return m.NotebookPath
		}
	}
	return ""
}

// reRedirecao acha o destino de `> arq`, `>> arq` e `tee [-a] arq` num comando de shell (heredoc, echo, cat, tee).
// reCd acha um `cd`/`pushd` como comando (início ou depois de ; & | ( ou espaço): dali em diante o relativo não é mais o da sessão.
var reCd = regexp.MustCompile(`(?:^|[;&|(\s])(?:cd|pushd)\s`)

var reRedirecao = regexp.MustCompile(`(?:>>?|\btee(?:\s+-a)?)\s*["']?([^\s"'<>|;&()]+)`)

// arquivosGravados devolve os caminhos de prévia que a ferramenta grava: Write/Edit/MultiEdit/NotebookEdit pelo input, e o
// Bash só quando o comando REDIRECIONA para um arquivo de prévia (`cat > a.html <<EOF`); mencionar `cat README.md` não conta.
// Caminho relativo vale a partir da pasta da sessão (onde o claude roda). Quem confere se está dentro da pasta é artifactEvento.
func arquivosGravados(tool string, input json.RawMessage, dir string) []string {
	if p := arquivoGravado(tool, input); p != "" {
		if artifactTipo(p) != "" {
			return []string{p}
		}
		return nil
	}
	if tool != "Bash" {
		return nil
	}
	var m struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(input, &m) != nil {
		return nil
	}
	mudouDePasta := reCd.MatchString(m.Command)
	var out []string
	for _, g := range reRedirecao.FindAllStringSubmatch(m.Command, -1) {
		p := g[1]
		if artifactTipo(p) == "" {
			continue
		}
		if strings.HasPrefix(p, "~/") || strings.Contains(p, "$") {
			continue // não expandimos ~ nem variáveis: melhor sem artifact do que um caminho errado
		}
		if !filepath.IsAbs(p) {
			if dir == "" || mudouDePasta {
				continue // relativo depois de um cd: não sabemos a pasta; a varredura de .podium/artifacts/ pega o que mudou
			}
			p = filepath.Join(dir, p)
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

func (r *ChatRunner) handleUser(l *chatLine) {
	if l.Parent != nil {
		return
	}
	for _, b := range parseBlocks(l.Message) {
		if b.Type != "tool_result" {
			continue
		}
		out, trunc := textoDeResultado(b.Content)
		out = MaskSecrets(out)
		out, cut := cortaChat(out, maxSaidaFerramenta)
		r.mu.Lock()
		t := r.tools[b.ToolUseID]
		ev := &api.ChatToolEvent{ID: b.ToolUseID, Status: api.ToolOK, Output: out, Truncated: trunc || cut}
		if b.IsError {
			ev.Status = api.ToolError
		}
		if t != nil {
			ev.Name, ev.Input = t.name, t.input
		}
		r.emitLocked(api.ChatEvent{Kind: api.ChatTool, Tool: ev})
		if ps, ok := r.artPend[b.ToolUseID]; ok {
			delete(r.artPend, b.ToolUseID)
			if !b.IsError {
				for _, p := range ps {
					r.emitArtifactLocked(p)
				}
			}
		}
		if t != nil && t.name == "Bash" {
			r.varrerArtifactsLocked()
		}
		r.mu.Unlock()
	}
}

// emitArtifactLocked emite o evento de artifact de um arquivo gravado (se for prévia dentro da pasta da sessão).
func (r *ChatRunner) emitArtifactLocked(p string) {
	if a := artifactEvento(r.opt.Dir, p, r.arts); a != nil {
		r.emitLocked(api.ChatEvent{Kind: api.ChatArtifact, Artifact: a})
		if r.opt.OnArtifact != nil {
			r.opt.OnArtifact(a)
		}
	}
}

// varrerArtifactsLocked (plano 27) confere .podium/artifacts/ depois de um Bash: `sed -i`, python, cp, node... mudam a prévia sem
// `>` no comando, então o comando não diz o arquivo e só o disco mostra. Arquivo novo ou mudado vira evento (versão nova); o que
// o agente já declarou por Write/redirecionamento nesta mesma resposta só atualiza a referência (não emite duas vezes).
func (r *ChatRunner) varrerArtifactsLocked() {
	agora := instantaneoArtifacts(r.opt.Dir)
	for _, p := range arquivosMudados(r.artSnap, agora) {
		k := chaveDeEstado(r.arts, p)
		if a := r.arts[k]; a != nil && a.visto == agora[p] {
			continue // já emitido por este mesmo conteúdo
		}
		r.emitArtifactLocked(k)
	}
	r.artSnap = agora
}

// textoDeResultado junta o texto de um tool_result (string ou lista de blocos). Imagens e referências não viram texto.
func textoDeResultado(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	if raw[0] == '"' {
		var s string
		_ = json.Unmarshal(raw, &s)
		return s, false
	}
	var bs []msgBlock
	if json.Unmarshal(raw, &bs) != nil {
		return "", false
	}
	var parts []string
	omitiu := false
	for _, b := range bs {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		} else {
			omitiu = true
		}
	}
	return strings.Join(parts, "\n"), omitiu
}

func cortaChat(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	return clipTexto(s, n), true
}

// shrinkInput corta os textos longos de um input de ferramenta (Write com arquivo inteiro, por exemplo) e mascara segredos.
func shrinkInput(raw json.RawMessage, perField int) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	b, err := json.Marshal(shrinkValue(v, perField))
	if err != nil {
		return nil
	}
	return b
}

func shrinkValue(v any, n int) any {
	switch x := v.(type) {
	case string:
		s, _ := cortaChat(MaskSecrets(x), n)
		return s
	case []any:
		for i := range x {
			x[i] = shrinkValue(x[i], n)
		}
		return x
	case map[string]any:
		for k, e := range x {
			x[k] = shrinkValue(e, n)
		}
		return x
	}
	return v
}

func (r *ChatRunner) handleResult(l *chatLine) {
	r.mu.Lock()
	r.beginTurnLocked() // resultado sem nada antes (erro logo na entrada): ainda assim fecha um turno
	ok := l.Subtype == "success" && !l.IsError
	interrupted := r.interruptSent || l.TerminalReason == "aborted_streaming"
	dur := l.DurationMS
	if dur == 0 {
		dur = r.opt.Now().Sub(r.turnStart).Milliseconds()
	}
	// Plano 87: o total_cost_usd do result é ACUMULADO no processo (medido: 0,0045 → 0,0065 → 0,0070 em 3 turnos); o usage é do
	// turno. O fim de turno mostra o custo DAQUELE turno: delta do acumulado. Processo novo = ChatRunner novo (acumulado em 0).
	// Result sem custo (erro, aborto) não zera o acumulado: o turno seguinte não pode herdar o total inteiro.
	custo := l.TotalCost - r.custoAcum
	if custo < 0 {
		custo = 0
	}
	if l.TotalCost > r.custoAcum {
		r.custoAcum = l.TotalCost
	}
	te := &api.ChatTurnEndEvent{
		OK: ok, Interrupted: interrupted, CostUSD: custo, DurationMS: dur,
		InputTokens: l.Usage.In + l.Usage.CacheW + l.Usage.CacheR, CacheReadTokens: l.Usage.CacheR, OutputTokens: l.Usage.Out,
	}
	if !ok && !interrupted {
		msg := strings.TrimSpace(l.ResultText)
		if msg == "" {
			msg = "o turno terminou com " + l.Subtype
		}
		r.emitLocked(api.ChatEvent{Kind: api.ChatError, Error: &api.ChatErrorEvent{Code: l.Subtype, Message: clipTexto(MaskSecrets(msg), 500)}})
	}
	r.emitLocked(api.ChatEvent{Kind: api.ChatTurnEnd, TurnEnd: te})
	r.active = false
	r.interruptSent = false
	r.tools = map[string]*chatTool{}
	r.artPend = map[string][]string{}
	r.stateLocked(ChatState{Kind: ChatStateTurnEnd})
	pend := r.drainQueueLocked() // plano 92: o turno fechou, a fila do dono sai junta (abre o turno seguinte já aqui)
	if pend != nil {
		r.stateLocked(ChatState{Kind: ChatStateDrain})
	}
	r.mu.Unlock()
	r.entregarFila(pend)
	r.reterFila()
}

func (r *ChatRunner) handleControlResponse(l *chatLine) {
	var cr struct {
		Subtype   string          `json:"subtype"`
		RequestID string          `json:"request_id"`
		Response  json.RawMessage `json:"response"`
		Error     string          `json:"error"`
		ErrorCode string          `json:"error_code"`
	}
	if json.Unmarshal(l.Response, &cr) != nil {
		return
	}
	r.mu.Lock()
	ch := r.reqs[cr.RequestID]
	delete(r.reqs, cr.RequestID)
	r.mu.Unlock()
	if ch != nil {
		ch <- chatCtl{ok: cr.Subtype == "success", body: cr.Response, err: cr.Error, code: cr.ErrorCode}
	}
}

// ---- pedidos (can_use_tool) ----

type canUseTool struct {
	Subtype     string            `json:"subtype"`
	ToolName    string            `json:"tool_name"`
	Input       json.RawMessage   `json:"input"`
	Description string            `json:"description"`
	BlockedPath string            `json:"blocked_path"`
	Suggestions []json.RawMessage `json:"permission_suggestions"`
	ToolUseID   string            `json:"tool_use_id"`
}

func (r *ChatRunner) handleControlRequest(l *chatLine) {
	var c canUseTool
	if json.Unmarshal(l.Request, &c) != nil || c.Subtype != "can_use_tool" {
		// pedido de controle que o Podium não trata: recusa explícita, para o claude não ficar esperando
		_ = r.writeLine(map[string]any{"type": "control_response", "response": map[string]any{
			"subtype": "error", "request_id": l.RequestID, "error": "não suportado pelo Podium"}})
		return
	}
	r.mu.Lock()
	if r.asks[l.RequestID] != nil || r.dead { // o mesmo pedido de novo: já há quem espere
		r.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(r.ctx)
	st := &chatAsk{cancel: cancel}
	r.asks[l.RequestID] = st
	r.beginTurnLocked()
	r.mu.Unlock()
	go r.runAsk(ctx, st, l.RequestID, c)
}

func (r *ChatRunner) runAsk(ctx context.Context, st *chatAsk, reqID string, c canUseTool) {
	defer func() {
		r.mu.Lock()
		delete(r.asks, reqID)
		r.mu.Unlock()
		st.cancel()
	}()
	req := r.montarPedido(reqID, c)
	respond := func(body map[string]any) {
		_ = r.writeLine(map[string]any{"type": "control_response", "response": map[string]any{
			"subtype": "success", "request_id": reqID, "response": body}})
	}
	if r.opt.Asker == nil {
		respond(map[string]any{"behavior": "deny", "message": "O Podium não tem fila de decisões neste daemon."})
		return
	}
	item, wait, err := r.opt.Asker.Ask(ctx, r.opt.SessionID, req)
	if err != nil {
		r.emit(api.ChatEvent{Kind: api.ChatError, Error: &api.ChatErrorEvent{Code: "ask_failed", Message: "Não foi possível abrir o pedido na fila: " + err.Error()}})
		respond(map[string]any{"behavior": "deny", "message": "O Podium não conseguiu abrir o pedido para o dono decidir."})
		return
	}
	kind := askKind(c.ToolName)
	r.mu.Lock()
	ask := &api.ChatAskEvent{QueueID: item.ID, Kind: kind, Tool: c.ToolName, Description: req.Preview, BlockedPath: c.BlockedPath, Risk: req.Risk}
	switch kind {
	case api.AskQuestion:
		ask.Questions = perguntas(c.Input)
	case api.AskPlan:
		ask.Plan = planoDe(c.Input)
	default:
		ask.Input = shrinkInput(c.Input, maxCampoPedido)
		ask.Suggestions = sugestoes(c.Suggestions)
	}
	r.emitLocked(api.ChatEvent{Kind: api.ChatAsk, Ask: ask})
	if c.ToolUseID != "" {
		t := r.tools[c.ToolUseID]
		ev := &api.ChatToolEvent{ID: c.ToolUseID, Name: c.ToolName, Input: shrinkInput(c.Input, maxCampoEntrada), Status: api.ToolWaiting}
		if t == nil {
			r.tools[c.ToolUseID] = &chatTool{name: c.ToolName, input: ev.Input}
		}
		r.emitLocked(api.ChatEvent{Kind: api.ChatTool, Tool: ev})
	}
	r.stateLocked(ChatState{Kind: ChatStateAskOpen, Ask: kind})
	r.mu.Unlock()
	r.flushStates()
	if r.opt.OnAsk != nil {
		r.opt.OnAsk(item, ask)
	}

	ans := wait(ctx)

	dec := "negar"
	if ans.Behavior == "allow" {
		dec = "aprovar"
	}
	r.mu.Lock()
	r.emitLocked(api.ChatEvent{Kind: api.ChatAskResolved, Resolved: &api.ChatResolved{QueueID: item.ID, Decision: dec, By: ans.By}})
	if c.ToolUseID != "" && ans.Behavior == "allow" {
		if t := r.tools[c.ToolUseID]; t != nil {
			r.emitLocked(api.ChatEvent{Kind: api.ChatTool, Tool: &api.ChatToolEvent{ID: c.ToolUseID, Name: t.name, Input: t.input, Status: api.ToolRunning}})
		}
	}
	r.stateLocked(ChatState{Kind: ChatStateAskClose, Ask: kind})
	claudeCancelou := st.byClaude
	r.mu.Unlock()
	r.flushStates()
	if claudeCancelou { // o claude desistiu do pedido: não há a quem responder
		return
	}
	respond(respostaPedido(c, ans))
}

func askKind(tool string) string {
	switch tool {
	case "AskUserQuestion":
		return api.AskQuestion
	case "ExitPlanMode":
		return api.AskPlan
	}
	return api.AskPermission
}

func (r *ChatRunner) montarPedido(reqID string, c canUseTool) queue.Request {
	var req queue.Request
	if c.ToolName == "ExitPlanMode" {
		plano := planoDe(c.Input)
		req = queue.Request{Kind: api.QueuePlano, Tool: c.ToolName, Command: "Plano para aprovar", Risk: api.RiscoBaixo,
			Preview: clipTexto(MaskSecrets(plano), 600)}
	} else {
		req = queue.Classify(c.ToolName, c.Input, r.opt.Dir)
	}
	req.Key = reqID
	return req
}

func planoDe(input json.RawMessage) string {
	var m struct {
		Plan string `json:"plan"`
	}
	_ = json.Unmarshal(input, &m)
	return m.Plan
}

func perguntas(input json.RawMessage) []api.ChatQuestion {
	var m struct {
		Questions []struct {
			Question    string `json:"question"`
			Header      string `json:"header"`
			MultiSelect bool   `json:"multiSelect"`
			Options     []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
				Preview     string `json:"preview"`
			} `json:"options"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(input, &m)
	out := make([]api.ChatQuestion, 0, len(m.Questions))
	for _, q := range m.Questions {
		cq := api.ChatQuestion{Question: q.Question, Header: q.Header, MultiSelect: q.MultiSelect}
		for _, o := range q.Options {
			cq.Options = append(cq.Options, api.ChatOption{Label: o.Label, Description: o.Description, Preview: o.Preview})
		}
		out = append(out, cq)
	}
	return out
}

var destinoSugestao = map[string]string{
	"session": "nesta sessão", "localSettings": "neste projeto (só aqui)", "projectSettings": "neste projeto (compartilhado)", "userSettings": "em todos os projetos",
}

// sugestoes traduz as permission_suggestions do claude em texto claro; o objeto original volta intacto em Raw.
func sugestoes(raw []json.RawMessage) []api.ChatSuggestion {
	out := make([]api.ChatSuggestion, 0, len(raw))
	for _, s := range raw {
		var m struct {
			Type        string `json:"type"`
			Mode        string `json:"mode"`
			Destination string `json:"destination"`
			Rules       []struct {
				ToolName    string `json:"toolName"`
				RuleContent string `json:"ruleContent"`
			} `json:"rules"`
			Directories []string `json:"directories"`
		}
		if json.Unmarshal(s, &m) != nil {
			continue
		}
		onde := destinoSugestao[m.Destination]
		if onde == "" {
			onde = m.Destination
		}
		var label string
		switch m.Type {
		case "setMode":
			label = "Mudar o modo para " + m.Mode + " " + onde
			if m.Mode == "acceptEdits" {
				label = "Aceitar edições automaticamente " + onde
			}
		case "addRules":
			var rs []string
			for _, ru := range m.Rules {
				x := ru.ToolName
				if ru.RuleContent != "" {
					x += "(" + ru.RuleContent + ")"
				}
				rs = append(rs, x)
			}
			label = "Permitir sempre " + strings.Join(rs, ", ") + " " + onde
		case "addDirectories":
			label = "Permitir acesso a " + strings.Join(m.Directories, ", ") + " " + onde
		default:
			label = m.Type + " " + onde
		}
		out = append(out, api.ChatSuggestion{Label: strings.TrimSpace(label), Raw: s})
	}
	return out
}

// respostaPedido monta o corpo do control_response de um pedido decidido. Negar leva a mensagem para o agente.
func respostaPedido(c canUseTool, a queue.Answer) map[string]any {
	if a.Behavior != "allow" {
		msg := a.Message
		if msg == "" {
			msg = "O dono negou este pedido."
		}
		return map[string]any{"behavior": "deny", "message": msg}
	}
	body := map[string]any{"behavior": "allow"}
	switch {
	case len(a.Extra.UpdatedInput) > 0:
		body["updatedInput"] = a.Extra.UpdatedInput
	case c.ToolName == "AskUserQuestion" && len(a.Extra.Answers) > 0:
		var in map[string]any
		_ = json.Unmarshal(c.Input, &in)
		if in == nil {
			in = map[string]any{}
		}
		in["answers"] = a.Extra.Answers
		body["updatedInput"] = in
	default:
		body["updatedInput"] = c.Input
	}
	if perms := permissoesDasSugestoes(c.Suggestions, a.Extra.UpdatedPermissions); len(perms) > 0 {
		body["updatedPermissions"] = perms
	}
	return body
}

// permissoesDasSugestoes deixa passar ao claude SÓ o que for igual a uma das permission_suggestions DESTE pedido ("Permitir sempre" =
// escolher uma sugestão do próprio claude). Qualquer outra coisa (setMode bypassPermissions, addRules amplo, destino mais largo)
// é descartada: o pedido segue permitido uma vez, sem gravar regra, e o descarte vai ao log. Comparação por valor (chaves e
// espaços não importam).
func permissoesDasSugestoes(sugestoes, pedidas []json.RawMessage) []json.RawMessage {
	var ok []json.RawMessage
	for _, p := range pedidas {
		var pv any
		if json.Unmarshal(p, &pv) != nil {
			log.Printf("podiumd: updated_permissions descartado (JSON inválido)")
			continue
		}
		achou := false
		for _, s := range sugestoes {
			var sv any
			if json.Unmarshal(s, &sv) == nil && reflect.DeepEqual(pv, sv) {
				achou = true
				break
			}
		}
		if achou {
			ok = append(ok, p)
		} else {
			log.Printf("podiumd: updated_permissions descartado (não é uma das sugestões do pedido)")
		}
	}
	return ok
}
