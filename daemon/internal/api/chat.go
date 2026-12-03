package api

import "encoding/json"

// Contrato do modo chat (plano 67a, aditivo). O JSON bruto do claude (stream-json) NUNCA sai do daemon: ele é instável entre
// versões e pode ter segredo. O app só vê o ChatEvent normalizado abaixo, que também serve ao Codex no futuro.

// Tipos de ChatEvent.Kind.
const (
	ChatTurnStart   = "turn_start"
	ChatTextDelta   = "text_delta"
	ChatThinking    = "thinking"
	ChatMessage     = "message"
	ChatTool        = "tool"
	ChatAsk         = "ask"
	ChatAskResolved = "ask_resolved"
	ChatArtifact    = "artifact"
	ChatBackground  = "background"
	ChatCompact     = "compact"
	ChatTurnEnd     = "turn_end"
	ChatError       = "error"
	ChatGap         = "gap"
	ChatQueue       = "queue" // plano 92: a fila de mensagens do dono (sem seq: não entra no anel; cada conexão recebe o retrato atual)
)

// Tipos de ChatAsk.Kind (o mesmo item da fila "Precisa de você": QueueItem.ID == ChatAsk.QueueID).
const (
	AskPermission = "permission" // can_use_tool de uma ferramenta (QueueItem.Kind "aprovacao")
	AskQuestion   = "question"   // AskUserQuestion (QueueItem.Kind "pergunta")
	AskPlan       = "plan"       // ExitPlanMode (QueueItem.Kind "plano")
)

// Estados de ChatTool.Status.
const (
	ToolRunning = "running"
	ToolOK      = "ok"
	ToolError   = "error"
	ToolWaiting = "waiting" // pediu permissão e espera a decisão
)

// Classes de tamanho do artifact (calculadas no daemon; o app só pode promover de inline para painel).
const (
	ArtifactInline = "inline"
	ArtifactPanel  = "panel"
)

// Tipos de bloco de ChatBlock.Type.
const (
	BlockText     = "text"
	BlockToolUse  = "tool_use"
	BlockToolRes  = "tool_result"
	BlockImage    = "image"
	BlockThinking = "thinking"
)

// ChatEvent é um evento normalizado de uma sessão em modo chat. Seq cresce de 1 em 1 por sessão e vale entre reconexões
// enquanto o daemon não reinicia (o anel em memória guarda os últimos ~2.000 eventos ou 4 MB). Só o campo do Kind existe.
type ChatEvent struct {
	Seq  int64  `json:"seq"`
	TS   string `json:"ts"` // RFC 3339 UTC
	Kind string `json:"kind"`
	// Turn numera os turnos da sessão desde que o runner subiu (1, 2, …); 0 fora de turno.
	Turn int `json:"turn,omitempty"`

	// text_delta: Block é o índice do bloco de texto dentro da mensagem; Text, o pedaço novo.
	Block int    `json:"block,omitempty"`
	Text  string `json:"text,omitempty"`
	// thinking: estimativa de tokens de pensamento do turno até agora.
	Tokens int `json:"tokens,omitempty"`
	// message: mensagem completa (usuário ou assistente), depois do streaming.
	Role   string      `json:"role,omitempty"`
	Blocks []ChatBlock `json:"blocks,omitempty"`
	// tool, ask, ask_resolved, artifact, background, compact, turn_end, error, gap.
	Tool       *ChatToolEvent     `json:"tool,omitempty"`
	Ask        *ChatAskEvent      `json:"ask,omitempty"`
	Resolved   *ChatResolved      `json:"resolved,omitempty"`
	Artifact   *ChatArtifactEvent `json:"artifact,omitempty"`
	Background []ChatBgTask       `json:"background,omitempty"`
	Compact    *ChatCompactEvent  `json:"compact,omitempty"`
	TurnEnd    *ChatTurnEndEvent  `json:"turn_end,omitempty"`
	Error      *ChatErrorEvent    `json:"error,omitempty"`
	Gap        *ChatGapEvent      `json:"gap,omitempty"`
	Queue      *ChatQueueEvent    `json:"queue,omitempty"`
}

// ChatBlock é um bloco de uma mensagem. Para tool_use, Name e Input; para tool_result, ToolID, Text e IsError; para image,
// MediaType e Data (base64, só de imagens que o dono anexou; o daemon não devolve imagem lida pelo agente).
type ChatBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ToolID    string          `json:"tool_id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
	MediaType string          `json:"media_type,omitempty"`
	Data      string          `json:"data,omitempty"`
}

// ChatToolEvent é o estado de uma chamada de ferramenta (um evento por mudança de estado; o ID é o do tool_use). Output vem
// cortado (Truncated=true) e já com segredo mascarado.
type ChatToolEvent struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input,omitempty"`
	Status    string          `json:"status"`
	Output    string          `json:"output,omitempty"`
	Truncated bool            `json:"truncated,omitempty"`
}

// ChatAskEvent é um pedido que espera o dono. QueueID é o id do item da fila (decidir em qualquer lugar fecha em todos).
// Permission: Tool/Input/Description/BlockedPath e Suggestions (texto claro do "Permitir sempre"). Question: Questions.
// Plan: Plan em markdown.
type ChatAskEvent struct {
	QueueID     string           `json:"queue_id"`
	Kind        string           `json:"kind"`
	Tool        string           `json:"tool,omitempty"`
	Input       json.RawMessage  `json:"input,omitempty"`
	Description string           `json:"description,omitempty"`
	BlockedPath string           `json:"blocked_path,omitempty"`
	Suggestions []ChatSuggestion `json:"suggestions,omitempty"`
	Questions   []ChatQuestion   `json:"questions,omitempty"`
	Plan        string           `json:"plan,omitempty"`
	Risk        string           `json:"risk,omitempty"`
}

// ChatSuggestion é uma `permission_suggestion` do claude em texto claro. Raw guarda o objeto original para devolver em
// DecideRequest.UpdatedPermissions sem o app interpretar nada (Q8: o destino é o que o claude propõe).
type ChatSuggestion struct {
	Label string          `json:"label"`
	Raw   json.RawMessage `json:"raw"`
}

// ChatQuestion é uma pergunta do AskUserQuestion (1 a 4 por pedido; 2 a 4 opções cada).
type ChatQuestion struct {
	Question    string       `json:"question"`
	Header      string       `json:"header,omitempty"`
	MultiSelect bool         `json:"multi_select,omitempty"`
	Options     []ChatOption `json:"options"`
}

// ChatOption é uma opção de pergunta; Preview é texto monoespaçado opcional.
type ChatOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Preview     string `json:"preview,omitempty"`
}

// ChatResolved fecha um ask: Decision "aprovar" ou "negar"; By "dono", "orquestradora:<id>", "terminal", "expirou" ou
// "sessao_encerrada" (igual a QueueItem.DecidedBy/Reason).
type ChatResolved struct {
	QueueID  string `json:"queue_id"`
	Decision string `json:"decision"`
	By       string `json:"by"`
}

// ChatArtifactEvent: o agente gravou (Write/Edit/MultiEdit/NotebookEdit) um arquivo de prévia (html, htm, md, svg, png, jpg,
// jpeg, gif, webp) dentro da pasta da sessão. Version sobe a cada gravação do mesmo caminho. SizeClass é "inline" ou "panel"
// pelo critério do plano 67 (§6.4); um artifact que já foi ao painel continua "panel" nas versões seguintes.
type ChatArtifactEvent struct {
	ID        string `json:"id"`
	Path      string `json:"path"` // absoluto, dentro da pasta da sessão
	Title     string `json:"title"`
	Type      string `json:"type"` // html | md | svg | image
	Version   int    `json:"version"`
	SizeClass string `json:"size_class"`
	Bytes     int64  `json:"bytes"`
}

// ChatBgTask é uma tarefa em segundo plano da sessão (Bash em background, subagente).
type ChatBgTask struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Status      string `json:"status"` // running | done | failed
}

// ChatCompactEvent: /compact ou compactação automática.
type ChatCompactEvent struct {
	Trigger    string `json:"trigger"` // manual | auto
	PreTokens  int    `json:"pre_tokens"`
	PostTokens int    `json:"post_tokens"`
}

// ChatTurnEndEvent fecha o turno. CostUSD é só uma prévia (equivalente API): a fonte de custo continua o coletor.
// Plano 87: tudo aqui é DAQUELE turno (CostUSD é o delta do acumulado do claude, não o total da sessão).
type ChatTurnEndEvent struct {
	OK              bool    `json:"ok"`
	Interrupted     bool    `json:"interrupted,omitempty"`
	CostUSD         float64 `json:"cost_usd"`
	InputTokens     int     `json:"input_tokens"`                // com o cache lido e o criado
	CacheReadTokens int     `json:"cache_read_tokens,omitempty"` // parte de InputTokens que veio do cache
	OutputTokens    int     `json:"output_tokens"`
	DurationMS      int64   `json:"duration_ms"`
}

// ChatErrorEvent: falha do runner ou do claude. Fatal=true quando o processo morreu (o app oferece "Abrir no terminal").
type ChatErrorEvent struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Fatal   bool   `json:"fatal,omitempty"`
}

// ChatGapEvent: o cliente pediu `since` que já saiu do anel. Ele deve carregar o histórico em
// GET /v1/sessions/{id}/conversation e seguir a partir de OldestSeq.
type ChatGapEvent struct {
	OldestSeq int64 `json:"oldest_seq"`
	LastSeq   int64 `json:"last_seq"`
}

// ChatAnexo é um anexo de POST /messages. Imagem: MediaType image/png|jpeg|gif|webp e Data em base64 (vira bloco de imagem de
// verdade). Outro arquivo: Path de uma cópia feita por POST /anexos (o caminho vai no texto).
type ChatAnexo struct {
	Name      string `json:"name,omitempty"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	Path      string `json:"path,omitempty"`
}

// ChatMessageRequest é o corpo de POST /v1/sessions/{id}/messages. ClientID (obrigatório, até 100 bytes) torna o envio
// idempotente: repetir o mesmo ClientID não envia duas vezes.
type ChatMessageRequest struct {
	ClientID string      `json:"client_id"`
	Text     string      `json:"text"`
	Anexos   []ChatAnexo `json:"anexos,omitempty"`
}

// ChatMessageResponse é a resposta 202 de POST /messages. Queued=true: a mensagem entrou com um turno em andamento e espera
// a vez. Duplicate=true: o ClientID já tinha sido aceito (nada foi enviado de novo).
type ChatMessageResponse struct {
	ClientID  string `json:"client_id"`
	Queued    bool   `json:"queued"`
	Duplicate bool   `json:"duplicate"`
	// ID (plano 92) identifica a mensagem na fila do daemon (é o client_id): DELETE /v1/sessions/{id}/messages/{id} a cancela
	// enquanto ela espera. Só vem com Queued=true.
	ID string `json:"id,omitempty"`
	// RotatedTo (plano 22): a sessão já tinha passado do teto de contexto e a troca esperava o dono enviar; a troca rodou e esta
	// mensagem foi para a sessão nova (id aqui). Vazio = a mensagem entrou na própria sessão.
	RotatedTo string `json:"rotated_to,omitempty"`
}

// Ações de ChatQueueEvent.Action (plano 92).
const (
	QueueEnqueued = "enqueued" // mensagem do dono entrou na fila (turno em andamento)
	QueueCanceled = "canceled" // o dono cancelou
	QueueSent     = "sent"     // o turno fechou e as pendentes saíram JUNTAS numa mensagem só
	QueueSnapshot = "snapshot" // retrato entregue a quem acabou de conectar
	QueueLost     = "lost"     // o agente morreu com mensagens na fila
)

// ChatQueued é uma mensagem do dono que espera o turno fechar. Os anexos vão sem os bytes (só para mostrar).
type ChatQueued struct {
	ID     string            `json:"id"` // o client_id do POST /messages
	Text   string            `json:"text"`
	Anexos []ChatQueuedAnexo `json:"anexos,omitempty"`
	TS     string            `json:"ts"`
}

// ChatQueuedAnexo é o anexo de uma mensagem na fila, sem o conteúdo.
type ChatQueuedAnexo struct {
	Name      string `json:"name,omitempty"`
	MediaType string `json:"media_type,omitempty"`
	Path      string `json:"path,omitempty"`
}

// ChatQueueEvent (kind "queue", plano 92) é SEMPRE o retrato completo da fila no daemon: o app troca a fila local por Items,
// sem somar. Version cresce a cada mudança (ignore um retrato com versão menor que a que já tem). IDs são as mensagens
// afetadas pela Action. Não tem seq e não entra no histórico: quem conecta (ou reconecta) recebe o retrato atual primeiro.
type ChatQueueEvent struct {
	Action  string       `json:"action"`
	Version int64        `json:"version"`
	IDs     []string     `json:"ids,omitempty"`
	Items   []ChatQueued `json:"items"`
}

// ChatInterruptResponse é a resposta de POST /interrupt, só depois da confirmação do claude. Interrupted=false: não havia turno.
type ChatInterruptResponse struct {
	Interrupted bool `json:"interrupted"`
}

// ModeRequest é o corpo de POST /v1/sessions/{id}/mode. Só com a sessão parada (senão 409 session_busy).
type ModeRequest struct {
	Mode string `json:"mode"`
}

// PermissionModeRequest é o corpo de POST /v1/sessions/{id}/permission-mode (plano 16).
type PermissionModeRequest struct {
	Mode string `json:"mode"`
}

// UpdateSessionRequest é o corpo de PATCH /v1/sessions/{id} (plano 88): troca o modelo e/ou o esforço da sessão para a PRÓXIMA
// mensagem. Campo ausente = não muda. O modelo é validado contra o catálogo (GET /v1/models) e o esforço contra low|medium|high|xhigh|max e contra os esforços do modelo no catálogo
// (400). Com a sessão viva só vale parada (409 session_busy); o agente é retomado com --resume e o valor novo, sem perder a conversa.
type UpdateSessionRequest struct {
	Model  *string `json:"model,omitempty"`
	Effort *string `json:"effort,omitempty"`
}

// ChatHistory é a resposta de GET /v1/sessions/{id}/conversation (histórico estruturado lido do jsonl do claude, a fonte
// da verdade; o anel em memória só cobre o recente). Mais antigo primeiro; Before pagina para trás (cursor opaco).
type ChatHistory struct {
	Events []ChatEvent `json:"events"`
	Before string      `json:"before,omitempty"`
}

// Motivos da troca de sessão em SessionAnterior.Motivo (plano 199).
const (
	TrocaContexto = "contexto" // o daemon trocou no teto de contexto (rotação, planos 22/91.3/133)
	TrocaRenovada = "renovada" // o dono renovou (plano 07) ou a sessão nasceu de outra pelo mesmo vínculo
)

// SessionAnterior é uma sessão que a atual continua (plano 199, GET /v1/sessions/{id}/anteriores): o elo "de → para" da troca.
// Só leitura, para o app mostrar o histórico acima do chat com um divisor; nada disto vai ao agente.
type SessionAnterior struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// ParaID/ParaTitle: a sessão que a substituiu (a próxima da cadeia, ou a própria sessão consultada).
	ParaID    string `json:"para_id"`
	ParaTitle string `json:"para_title"`
	// TrocouEm é o instante da troca (RFC 3339 UTC; o app mostra em America/Sao_Paulo). Motivo: ver TrocaContexto/TrocaRenovada.
	TrocouEm string `json:"trocou_em"`
	Motivo   string `json:"motivo"`
	// Disponivel: o histórico estruturado da anterior ainda pode ser lido (sessão e transcrição existem). false = o app avisa
	// "histórico indisponível" e segue.
	Disponivel bool `json:"disponivel"`
}

// SessionAnteriores é a resposta de GET /v1/sessions/{id}/anteriores: a cadeia de sessões que a atual continua, da MAIS ANTIGA
// para a mais próxima (a imediatamente anterior é a última). Vazia (items: []) quando a sessão não continua nenhuma.
type SessionAnteriores struct {
	Items []SessionAnterior `json:"items"`
}
