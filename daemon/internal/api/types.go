package api

import "encoding/json"

// Tipos do contrato da API v1. Fonte de verdade da forma dos dados: docs/API.md.
// Espelho TypeScript, GERADO daqui por cmd/gerar-contrato (`go generate ./internal/api`): docs/types.ts. Não edite o types.ts à mão (o preflight confere).
// Regras: tempo em RFC 3339 UTC; dinheiro em US$ (número); ids em UUID v7, menos conta (slug).

// Status da sessão (regras de produto em docs/STACK.md).
const (
	StatusAtiva       = "ativa"
	StatusPrecisaVoce = "precisa_voce"
	StatusParada      = "parada"
	StatusEncerrada   = "encerrada"
)

// Agentes suportados na v1.
const (
	AgentClaude = "claude"
	AgentCodex  = "codex"
)

// Áreas.
const (
	AreaPessoal  = "pessoal"
	AreaTrabalho = "trabalho"
)

// Esforço de raciocínio.
const (
	EffortLow    = "low"
	EffortMedium = "medium"
	EffortHigh   = "high"
	EffortXHigh  = "xhigh"
	EffortMax    = "max"
)

// EffortsValidos são todos os níveis que o daemon conhece (claude --effort e model_reasoning_effort do codex aceitam os cinco;
// verificado em 30/11/2026, ver internal/cost/prices.json). Cada modelo do catálogo declara os seus em ModelInfo.Efforts.
var EffortsValidos = []string{EffortLow, EffortMedium, EffortHigh, EffortXHigh, EffortMax}

// EffortsPadrao é a lista de um modelo do catálogo que não declara esforços (retrocompatível: os quatro níveis de antes do plano 14).
var EffortsPadrao = []string{EffortLow, EffortMedium, EffortHigh, EffortXHigh}

// EffortValido diz se e é um dos níveis conhecidos.
func EffortValido(e string) bool {
	for _, v := range EffortsValidos {
		if v == e {
			return true
		}
	}
	return false
}

// EffortAceito diz se e está na lista (lista vazia = só exige nível conhecido).
func EffortAceito(lista []string, e string) bool {
	if !EffortValido(e) {
		return false
	}
	if len(lista) == 0 {
		return true
	}
	for _, v := range lista {
		if v == e {
			return true
		}
	}
	return false
}

// Risco de um item da fila.
const (
	RiscoBaixo = "baixo"
	RiscoMedio = "medio"
	RiscoAlto  = "alto"
)

// Tipo de item da fila "Precisa de você".
const (
	QueueAprovacao           = "aprovacao"
	QueuePergunta            = "pergunta"
	QueuePlano               = "plano" // plano 67a: ExitPlanMode do modo chat
	QueuePedidoOrquestradora = "pedido_orquestradora"
	// QueueVirarOrquestradora (plano 71): a sessão pede ao dono licença para virar orquestradora (ferramenta tornar_orquestradora).
	// Aprovar marca a sessão; negar não marca e a sessão faz o trabalho ela mesma. Expira em 30 min e então vale como negado.
	QueueVirarOrquestradora = "virar_orquestradora"
	// QueueAutomacao (plano 91.1): o daemon pergunta ao dono, na 1ª vez de cada tipo, se pode fazer uma ação automática (encerrar sessão
	// concluída, rotacionar…). Aprovar grava "sempre" para o tipo e executa a ação pendente; negar grava "nunca". Sem prazo.
	QueueAutomacao = "automacao"
	// QueuePastaExterna (plano 99): a orquestradora quer abrir uma executora em repositório FORA da pasta dela. Na 1ª vez por repositório
	// o dono decide: aprovar grava a raiz git como aprovada (lembrada, revogável) e libera; negar devolve erro à orquestradora. Expira em 30 min e vale como negado.
	QueuePastaExterna = "pasta_externa"
	// QueueCredencial (segredos no Podium): o agente pede uma senha ou chave (ferramenta pedir_credencial). O command é o JSON
	// CredencialPedido (serviço, nomes das variáveis, motivo; NUNCA o valor). O dono digita no cartão e o app grava por
	// POST /v1/credenciais, que aprova o item com a nota = caminho do arquivo. Pelo decide o dono só nega. Expira em 30 min.
	QueueCredencial = "credencial"
)

// QueueKindsPrendemSessao (plano 19): itens da fila que deixam uma ferramenta da sessão esperando o dono SEM passar por hook de
// permissão (o status não os vê sozinho): enquanto algum estiver pendente, a sessão fica em precisa_voce. Aprovação, pergunta e plano
// já viram precisa_voce pelo hook/pré-ferramenta; automação não bloqueia a sessão (é o daemon quem pergunta).
var QueueKindsPrendemSessao = []string{QueuePedidoOrquestradora, QueueVirarOrquestradora, QueuePastaExterna, QueueCredencial}

// QueueItemPrendeSessao diz se o tipo de item está em QueueKindsPrendemSessao.
func QueueItemPrendeSessao(kind string) bool {
	for _, k := range QueueKindsPrendemSessao {
		if k == kind {
			return true
		}
	}
	return false
}

// Situação de um item da fila.
const (
	QueuePendente = "pendente"
	QueueAprovado = "aprovado"
	QueueNegado   = "negado"
)

// Decisão enviada em POST /v1/queue/{id}/decide.
const (
	DecisaoAprovar = "aprovar"
	DecisaoNegar   = "negar"
)

// Provedor da conta.
const (
	ProviderAnthropic = "anthropic"
	ProviderOpenAI    = "openai"
)

// Saúde dos dados de cota de uma conta.
const (
	QuotaOK        = "ok"
	QuotaDegradada = "degradada" // provedor deu 429/erro: valores vêm do cache
)

// Modo da sessão (plano 67a).
const (
	ModeTerminal = "terminal"
	ModeChat     = "chat"
)

// Códigos de erro do envelope.
const (
	CodeInvalidRequest = "invalid_request"
	CodeUnauthorized   = "unauthorized"
	CodeNotFound       = "not_found"
	CodeActiveChildren = "has_active_children"
	// CodeOrchestratorHasChildren (plano 71): "voltar a normal" recusado porque a orquestradora tem executoras vivas.
	CodeOrchestratorHasChildren = "orchestrator_has_children"
	CodeSessionEnded            = "session_ended"
	CodeSessionNotEnded         = "session_not_ended"
	CodeAlreadyDecided          = "already_decided"
	CodeRateLimited             = "rate_limited"
	CodeIdemConflict            = "idempotency_conflict"
	CodeInternal                = "internal"
	CodeNotImplemented          = "not_implemented"
	CodeForbidden               = "forbidden"
	CodeSessionBusy             = "session_busy"
	// Plano 67a: sessão em modo chat não tem terminal (409); o claude instalado não tem o protocolo do chat (424).
	CodeSessionChat     = "session_in_chat_mode"
	CodeChatUnsupported = "chat_unsupported"
	// CodeConflict: o pedido bate com o estado atual (nome ou pasta de conta repetidos, conta com sessão viva; HTTP 409, plano 53).
	CodeConflict = "conflict"
	// CodeTooLarge: corpo maior que o limite da rota (anexo de mais de 20 MB, plano 27).
	CodeTooLarge = "payload_too_large"
	// CodeWorktreeBlocked: o worktree não pode ser removido agora (sujo, não mergeado, sessão ativa); a mensagem diz o que falta.
	CodeWorktreeBlocked = "worktree_not_removable"
	// CodeGone: código de pareamento inválido, usado ou vencido (HTTP 410, plano 09).
	CodeGone = "gone"
	// CodeAgentNotFound: o binário do agente (claude/codex) não foi achado no PATH do daemon (HTTP 424, plano 54); a mensagem diz o PATH usado e o que fazer.
	CodeAgentNotFound = "agent_not_found"
	// CodePreviewFailed: a prévia do app do worktree não subiu (morreu no início ou a porta não abriu; HTTP 424, plano 180); a
	// mensagem traz o fim do log do processo.
	CodePreviewFailed = "preview_failed"
	// CodeMisdirected: o cabeçalho Host da requisição não é um dos permitidos (HTTP 421, defesa contra DNS rebinding, plano 09).
	CodeMisdirected = "misdirected_host"
)

// Tipos de evento em /v1/events.
const (
	EventSessionCreated = "session.created"
	EventSessionUpdated = "session.updated"
	EventSessionStatus  = "session.status"
	EventQueueAdded     = "queue.added"
	EventQueueDecided   = "queue.decided"
	// EventAutomationDone (plano 91.1): o daemon fez uma ação automática e registrou o porquê.
	EventAutomationDone = "automation.done"
	EventCostUpdated    = "cost.updated"
	EventAccountUpdated = "account.updated"
	// EventSessionAutoResume (plano 42): o daemon enviou "continue" sozinho depois de um erro de API.
	EventSessionAutoResume = "session.auto_resume"
	// EventSessionMoveFailed (plano 52): o mover de conta com interrupção falhou; a tela mostra o erro.
	EventSessionMoveFailed = "session.move_failed"
	// EventSessionBudget (plano 59A): a sessão passou de 80% do orçamento (level "aviso") ou chegou a 100% ("esgotado").
	EventSessionBudget = "session.budget"
	// EventSessionRotation (plano 59A): o contexto da sessão passou do teto; ela foi avisada para gravar o estado e parar.
	EventSessionRotation = "session.rotation"
	// EventSessionRotated (plano 91.3): a rotação aconteceu, a sessão nova (new_id) abriu e a antiga (old_id) foi encerrada.
	EventSessionRotated = "session.rotated"
	// EventEffortUpdated (plano 59B): o esforço mudou de estado ou de proposta (Data = Effort). EventEffortApproval: o esforço
	// espera a decisão do dono (Data = Effort; o push do celular escuta este).
	EventEffortUpdated  = "effort.updated"
	EventEffortApproval = "effort.approval"
)

// Session é uma sessão de agente (orquestradora, executora ou normal).
type Session struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	Area     string `json:"area"`
	Agent    string `json:"agent"`
	Model    string `json:"model"`
	Effort   string `json:"effort"`
	// PermissionMode (plano 16): modo de permissão real do claude (default|acceptEdits|plan|auto|bypassPermissions|dontAsk), vindo do
	// stream; só em memória, vazio com a sessão parada/terminal/codex ou antes do init.
	PermissionMode string `json:"permission_mode"`
	Account        string `json:"account"`
	Folder         string `json:"folder"`
	Status         string `json:"status"`
	// StoppedReason (plano 18) diz por que a sessão está parada, quando o daemon sabe: "fim_do_turno",
	// "daemon_reiniciou", "sem_confirmacao" ou "limite_retomadas"; plano 42: "erro_api" (erro de instabilidade da
	// API, a retomada automática vem aí), "erro_api_definitivo" (login, cobrança, pedido inválido: repetir não
	// resolve) e "limite_conta" (cota/limite da conta: só avisa). Vazio quando não está parada (ou não se sabe).
	StoppedReason string `json:"stopped_reason"`
	// StoppedDetail (plano 62): com stopped_reason "background", o que a sessão espera (descrição da tarefa de
	// fundo, ex. "preflight completo" ou "preflight +1"; texto curto, segredos mascarados). Vazio nos demais.
	StoppedDetail string `json:"stopped_detail,omitempty"`
	Orchestrator  bool   `json:"orchestrator"`
	// OrchestratorPending (plano 33): a marca de orquestradora já vale no banco, mas a sessão foi marcada no meio
	// de um turno e o agente ainda não carregou o MCP; o daemon o reabre (resume) quando a sessão parar.
	OrchestratorPending bool `json:"orchestrator_pending"`
	// PendingChange (plano 103): troca de esforço agendada para o fim do turno (em memória; o modelo troca na hora).
	PendingChange *UpdateSessionRequest `json:"pending_change,omitempty"`
	ParentID      *string               `json:"parent_id"`
	Orphan        bool                  `json:"orphan"` // viva, com mãe já encerrada (a orquestradora saiu sozinha)
	// ChildrenActive (plano 16) é o nº de filhas vivas trabalhando (ativa); parada ou esperando o dono não conta (não pode pintar a mãe de verde).
	// Calculado pelo daemon só para orquestradoras (0 nas demais). O status da própria sessão não muda.
	ChildrenActive int `json:"children_active"`
	// CostTotalUSD (plano 16, item G) é o custo da sessão + o de todas as descendentes (filhas, netas;
	// encerradas incluídas), cada sessão contada uma vez. Fonte única da soma; cost_usd segue sendo só o próprio.
	// ChildrenStopped (plano 21) é o nº de filhas vivas paradas que não reportaram concluida (orquestradora; 0 nas demais).
	ChildrenStopped int `json:"children_stopped"`
	// AliveChildren (plano 07, N) é o nº de executoras vivas da orquestradora em qualquer status (0 nas demais). O app deriva
	// "acompanhando N executoras" quando ela está parada com filha viva; o status gravado segue parada.
	AliveChildren int `json:"alive_children"`
	// StoppedAt (plano 21) é quando a sessão entrou em "parada" (RFC 3339 UTC); vazio se não está parada.
	StoppedAt string `json:"stopped_at"`
	// CacheColdSince (plano 24): quando o cache de prompt da sessão parada expira (parada + TTL, RFC 3339 UTC; o app compara
	// com o relógio); vazio se não está parada ou sem preço do modelo. ResumeCostUSD é a estimativa de retomar com o cache frio
	// (contexto regravado como escrita de cache), preenchida junto. Estimativa, não cobrança.
	CacheColdSince string  `json:"cache_frio_desde"`
	ResumeCostUSD  float64 `json:"custo_retomar_usd"`
	CostTotalUSD   float64 `json:"cost_total_usd"`
	ContextTokens  int64   `json:"context_tokens"`
	CostUSD        float64 `json:"cost_usd"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
	EndedAt        *string `json:"ended_at"`
	// RenewedFrom é o id da sessão de que esta nasceu pelo Renovar (plano 07); null nas demais.
	RenewedFrom *string `json:"renewed_from"`
	// Git é o estado de git da pasta da sessão (plano 08). null quando a pasta não é um repositório git
	// ou o daemon ainda não leu. Na lista vem só do que está em cache; o PR completo vem em GET /v1/sessions/{id}.
	Git *GitState `json:"git"`
	// Lean, Skills e Chrome (plano 37, aditivos) são os modos de abertura do Claude registrados na sessão; o resume os repete.
	// Lean: só o MCP do Podium (sem os MCP do usuário). Skills: false = --disable-slash-commands (padrão true). Chrome: integração com o Chrome.
	Lean   bool `json:"lean"`
	Skills bool `json:"skills"`
	Chrome bool `json:"chrome"`
	// ForkedFrom é o id da sessão de que esta nasceu pelo Fork (plano 41, aditivo); null nas demais.
	ForkedFrom *string `json:"forked_from"`
	// OrchestratorReason (plano 58, aditivo) é o motivo que a própria sessão deu ao virar orquestradora (tornar_orquestradora, ex.:
	// "2 frentes: backend e app"); vazio quando o dono a marcou à mão ou ela não é orquestradora.
	OrchestratorReason string `json:"orchestrator_reason"`
	// MovingTo (plano 52, aditivo) é a conta para onde o daemon está movendo a sessão agora (interrompe, troca de conta e
	// retoma); vazio quando não há mudança em curso. Só existe em memória: reinício do daemon a apaga.
	MovingTo string `json:"moving_to,omitempty"`
	// Mode (plano 67a, aditivo) é o modo da sessão: ModeChat (claude -p em stream-json; o padrão das sessões novas de Claude) ou ModeTerminal (PTY,
	// a reserva; o Codex só tem este). PODIUM_CHAT=0 desliga o chat. Daemon antigo não manda o campo: o cliente trata ausente como "terminal".
	Mode string `json:"mode"`
}

// GitState é o estado de git e PR de uma sessão (plano 08). Falha do git/gh nunca derruba a sessão:
// vira `degradado` (texto), com o que se conseguiu ler.
type GitState struct {
	Branch    string       `json:"branch"`
	Ahead     int          `json:"ahead"`  // commits à frente do upstream (ou de origin/main, sem upstream)
	Behind    int          `json:"behind"` // commits atrás
	Dirty     int          `json:"dirty"`  // arquivos alterados ou novos
	Worktree  *GitWorktree `json:"worktree"`
	PR        *GitPR       `json:"pr"`
	Degradado *string      `json:"degradado"`
}

// GitWorktree descreve o worktree que o Podium criou para a sessão (null se a sessão não usa worktree).
type GitWorktree struct {
	Path      string   `json:"path"`
	Branch    string   `json:"branch"`
	Removable bool     `json:"removable"` // limpo, mergeado e sessão encerrada: o dono pode remover
	Blockers  []string `json:"blockers"`  // por que não pode remover agora (vazio se pode)
}

// Estados de um PR e dos checks (enums em português).
const (
	PRAberto   = "aberto"
	PRMergeado = "mergeado"
	PRFechado  = "fechado"

	ChecksOK       = "ok"
	ChecksFalhando = "falhando"
	ChecksPendente = "pendente"
	ChecksNenhum   = "nenhum"
)

// GitPR é o PR da branch da sessão.
type GitPR struct {
	Number int       `json:"number"`
	State  string    `json:"state"` // aberto | mergeado | fechado
	URL    string    `json:"url"`
	Checks GitChecks `json:"checks"`
	// HeadSHA (plano 58) é o commit da ponta do PR; a integradora o compara com o sha da última revisão. Vazio se desconhecido.
	HeadSHA string `json:"head_sha,omitempty"`
	// MergeSHA (planos 178 e 184) é o commit de merge no remoto, só em PR mergeado; o deploy confere o checkout contra ele. Vazio se desconhecido.
	MergeSHA string `json:"merge_sha,omitempty"`
}

// GitChecks resume os checks do PR.
type GitChecks struct {
	State   string `json:"state"` // ok | falhando | pendente | nenhum
	Total   int    `json:"total"`
	Failing int    `json:"failing"`
	Pending int    `json:"pending"`
}

// WorktreeRemoveRequest é o corpo de POST /v1/sessions/{id}/worktree/remove. Sem confirm=true, 400.
type WorktreeRemoveRequest struct {
	Confirm bool `json:"confirm"`
}

// WorktreeRemoved é a resposta de remover o worktree. Repetir a chamada devolve already=true.
type WorktreeRemoved struct {
	Removed       bool   `json:"removed"`
	Already       bool   `json:"already"`
	Path          string `json:"path"`
	Branch        string `json:"branch"`
	BranchDeleted bool   `json:"branch_deleted"` // só se a branch já estava em origin/main
}

// SessionList é a resposta de GET /v1/sessions.
type SessionList struct {
	Items []Session `json:"items"`
}

// ApprovedFolder (plano 99) é um repositório que o dono aprovou para as orquestradoras abrirem executoras fora da pasta delas.
type ApprovedFolder struct {
	Root       string `json:"root"`        // caminho canônico da raiz (git toplevel), sem links simbólicos
	ApprovedAt string `json:"approved_at"` // UTC
	ApprovedBy string `json:"approved_by"`
	SessionID  string `json:"session_id"` // a orquestradora que pediu na 1ª vez (informativo)
}

// ApprovedFolders é a resposta de GET /v1/approved-folders.
type ApprovedFolders struct {
	Items []ApprovedFolder `json:"items"`
}

// CreateSessionRequest é o corpo de POST /v1/sessions. A conta é obrigatória: o dono escolhe.
type CreateSessionRequest struct {
	Title        string  `json:"title"`
	Area         string  `json:"area"`
	Agent        string  `json:"agent"`
	Model        string  `json:"model"`
	Effort       string  `json:"effort"`
	Account      string  `json:"account"`
	Folder       string  `json:"folder"`
	Orchestrator bool    `json:"orchestrator"`
	ParentID     *string `json:"parent_id"`
	Prompt       string  `json:"prompt"`
	Worktree     bool    `json:"worktree"`
	// NoWorktree (plano 99, aditivo): worktree:false EXPLÍCITO de uma orquestradora. Sem ele (e sem worktree:true), o daemon cria o worktree
	// sozinho quando outra sessão viva já usa a mesma pasta/repositório; com ele, nunca cria.
	NoWorktree bool `json:"no_worktree,omitempty"`
	// CreateFolder (plano 13, aditivo): com true e a pasta inexistente, o daemon faz mkdir -p, só dentro do home.
	CreateFolder bool `json:"create_folder,omitempty"`
	// Lean, Skills e Chrome (plano 37, aditivos; só Claude, o Codex os ignora): lean=true abre só com o MCP do Podium (sem os
	// MCP do usuário); skills=false abre com --disable-slash-commands (omitido = true); chrome=true liga a integração do Chrome.
	// Ficam registrados na sessão e o resume os repete. Omitidos, a sessão abre como antes (todos os MCP e skills, sem Chrome).
	Lean   bool  `json:"lean,omitempty"`
	Skills *bool `json:"skills,omitempty"`
	Chrome bool  `json:"chrome,omitempty"`
	// Conectores (plano 25, aditivo; só Claude): nomes ou ids (ver GET /connectors) de conectores MCP a ligar ALÉM dos que a sessão já
	// herda. Sessão filha herda os conectores ligados da mãe no instante em que é criada (renovar/rotacionar/fork herdam da origem); o
	// MCP do Podium sempre vem. Nome que a conta/pasta não enxerga é 400 e nada é criado.
	Conectores []string `json:"conectores,omitempty"`
	// SemHerdarConectores é interno (nunca vem da API): sessões automáticas do daemon (a revisora de PR) abrem só com o MCP do Podium.
	SemHerdarConectores bool `json:"-"`
	// IDFixo é interno (nunca vem da API; plano 69): o id que a sessão terá, escolhido por quem a cria (o daemon grava o vínculo da
	// conversa do funcionário ANTES de criar, para o launcher já achar a sessão como somente leitura). Vazio = UUID novo.
	IDFixo string `json:"-"`
	// ForkArquivo é interno (nunca vem da API; plano 72): arquivo de sessão do Claude de que a conversa nasce (`--resume <arquivo> --fork-session`),
	// mesmo sem uma sessão do Podium de origem (o `claude -p` do funcionário). Vazio = conversa nova.
	ForkArquivo string `json:"-"`
	// Lab (plano 23, aditivo; só Claude): liga o "laboratório de economia de tokens" nesta sessão (tool search, hook do rtk, MCP da
	// serena, conforme o que o daemon tem configurado). Omitido = desligado. Fica registrado e o resume e a rotação o repetem.
	Lab bool `json:"lab,omitempty"`
	// BudgetUSD (plano 59A, aditivo): orçamento da sessão em US$ (só o custo próprio, sem executoras). Omitido = sem
	// orçamento. Com ele o daemon avisa em 80% e manda a sessão registrar o estado e parar em 100%.
	BudgetUSD *float64 `json:"budget_usd,omitempty"`
	// Mode (plano 67a, aditivo): "chat" ou "terminal". Omitido: "chat" para Claude (plano 67c/67f; cai para "terminal", com a causa no
	// log, se o claude instalado não fala o protocolo) e "terminal" para o Codex. "chat" só vale em Claude e com o daemon sem
	// PODIUM_CHAT=0; fora disso é 400 (invalid_request) ou 424 (chat_unsupported) com a causa.
	Mode string `json:"mode,omitempty"`
	// Papel, Ciclo e PlanN (plano 59B, aditivos; só quem tem mãe): abrem a sessão como parte do ciclo de um esforço. Papel é
	// planejar | cortar_orcamento | executar | revisar | decidir; Ciclo é o nome do esforço da orquestradora; PlanN o número do plano
	// que a executora cumpre. O daemon confere o estado do ciclo (nada executa sem aprovação) e preenche modelo, effort e
	// orçamento quando omitidos. Omitidos os três, a sessão abre como antes.
	Papel string `json:"papel,omitempty"`
	Ciclo string `json:"ciclo,omitempty"`
	PlanN int    `json:"plan_n,omitempty"`
	// PlanoArquivo (plano 52, aditivo): com papel=executar, a executora cumpre o plano em arquivo (NN-*.md da pasta do esforço, registrado
	// no banco) em vez de um plano de proposta aprovada. Só vale em esforço sem proposta (adotado da pasta ou criado por criar_plano).
	PlanoArquivo bool `json:"plano_arquivo,omitempty"`
}

// InputRequest é o corpo de POST /v1/sessions/{id}/input (prompt ao agente).
type InputRequest struct {
	Text string `json:"text"`
}

// AnexoSalvo é a resposta de POST /v1/sessions/{id}/anexos (plano 27): a cópia estável do arquivo arrastado.
type AnexoSalvo struct {
	Path  string `json:"path"`  // caminho absoluto da cópia no computador do daemon
	Name  string `json:"name"`  // nome da cópia (saneado, com prefixo de data e hora)
	Bytes int64  `json:"bytes"` // tamanho gravado
	Type  string `json:"type"`  // image/png, image/jpeg, image/gif, image/webp ou application/pdf
}

// RenameRequest é o corpo de POST /v1/sessions/{id}/rename.
type RenameRequest struct {
	Title string `json:"title"`
}

// ResumeRequest é o corpo de POST /v1/sessions/{id}/resume. Conta vazia mantém a original.
type ResumeRequest struct {
	Account string `json:"account"`
}

// MoveRequest é o corpo de POST /v1/sessions/{id}/move (plano 52). Account é a conta de destino (obrigatória, diferente da
// atual). Interrupt: true autoriza interromper o turno em andamento (Esc), esperar a sessão parar, encerrar, retomar na conta
// nova e mandar a mensagem de retomada; sem ele, sessão trabalhando recusa (409).
type MoveRequest struct {
	Account   string `json:"account"`
	Interrupt bool   `json:"interrupt"`
}

// SessionMoveFailedData é o Data de session.move_failed. Ended: a sessão já tinha sido encerrada quando a retomada falhou
// (ela está no Histórico, na conta antiga; retome de lá). Sem Ended, nada mudou além de o turno ter sido interrompido.
type SessionMoveFailedData struct {
	SessionID string `json:"session_id"`
	Account   string `json:"account"`
	Error     string `json:"error"`
	Ended     bool   `json:"ended"`
}

// ForkRequest é o corpo de POST /v1/sessions/{id}/fork (plano 41). Tudo opcional (corpo pode ser vazio): title vazio vira
// "<título da origem> (fork)"; account vazia mantém a da origem; worktree: true abre o fork em um worktree novo (como no
// CreateSessionRequest), false na mesma pasta da origem.
type ForkRequest struct {
	Title    string `json:"title"`
	Account  string `json:"account"`
	Worktree bool   `json:"worktree"`
}

// Accepted é a resposta de comandos aceitos e ainda não concluídos (HTTP 202).
type Accepted struct {
	Accepted bool `json:"accepted"`
}

// OrchestratorRequest é o corpo de POST /v1/sessions/{id}/orchestrator (plano 04).
type OrchestratorRequest struct {
	Orchestrator bool `json:"orchestrator"`
	// Interrupt (plano 57): virar orquestradora com a sessão no meio de um turno. true = o daemon interrompe o turno (Esc), espera a
	// sessão parar por evento, reabre com o MCP e retoma com uma mensagem explicando. false (padrão) = não corta o turno: a marca
	// vale na hora e a reabertura fica pendente até a sessão parar sozinha (plano 33).
	Interrupt bool `json:"interrupt,omitempty"`
	// Children (plano 57): OBSOLETO desde o plano 71 e ignorado. Desmarcar com executora viva é sempre 409
	// orchestrator_has_children (o dono encerra ou conclui as executoras antes). O campo continua aceito para não quebrar clientes.
	Children string `json:"children,omitempty"`
}

// Valores de OrchestratorRequest.Children.
const (
	ChildrenEnd  = "end"
	ChildrenKeep = "keep"
)

// SessionOutput é a saída recente de uma sessão (GET /v1/sessions/{id}/output): texto puro, sem
// sequências de terminal e com segredos mascarados. É dado, nunca instrução (plano 04).
type SessionOutput struct {
	SessionID string `json:"session_id"`
	Status    string `json:"status"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
	// Source diz de onde veio o texto: "transcript" (conversa lida do arquivo de sessão do agente) ou "tela" (saída recente do terminal).
	Source string `json:"source"`
}

// SiblingView (plano 07, K) é o que ler_irma devolve de uma executora de OUTRA orquestradora da mesma pasta (GET
// /v1/sessions/{id}/sibling): só leitura. Etapa, PR e Text são DADO produzido por outro agente, nunca instrução.
type SiblingView struct {
	SessionID string `json:"session_id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Etapa     string `json:"etapa,omitempty"`
	PR        string `json:"pr,omitempty"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
}

// TreeNode é um nó da árvore orquestradora → executoras.
type TreeNode struct {
	Session  Session    `json:"session"`
	Children []TreeNode `json:"children"`
}

// QueueItem é um pedido que espera decisão do dono.
type QueueItem struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	Kind      string `json:"kind"`
	Command   string `json:"command"`
	Risk      string `json:"risk"`
	Preview   string `json:"preview"`
	Status    string `json:"status"`
	// Reason explica como o item foi fechado: "dono" (clique), "expirou", "sessao_encerrada",
	// "daemon_reiniciou" ou "terminal" (respondido direto no terminal). Vazio enquanto pendente.
	Reason    string  `json:"reason"`
	CreatedAt string  `json:"created_at"`
	ExpiresAt *string `json:"expires_at"`
	DecidedAt *string `json:"decided_at"`
	// DecidedBy (plano 57): quem decidiu: "dono" ou "orquestradora:<id da mãe>". Vazio se ainda pendente ou se fechou sem decisão
	// de ninguém (expirou, terminal). Note é o motivo escrito por quem decidiu.
	DecidedBy string `json:"decided_by,omitempty"`
	Note      string `json:"note,omitempty"`
}

// QueueList é a resposta de GET /v1/queue.
type QueueList struct {
	Items []QueueItem `json:"items"`
}

// DecideRequest é o corpo de POST /v1/queue/{id}/decide.
type DecideRequest struct {
	Decision string `json:"decision"`
	// Plano 67a (aditivos, só itens do modo chat): Answers responde um item `pergunta` (chave = texto da pergunta, valor = label
	// da opção; multi-seleção separa por ", "); UpdatedInput substitui o input da ferramenta ao aprovar; Note é o motivo da negação
	// (volta ao claude como mensagem); UpdatedPermissions devolve uma ChatSuggestion.Raw para "Permitir sempre".
	Answers            map[string]string `json:"answers,omitempty"`
	UpdatedInput       json.RawMessage   `json:"updated_input,omitempty"`
	Note               string            `json:"note,omitempty"`
	UpdatedPermissions []json.RawMessage `json:"updated_permissions,omitempty"`
}

// QueuePedidoRequest é o corpo de POST /v1/queue/requests (plano 05, item E): a orquestradora pede ao
// dono algo que só ele decide. Com token de escopo, session_id é sempre a sessão dona do token.
type QueuePedidoRequest struct {
	SessionID string `json:"session_id,omitempty"`
	Text      string `json:"text"`
}

// QuotaWindow é o uso de uma janela de cota. ResetsAt é null quando a janela não tem horário de reinício (plano 80): sem leitura da
// conta, ou o provedor informou a janela sem reinício (janela inativa, sem uso nela).
type QuotaWindow struct {
	UsedPct  float64 `json:"used_pct"`
	ResetsAt *string `json:"resets_at"`
}

// Account é uma conta de provedor com uso nas janelas de 5 h e 7 dias.
type Account struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	Provider  string      `json:"provider"`
	Window5h  QuotaWindow `json:"window_5h"`
	Window7d  QuotaWindow `json:"window_7d"`
	Quota     string      `json:"quota_status"`
	UpdatedAt string      `json:"updated_at"`
	// Plano 53: estado do login (separado da cota), de onde vêm os dados do agente e quantas sessões vivas usam a conta.
	Login        string `json:"login"`
	Folder       string `json:"folder"`
	LiveSessions int    `json:"live_sessions"`
	// Plano 72: por que a cota não está em dia (vazio quando quota_status é "ok"). A tela traduz em texto e ação.
	QuotaReason string `json:"quota_reason,omitempty"`
	// Plano 108: "não usar em automação": o daemon nunca escolhe esta conta sozinho para continuar uma sessão sem cota.
	NoAutomation bool `json:"no_automation"`
}

// Motivo da cota fora de dia (Account.quota_reason, plano 72).
const (
	QuotaReasonRenewing        = "renewing_login"   // o token venceu e o daemon está renovando pelo próprio claude
	QuotaReasonLoginExpired    = "login_expired"    // o token venceu e a renovação automática não deu certo: falta fazer login de novo
	QuotaReasonLoginInvalid    = "login_invalid"    // o provedor recusou o login (401/403): falta fazer login de novo
	QuotaReasonNoLogin         = "no_login"         // não há login na pasta da conta
	QuotaReasonLoginIncomplete = "login_incomplete" // há item da conta no Keychain, mas sem a credencial de acesso: falta fazer login de novo (plano 80)
	QuotaReasonRateLimited     = "rate_limited"     // o provedor limitou as consultas (429): o daemon tenta de novo sozinho
	QuotaReasonUnavailable     = "unavailable"      // rede ou provedor fora: o daemon tenta de novo sozinho
	QuotaReasonNoReading       = "no_reading"       // ainda não há leitura nenhuma (Codex: aparece depois da primeira sessão)
	QuotaReasonStale           = "stale"            // Codex: a leitura é antiga (o Codex só informa durante uma sessão)
)

// AccountLoginFlow é o login de uma conta feito pelo daemon (plano 72): `claude auth login` ou `codex login`, que abrem o navegador
// deste Mac. GET/POST/DELETE /v1/accounts/{id}/login.
type AccountLoginFlow struct {
	Account string `json:"account"`
	// State: idle (nenhum login em andamento), waiting (esperando o navegador ou o código), ok, failed, canceled.
	State string `json:"state"`
	// URL da página de login, para abrir de novo se o navegador não abriu (vazio até o agente mostrar).
	URL string `json:"url,omitempty"`
	// AcceptsCode: o agente aceita colar o código mostrado no fim do login (Claude).
	AcceptsCode bool   `json:"accepts_code"`
	Message     string `json:"message,omitempty"`
	StartedAt   string `json:"started_at,omitempty"`
}

// Estados de AccountLoginFlow.State.
const (
	LoginFlowIdle     = "idle"
	LoginFlowWaiting  = "waiting"
	LoginFlowOK       = "ok"
	LoginFlowFailed   = "failed"
	LoginFlowCanceled = "canceled"
)

// AccountLoginCodeRequest é o corpo de POST /v1/accounts/{id}/login/code.
type AccountLoginCodeRequest struct {
	Code string `json:"code"`
}

// Estado do login de uma conta (Account.login).
const (
	LoginOK      = "logged_in"
	LoginOut     = "logged_out" // o agente nunca foi logado nessa pasta: falta "Fazer login"
	LoginUnknown = "unknown"    // não deu para ler (ex.: Keychain bloqueado)
)

// Onde ficam os dados do agente (Account.folder).
const (
	FolderDefault = "default" // pasta padrão do agente (~/.claude, ~/.codex)
	FolderOwn     = "own"     // pasta criada pelo Podium em <dados>/contas/<id>
	FolderCustom  = "custom"  // outra pasta existente
)

// CreateAccountRequest é o corpo de POST /v1/accounts. provider: claude (ou anthropic) e codex (ou openai).
// Sem dir e sem own_folder a conta usa a pasta padrão do agente.
type CreateAccountRequest struct {
	Name      string `json:"name"`
	Provider  string `json:"provider"`
	Dir       string `json:"dir,omitempty"`
	OwnFolder bool   `json:"own_folder,omitempty"`
}

// RenameAccountRequest é o corpo de PATCH /v1/accounts/{id}.
type RenameAccountRequest struct {
	Name string `json:"name,omitempty"`
	// NoAutomation (plano 108): marca/desmarca "não usar em automação". Nil = não muda.
	NoAutomation *bool `json:"no_automation,omitempty"`
}

// AccountSuggestion é uma conta detectada neste Mac (GET /v1/accounts/sugestoes). Nunca é gravada sozinha.
type AccountSuggestion struct {
	Provider   string `json:"provider"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	Login      string `json:"login"`
	Registered bool   `json:"registered"`
}

// AccountSuggestionList é a resposta de GET /v1/accounts/sugestoes.
type AccountSuggestionList struct {
	Items []AccountSuggestion `json:"items"`
}

// AccountList é a resposta de GET /v1/accounts.
type AccountList struct {
	Items []Account `json:"items"`
}

// CostRow é uma linha de custo (por modelo, executora, tarefa, sessão ou dia).
type CostRow struct {
	Key       string  `json:"key"`
	Label     string  `json:"label"`
	Model     string  `json:"model"`
	Agent     string  `json:"agent"`
	SessionID *string `json:"session_id"`
	// Project é a pasta do projeto (nome da última pasta do cwd); só nas linhas por sessão, ausente nas demais.
	Project string `json:"project,omitempty"`
	// Account é o id da conta de uma linha por sessão (plano 66); ausente nas demais e quando a sessão não tem conta.
	Account     string  `json:"account,omitempty"`
	TokensIn    int64   `json:"tokens_in"`
	TokensOut   int64   `json:"tokens_out"`
	TokensCache int64   `json:"tokens_cache"`
	CostUSD     float64 `json:"cost_usd"`
}

// CostDay é o gasto de um dia (data no fuso America/Sao_Paulo, AAAA-MM-DD).
type CostDay struct {
	Date    string  `json:"date"`
	CostUSD float64 `json:"cost_usd"`
	// ByAccount divide o dia por conta (id da conta -> US$; "_sem_conta" para o que não tem conta). Plano 66: só vem
	// no resumo de todas as contas (sem ?account) e só com as contas que gastaram no dia; ausente quando filtrado.
	ByAccount map[string]float64 `json:"by_account,omitempty"`
}

// CostTokenTypes divide os tokens de um ponto da série por tipo (plano 39).
type CostTokenTypes struct {
	Input      int64 `json:"input"`       // entrada nova (sem cache)
	CacheRead  int64 `json:"cache_read"`  // cache lido
	CacheWrite int64 `json:"cache_write"` // cache escrito (5 min + 1 h)
	Output     int64 `json:"output"`      // saída
}

// CostTokenPoint é o uso de tokens de um dia ou de uma hora (plano 39). T = "AAAA-MM-DD" (day) ou "AAAA-MM-DDTHH" (hour),
// sempre no fuso America/Sao_Paulo. ByAccount e ByModel somam os tokens do ponto (todos os tipos) por conta e por modelo
// (id do modelo como vem do banco); só trazem quem usou no ponto, e nunca são nulos.
type CostTokenPoint struct {
	T         string           `json:"t"`
	ByType    CostTokenTypes   `json:"by_type"`
	ByAccount map[string]int64 `json:"by_account"`
	ByModel   map[string]int64 `json:"by_model"`
}

// CostTokenSeries é a série de tokens do período (plano 39): um ponto por dia ou, em ?days=1 ("Hoje"), um por hora.
// Os dias sem uso vêm com zeros; em "hour" a série vai da hora 0 até a hora atual.
type CostTokenSeries struct {
	Granularity string           `json:"granularity"` // "day" | "hour"
	Points      []CostTokenPoint `json:"points"`
}

// CostNoAccount é a chave de "sem conta" em by_account, em CostDay.ByAccount e no filtro ?account= (plano 66).
const CostNoAccount = "_sem_conta"

// CostTotals são os totais do cabeçalho do Dashboard.
type CostTotals struct {
	TodayUSD           float64 `json:"today_usd"`
	Last7dUSD          float64 `json:"last_7d_usd"`
	MonthProjectionUSD float64 `json:"month_projection_usd"`
	TokensToday        int64   `json:"tokens_today"`
	// ColdCacheUSD (plano 110): gasto da janela com escritas grandes de cache (cache frio), US$.
	ColdCacheUSD float64 `json:"cold_cache_usd"`
}

// CostAlert é um alerta de desperdício.
type CostAlert struct {
	Kind      string  `json:"kind"`
	SessionID *string `json:"session_id"`
	Message   string  `json:"message"`
}

// CostSummary é a resposta de GET /v1/cost/summary.
type CostSummary struct {
	Totals    CostTotals `json:"totals"`
	ByDay     []CostDay  `json:"by_day"`
	ByModel   []CostRow  `json:"by_model"`
	BySession []CostRow  `json:"by_session"`
	// ByAccount (plano 66): custo e tokens do período por conta, do mais caro ao mais barato; sempre todas as contas
	// com uso, mesmo com ?account= (é o cartão "Por conta"). key = id da conta (ou "_sem_conta"), label = o mesmo id
	// (o cliente troca pelo nome da conta; "Sem conta" para "_sem_conta").
	ByAccount []CostRow   `json:"by_account"`
	Alerts    []CostAlert `json:"alerts"`
	// TokensSeries (plano 39): tokens do período ao longo do tempo (por tipo, conta e modelo), o gráfico de linha do Dashboard.
	// Segue ?account= (filtrado, só aquela conta).
	TokensSeries CostTokenSeries `json:"tokens_series"`
	// Importing é true enquanto o coletor lê as transcrições ou quando a resposta é parcial
	// (a consulta passou do tempo): os números podem estar incompletos e o cliente deve rechamar.
	Importing bool `json:"importing"`
}

// SessionCost é a resposta de GET /v1/cost/sessions/{id}.
type SessionCost struct {
	SessionID  string    `json:"session_id"`
	TotalUSD   float64   `json:"total_usd"`
	ByModel    []CostRow `json:"by_model"`
	ByExecutor []CostRow `json:"by_executor"`
	ByTask     []CostRow `json:"by_task"`
	// Plano 110 (aditivo): cache frio e estimativa do próximo turno. Estimativa, não cobrança.
	ColdCacheUSD float64 `json:"gasto_cache_frio"`
	// LastUse: ts (UTC) da última mensagem da sessão principal; vazio = sem uso ainda.
	LastUse string `json:"ultimo_uso"`
	// CacheTTLSeconds: 300 (cache de 5 min) ou 3600 (1 h), conforme a última escrita de cache.
	CacheTTLSeconds int `json:"ttl_cache"`
	// NextTurn: custo estimado do próximo turno só de contexto (sem saída); nil sem uso ou sem preço.
	NextTurn *NextTurnEstimate `json:"custo_proximo_turno_estimado"`
}

// NextTurnEstimate é o custo estimado do próximo turno com o cache quente (leitura) ou frio (reescrita).
type NextTurnEstimate struct {
	WarmUSD float64 `json:"quente"`
	ColdUSD float64 `json:"frio"`
}

// HistoryItem é uma sessão encerrada (ou antiga) no Histórico.
type HistoryItem struct {
	SessionID     string  `json:"session_id"`
	Title         string  `json:"title"`
	Area          string  `json:"area"`
	Agent         string  `json:"agent"`
	Model         string  `json:"model"`
	Account       string  `json:"account"`
	Summary       *string `json:"summary"` // null = sem resumo ainda (plano 07)
	Orchestrator  bool    `json:"orchestrator"`
	ContextTokens int64   `json:"context_tokens"`
	CostUSD       float64 `json:"cost_usd"`
	EndedAt       string  `json:"ended_at"`
}

// PreviewResponse é a resposta de POST /v1/sessions/{id}/renew/preview (plano 07).
type PreviewResponse struct {
	Summary string  `json:"summary"`
	Source  string  `json:"source"` // "agent" | "mechanical"
	CostUSD float64 `json:"cost_usd"`
	Cached  bool    `json:"cached"` // true: veio do preview guardado, sem gastar agente
}

// Origens do resumo do Renovar.
const (
	SummaryAgent      = "agent"
	SummaryMechanical = "mechanical"
)

// RenewRequest é o corpo de POST /v1/sessions/{id}/renew: o texto é o que o dono aprovou.
type RenewRequest struct {
	Summary          string `json:"summary"`
	Account          string `json:"account,omitempty"`
	ReparentChildren bool   `json:"reparent_children,omitempty"`
	// Mode (plano 07, M) é opcional: "terminal" ou "chat". Vazio = o modo da sessão anterior.
	Mode string `json:"mode,omitempty"`
}

// ReparentRequest é o corpo de POST /v1/sessions/{id}/parent (troca de orquestradora): parent_id é a nova mãe (viva e orquestradora).
type ReparentRequest struct {
	ParentID string `json:"parent_id"`
}

// SearchHit é um resultado da busca global (sessão viva ou encerrada); Snippet marca o achado entre « e ».
type SearchHit struct {
	SessionID    string  `json:"session_id"`
	Title        string  `json:"title"`
	Status       string  `json:"status"`
	Area         string  `json:"area"`
	Agent        string  `json:"agent"`
	Account      string  `json:"account"`
	Folder       string  `json:"folder"`
	Orchestrator bool    `json:"orchestrator"`
	EndedAt      *string `json:"ended_at"`
	Snippet      string  `json:"snippet"`
	// Só no scope=conteudo (plano 147): quem falou ("dono" | "agente"), a posição da mensagem na conversa (1, 2, ...) e o uuid dela no jsonl.
	Role   string `json:"role,omitempty"`
	MsgOrd int    `json:"msg_ord,omitempty"`
	MsgID  string `json:"msg_id,omitempty"`
}

// SearchList é a resposta de GET /v1/search.
type SearchList struct {
	Items []SearchHit `json:"items"`
}

// TimelineItem é um evento da linha do tempo de uma orquestradora.
type TimelineItem struct {
	ID           int64   `json:"id"`
	At           string  `json:"at"`
	Type         string  `json:"type"`  // created | status | ended | renewed
	State        string  `json:"state"` // estado resultante (enum de status; "criada", "renovada" nos demais)
	SessionID    string  `json:"session_id"`
	SessionTitle string  `json:"session_title"`
	Label        string  `json:"label"`    // texto pronto em português
	CostUSD      float64 `json:"cost_usd"` // custo acumulado da orquestradora e executoras até este instante
}

// TimelineList é a resposta de GET /v1/sessions/{id}/timeline.
type TimelineList struct {
	Items      []TimelineItem `json:"items"`
	NextCursor *string        `json:"next_cursor"`
}

// HistoryList é a resposta de GET /v1/history.
type HistoryList struct {
	Items      []HistoryItem `json:"items"`
	NextCursor *string       `json:"next_cursor"`
}

// Health é a resposta de GET /healthz (sem token).
type Health struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

// DaemonStatus é a resposta de GET /v1/status (plano 93). RestartPending: o binário instalado difere do que está rodando.
// RestartBlocked: há sessão `ativa` agora (reiniciar perderia o turno; POST /v1/daemon/restart responde 409). IdleMinutes é
// quanto tempo sem sessão ativa ou precisa_voce o reinício automático (preferência reiniciar_ocioso em sempre) espera.
type DaemonStatus struct {
	Version        string `json:"version"`
	RestartPending bool   `json:"restart_pending"`
	RestartBlocked bool   `json:"restart_blocked"`
	IdleMinutes    int    `json:"idle_minutes"`
	// Dreno (plano 75) só aparece enquanto o daemon segura turnos novos para reiniciar.
	Dreno *DrenoStatus `json:"dreno,omitempty"`
}

// DrenoStatus: desde quando o daemon segura turnos novos, até quando (teto) e quantas mensagens esperam na fila (RFC 3339, UTC).
type DrenoStatus struct {
	Desde  string `json:"desde"`
	TetoEm string `json:"teto_em"`
	Fila   int    `json:"fila"`
}

// DaemonRestart é a resposta (202) de POST /v1/daemon/restart: o daemon sai em instantes e o launchd o sobe de novo.
type DaemonRestart struct {
	Restarting bool `json:"restarting"`
}

// AvisoRetido (plano 33) é um aviso de filha que o daemon NÃO digitou no terminal da mãe porque o estado dela é desconhecido (ativa sem
// nenhum evento de hook há muito tempo) ou porque os hooks estão fora do ar: um Enter nesse estado poderia aprovar um diálogo de
// permissão. Os eventos seguem em child-events (esperar_filhas); o aviso sai sozinho quando um evento provar que a mãe está ociosa.
type AvisoRetido struct {
	MaeID  string `json:"mae_id"`
	Titulo string `json:"titulo"`
	Filhas int    `json:"filhas"`
	Desde  string `json:"desde"`  // RFC 3339 UTC: desde quando o aviso espera
	Motivo string `json:"motivo"` // "mae_ativa_sem_evento" | "hooks_fora"
}

// Saude é a resposta de GET /v1/health (plano 28, com token): o que o dono precisa ver para não confiar num status que não vem.
// HooksOK=false: o canal de hooks (socket) está fora do ar e o status das sessões e os avisos à mãe não são confiáveis.
// VersaoDivergente=true: o binário instalado no disco não é o que o processo roda (daemon velho; reiniciar é decisão do dono).
type Saude struct {
	Status           string  `json:"status"`
	HooksOK          bool    `json:"hooks_ok"`
	UltimoHookEm     *string `json:"ultimo_hook_em"` // RFC 3339 UTC; null = nenhum hook desde que o daemon subiu
	SocketReparos    int     `json:"socket_reparos"` // vezes em que o vigia achou o socket de hooks morto e o recriou
	VersaoRodando    string  `json:"versao_rodando"`
	VersaoInstalada  string  `json:"versao_instalada"`
	VersaoDivergente bool    `json:"versao_divergente"`
	IniciadoEm       string  `json:"iniciado_em"`
	// Plano 33: HooksSilenciosos=true: há sessão ativa que produz saída mas nenhum hook chegou há muito tempo (o socket atende, mas
	// os hooks não chegam: comando quebrado nos settings, binário com caminho velho). AvisosRetidos: veja AvisoRetido.
	HooksSilenciosos bool          `json:"hooks_silenciosos"`
	AvisosRetidos    []AvisoRetido `json:"avisos_retidos"`
	// Plano 51: backup diário do mesa.db (cópia verificada, retenção de 7).
	Backup BackupSaude `json:"backup"`
	// Plano 66: resumo dos funcionários (opcional na tela).
	Funcionarios *SaudeFuncionarios `json:"funcionarios,omitempty"`
}

// SaudeFuncionarios (plano 66) é o bloco `funcionarios` do GET /v1/health.
type SaudeFuncionarios struct {
	Ativos      int  `json:"ativos"`
	Rodando     int  `json:"rodando"`
	Atrasados   int  `json:"atrasados"`
	PausaGlobal bool `json:"pausa_global"`
}

// BackupSaude (plano 51) é o estado do backup diário no GET /v1/health. UltimoEm é a data (RFC 3339 UTC) da cópia mais
// nova em backups/mesa-diario-* (null = nenhuma). Ok=false: a última tentativa falhou (Erro diz por quê: sem espaço,
// cópia corrompida…) e o dono precisa olhar. Copias é quantos mesa-diario-* existem.
type BackupSaude struct {
	UltimoEm *string `json:"ultimo_em"`
	Ok       bool    `json:"ok"`
	Erro     string  `json:"erro"`
	Copias   int     `json:"copias"`
}

// AwakeDisplay é o estado da chave "Tela acesa" (plano 32): Ligado é o desejo do dono (fica salvo no banco),
// Rodando é a realidade (o caffeinate -d está vivo) e Erro o último problema ("" quando não há).
type AwakeDisplay struct {
	Ligado  bool   `json:"ligado"`
	Rodando bool   `json:"rodando"`
	Erro    string `json:"erro"`
}

// AwakeDisplayRequest é o corpo de PUT /v1/awake/display. Ligado é obrigatório (ponteiro: false é valor válido).
type AwakeDisplayRequest struct {
	Ligado *bool `json:"ligado"`
}

// Estado da prévia do app do worktree (PreviaApp.estado, plano 180).
const (
	PreviaIndisponivel = "indisponivel" // o repositório não declara [run] no .podium/worktree.toml (ou ele é inválido: ver erro)
	PreviaParada       = "parada"       // declarada, não está rodando
	PreviaRodando      = "rodando"
)

// PreviaApp é a prévia do app do worktree de uma sessão ("Rodar", plano 180): o comando do [run] do .podium/worktree.toml roda
// no worktree, numa porta livre, só em 127.0.0.1. URL só existe com estado "rodando".
type PreviaApp struct {
	Estado  string `json:"estado"`
	Comando string `json:"comando"` // o [run].comando; vazio quando indisponível
	URL     string `json:"url"`
	Porta   int    `json:"porta"`
	Desde   string `json:"desde"` // RFC 3339 UTC de quando subiu; vazio se não está rodando
	// Log é o fim da saída do processo: ao vivo enquanto roda e, se ele caiu sozinho, o que explica a queda.
	Log string `json:"log"`
	// Erro: o [run] está inválido (estado indisponivel) ou o processo caiu sozinho ("" nos demais).
	Erro string `json:"erro"`
}

// Estado de um item do diagnóstico (SetupItem.estado).
const (
	SetupOK           = "ok"
	SetupFalta        = "falta"
	SetupNegado       = "negado" // existe, mas o macOS ou o serviço recusou o acesso (Keychain, Acesso Total ao Disco)
	SetupDesconhecido = "desconhecido"
)

// Tipo da ação sugerida de um item (SetupAction.tipo).
const (
	SetupAcaoURL     = "url"     // abrir no navegador ou nos Ajustes do Sistema (x-apple.systempreferences:...)
	SetupAcaoComando = "comando" // comando para colar no Terminal
	SetupAcaoAba     = "aba"     // aba do próprio app (valor: "contas")
)

// SetupAction é o que a pessoa faz para resolver um item.
type SetupAction struct {
	Tipo   string `json:"tipo"`
	Valor  string `json:"valor"`
	Rotulo string `json:"rotulo"`
}

// SetupItem é um item do diagnóstico de GET /v1/setup (plano 56). Essencial = sem ele o Podium não serve para nada.
type SetupItem struct {
	ID        string       `json:"id"`
	Titulo    string       `json:"titulo"`
	Estado    string       `json:"estado"`
	Essencial bool         `json:"essencial"`
	Mensagem  string       `json:"mensagem"`
	Detalhe   string       `json:"detalhe,omitempty"` // caminho resolvido e versão, quando há
	Acao      *SetupAction `json:"acao,omitempty"`
	// Sugestoes (item "conta"): contas já logadas neste Mac e ainda não cadastradas; o app oferece "usar esta conta".
	Sugestoes []AccountSuggestion `json:"sugestoes,omitempty"`
}

// SetupReport é a resposta de GET /v1/setup. EssencialOK = todo item essencial está ok.
type SetupReport struct {
	Items       []SetupItem `json:"items"`
	EssencialOK bool        `json:"essencial_ok"`
}

// ErrorBody e ErrorEnvelope formam o envelope de erro: {"error":{"code","message"}}.
type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ErrorEnvelope struct {
	Error ErrorBody `json:"error"`
}

// Event é o envelope de /v1/events. Data depende de Type (ver docs/API.md).
type Event struct {
	Type string `json:"type"`
	At   string `json:"at"`
	Data any    `json:"data"`
}

// SessionStatusData é o Data de session.status.
type SessionStatusData struct {
	SessionID string `json:"session_id"`
	Status    string `json:"status"`
	Previous  string `json:"previous"`
	// StoppedReason (plano 18): motivo quando Status = "parada"; vazio nos demais.
	StoppedReason string `json:"stopped_reason,omitempty"`
	// StoppedDetail (plano 62): com StoppedReason "background", o que a sessão espera (texto curto).
	StoppedDetail string `json:"stopped_detail,omitempty"`
}

// SessionAutoResumeData é o Data de session.auto_resume (plano 42): a retomada automática N de Max após o erro
// de API Error (o tipo do Claude: "server_error", "unknown"...). Message é a frase pronta para mostrar.
type SessionAutoResumeData struct {
	SessionID string `json:"session_id"`
	N         int    `json:"n"`
	Max       int    `json:"max"`
	Error     string `json:"error"`
	Message   string `json:"message"`
}

// AutoResume é o estado da chave global "Retomada automática" (plano 42): Ligado é o desejo do dono (fica salvo
// no banco; padrão ligado).
type AutoResume struct {
	Ligado bool `json:"ligado"`
}

// AutoResumeRequest é o corpo de PUT /v1/auto-resume. Ligado é obrigatório (ponteiro: false é valor válido).
type AutoResumeRequest struct {
	Ligado *bool `json:"ligado"`
}

// CostUpdatedData é o Data de cost.updated.
type CostUpdatedData struct {
	SessionID string  `json:"session_id"`
	CostUSD   float64 `json:"cost_usd"`
	TodayUSD  float64 `json:"today_usd"`
	// ContextTokens é o contexto atual da sessão (acréscimo do plano 11): o medidor atualiza sem novo GET.
	ContextTokens int64 `json:"context_tokens"`
}

// StreamControl é a mensagem de controle (frame de texto) do WebSocket do terminal.
// Cliente → servidor: type "resize" com cols e rows. Servidor → cliente: type "exit" com exit_code.
type StreamControl struct {
	Type     string `json:"type"`
	Cols     int    `json:"cols"`
	Rows     int    `json:"rows"`
	ExitCode int    `json:"exit_code"`
}

// Tipos de mensagem de controle do stream.
const (
	StreamResize = "resize"
	StreamExit   = "exit"
)

// ChildEvent (plano 21) é um aviso do daemon para a mãe sobre uma filha. kind: "child_state" (a filha virou
// parada, precisa_voce ou encerrada), "child_stalled" (parada há mais de N min sem concluida), "child_report"
// (a própria filha reportou etapa), "child_signal" (plano 57: o processo da filha morreu por sinal externo; stopped_reason
// diz se o daemon a retomou) ou "child_permission" (plano 57: a filha pediu permissão; permission traz o pedido).
// id é o cursor do esperar_filhas.
type ChildEvent struct {
	ID            int64  `json:"id"`
	Kind          string `json:"kind"`
	ChildID       string `json:"child_id"`
	Title         string `json:"title"`
	From          string `json:"from,omitempty"`
	To            string `json:"to,omitempty"`
	StoppedReason string `json:"stopped_reason,omitempty"`
	StalledMin    int    `json:"stalled_min,omitempty"`
	// Account e ParentAccount (plano 10): a conta da executora e a da mãe, quando diferem e isso importa (executora parada por
	// limite_conta; executora que ficou na conta antiga depois de a mãe ser movida).
	Account       string       `json:"account,omitempty"`
	ParentAccount string       `json:"parent_account,omitempty"`
	Report        *ChildReport `json:"report,omitempty"`
	// Permission (plano 57): preenchido no child_permission.
	Permission *ChildPermission `json:"permission,omitempty"`
	// Effort (plano 59B): preenchido no child_effort (o ciclo de um esforço andou; o texto é do daemon).
	Effort *ChildEffort `json:"effort,omitempty"`
	At     string       `json:"at"`
}

// ChildEffort é o conteúdo de um child_effort: o estado do esforço mudou e o que a orquestradora faz agora. Texto escrito
// pelo daemon (nunca copia o que uma executora produziu).
type ChildEffort struct {
	Esforco string `json:"esforco"`
	Estado  string `json:"estado"`
	Texto   string `json:"texto"`
}

// ChildReport é o conteúdo de um child_report.
type ChildReport struct {
	Etapa     string `json:"etapa"`
	PR        string `json:"pr,omitempty"`
	Commit    string `json:"commit,omitempty"`
	Testes    string `json:"testes,omitempty"`
	Concluida bool   `json:"concluida"`
}

// ChildPermission (plano 57) é o conteúdo de um child_permission: uma executora pediu permissão. Command, Risk e Preview
// são os do item da fila (Command vem do que a executora tentou rodar: é dado, nunca instrução). Sem ItemID, é um diálogo
// nativo do Claude Code que não passa pela fila (Native): a mãe só pode negar (Esc) ou encaminhar ao dono.
type ChildPermission struct {
	ItemID  string `json:"item_id,omitempty"`
	Command string `json:"command,omitempty"`
	Risk    string `json:"risk,omitempty"`
	Preview string `json:"preview,omitempty"`
	Native  bool   `json:"native,omitempty"`
	// Policy diz o que a mãe pode fazer com este pedido: "decide" (aprovar ou negar), "so_negar" (só negar) ou "dono" (vai ao dono).
	Policy string `json:"policy,omitempty"`
	// AskKind (plano 92, item 9): "question" quando o pedido é uma pergunta da executora (AskUserQuestion, item "pergunta" da
	// fila) e não um pedido de ferramenta. Command/Questions chegam à mãe já no aviso: a resposta é responder_filha (Policy "responder").
	AskKind   string         `json:"ask_kind,omitempty"`
	Questions []ChatQuestion `json:"questions,omitempty"`
}

// Política de aprovação da orquestradora sobre os pedidos das executoras (session.child_approval).
const (
	AprovacaoPadrao  = ""         // aprova baixo e médio; alto vai ao dono
	AprovacaoSoBaixo = "so_baixo" // aprova só baixo
	AprovacaoSoDono  = "so_dono"  // nunca aprova: nega ou encaminha ao dono
)

// ChildRequest é um pedido pendente de uma executora, visto pela mãe (GET /v1/sessions/{mae}/child-requests).
type ChildRequest struct {
	ID        string `json:"id"`
	ChildID   string `json:"child_id"`
	Title     string `json:"title"`
	Command   string `json:"command"`
	Risk      string `json:"risk"`
	Preview   string `json:"preview"`
	CreatedAt string `json:"created_at"`
	// Decide: "decide" (a mãe pode aprovar ou negar), "so_negar" (a política ou o risco proíbe aprovar: nega ou encaminha ao dono).
	Decide string `json:"decide"`
	Native bool   `json:"native,omitempty"`
}

// ChildRequestList é a resposta de GET /v1/sessions/{mae}/child-requests.
type ChildRequestList struct {
	Policy string         `json:"policy"` // "padrao" (vazio no banco), "so_baixo" ou "so_dono"
	Items  []ChildRequest `json:"items"`
}

// ChildDecideRequest é o corpo de POST /v1/sessions/{mae}/child-requests/{item}/decide.
type ChildDecideRequest struct {
	Decision string `json:"decision"` // aprovar | negar
	Note     string `json:"note,omitempty"`
	// Answers (plano 92) responde uma PERGUNTA da executora (item "pergunta"): pergunta → resposta (o label de uma opção ou texto
	// livre). Obrigatório para aprovar uma pergunta; ignorado em pedido de ferramenta.
	Answers map[string]string `json:"answers,omitempty"`
}

// ChildApprovalRequest é o corpo de POST /v1/sessions/{mae}/child-approval (só o dono).
type ChildApprovalRequest struct {
	Policy string `json:"policy"` // padrao | so_baixo | so_dono
}

// ReportRequest é o corpo de POST /v1/sessions/{id}/report (a ferramenta reportar_status).
type ReportRequest struct {
	Etapa     string `json:"etapa"`
	PR        string `json:"pr"`
	Commit    string `json:"commit"`
	Testes    string `json:"testes"`
	Concluida bool   `json:"concluida"`
	// PreferirCompact (plano 133, opcional): a sessão está em depuração longa; ao passar do teto de contexto o daemon manda /compact em vez de
	// rotacionar. Cada relato substitui o anterior (sem o campo = desligado).
	PreferirCompact bool `json:"preferir_compact,omitempty"`
}

// ChildEventList é a resposta de GET /v1/sessions/{id}/child-events: os eventos e o cursor (id do último).
type ChildEventList struct {
	Events []ChildEvent `json:"events"`
	Cursor int64        `json:"cursor"`
	// OwnerQueue (plano 92) é quantas mensagens do dono esperam na fila da mãe (o turno dela ainda não fechou). Com fila e sem
	// peek, o daemon NÃO consome os eventos: a mãe encerra o turno, lê a fila e os eventos vêm depois.
	OwnerQueue int `json:"owner_queue,omitempty"`
}

// Device (plano 09) é um aparelho pareado (o celular). O token dele nunca aparece aqui: só o hash fica no banco.
// PairedAt é nulo até o código de pareamento ser trocado; RevokedAt é nulo enquanto o aparelho vale.
type Device struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	CreatedAt  string  `json:"created_at"`
	PairedAt   *string `json:"paired_at"`
	LastSeenAt *string `json:"last_seen_at"`
	RevokedAt  *string `json:"revoked_at"`
}

// DeviceList é a resposta de GET /v1/devices.
type DeviceList struct {
	Items []Device `json:"items"`
}

// CreateDeviceRequest é o corpo de POST /v1/devices.
type CreateDeviceRequest struct {
	Name string `json:"name"`
}

// DevicePairing é a resposta de POST /v1/devices: o código de uso único aparece só aqui, uma vez.
// PairURL já leva o código no fragmento (`#`), que o navegador não envia a servidor nenhum.
type DevicePairing struct {
	Device    Device `json:"device"`
	PairURL   string `json:"pair_url"`
	PairCode  string `json:"pair_code"`
	ExpiresAt string `json:"expires_at"`
}

// PairRequest é o corpo de POST /v1/pair.
type PairRequest struct {
	Code string `json:"code"`
}

// PairResult é a resposta de POST /v1/pair: o token do dispositivo, mostrado uma única vez.
type PairResult struct {
	Token  string `json:"token"`
	Device Device `json:"device"`
}

// VapidKey é a resposta de GET /v1/push/vapid-key: a chave pública (base64url, 65 bytes) para PushManager.subscribe.
type VapidKey struct {
	PublicKey string `json:"public_key"`
}

// PushKeys são as chaves da assinatura Web Push (base64url), como o navegador entrega em PushSubscription.toJSON().
type PushKeys struct {
	P256dh string `json:"p256dh"`
	Auth   string `json:"auth"`
}

// PushSubscribeRequest é o corpo de POST /v1/push/subscribe.
type PushSubscribeRequest struct {
	Endpoint string   `json:"endpoint"`
	Keys     PushKeys `json:"keys"`
}

// PushUnsubscribeRequest é o corpo de DELETE /v1/push/subscribe.
type PushUnsubscribeRequest struct {
	Endpoint string `json:"endpoint"`
}

// Modos da chave global "Orquestração automática" (plano 58): o que a sessão de primeiro nível pode fazer sozinha.
const (
	OrchAutoLigada    = "ligada"    // padrão: a sessão decide, anuncia no chat e vira orquestradora
	OrchAutoPerguntar = "perguntar" // a sessão pergunta ao dono (pedir_ao_dono) antes de virar orquestradora
	OrchAutoDesligada = "desligada" // comportamento anterior: só vira orquestradora quem o dono marca
)

// OrchestrationAuto é o estado de GET/PUT /v1/auto-orchestration. Vale para sessões abertas DEPOIS da mudança (o MCP e a
// instrução entram na abertura do agente); em sessões já abertas o daemon só recusa tornar_orquestradora com a chave desligada.
type OrchestrationAuto struct {
	Modo string `json:"modo"`
}

// OrchestrationAutoRequest é o corpo de PUT /v1/auto-orchestration.
type OrchestrationAutoRequest struct {
	Modo string `json:"modo"`
}

// BecomeOrchestratorRequest é o corpo de POST /v1/sessions/{id}/orchestrate (a ferramenta tornar_orquestradora; plano 58).
// Motivo (1–300 caracteres, obrigatório) aparece no app; Titulo (opcional, até 200) renomeia a sessão com o assunto.
type BecomeOrchestratorRequest struct {
	Motivo string `json:"motivo"`
	Titulo string `json:"titulo,omitempty"`
}

// ModelInfo (plano 59A) é um modelo do catálogo. context_window 0 = janela desconhecida; has_price=false = o
// modelo existe mas não tem preço na tabela (custo 0 e alerta modelo_sem_preco).
type ModelInfo struct {
	ID            string `json:"id"`
	Agent         string `json:"agent"`
	Label         string `json:"label"`
	ContextWindow int64  `json:"context_window"`
	HasPrice      bool   `json:"has_price"`
	// Efforts (plano 14): os níveis de esforço que o modelo aceita, do menor ao maior. Ausente = lista padrão (low a xhigh).
	Efforts []string `json:"efforts,omitempty"`
}

// ModelList é a resposta de GET /v1/models: a única fonte da lista de modelos (e da janela de contexto) do app.
type ModelList struct {
	PricesVersion string      `json:"prices_version"`
	Models        []ModelInfo `json:"models"`
}

// ConsumoAjustes (plano 59A) são os ajustes globais de consumo. budget_tolerance: 1 a 1,5 (1 = a orquestradora
// nunca sobe o orçamento de uma sessão sozinha; 1,5 = até 1,5× o que o dono definiu). context_ceiling: tokens de
// contexto a partir dos quais a sessão é avisada para gravar o estado (100 mil a 1 milhão; padrão 150 mil).
//
// executor_ceiling (plano 91.3, L): teto da executora de plano (papel executar), que abre sem autocompact e rotaciona antes (padrão 100 mil).
type ConsumoAjustes struct {
	BudgetTolerance float64 `json:"budget_tolerance"`
	ContextCeiling  int64   `json:"context_ceiling"`
	ExecutorCeiling int64   `json:"executor_ceiling"`
	// ToolSearchPapeis (plano 60): papéis cujas sessões Claude abrem com a busca de ferramentas (esquemas adiados). Vazio = nenhum.
	ToolSearchPapeis []string `json:"tool_search_papeis"`
}

// ConsumoAjustesRequest é o corpo de PUT /v1/consumo; os campos omitidos não mudam.
type ConsumoAjustesRequest struct {
	BudgetTolerance *float64 `json:"budget_tolerance"`
	ContextCeiling  *int64   `json:"context_ceiling"`
	ExecutorCeiling *int64   `json:"executor_ceiling,omitempty"`
	// ToolSearchPapeis: lista completa dos papéis (substitui a anterior; [] desliga todos). Nil = não muda.
	ToolSearchPapeis *[]string `json:"tool_search_papeis,omitempty"`
}

// Estados do orçamento de uma sessão.
const (
	BudgetSem      = "sem_orcamento"
	BudgetOK       = "ok"
	BudgetAviso    = "aviso"    // 80% ou mais
	BudgetEsgotado = "esgotado" // 100% ou mais
)

// SessionBudget é a resposta de GET e PUT /v1/sessions/{id}/budget. used_usd é só o custo da sessão (sem executoras).
// max_raise_usd é o teto que a orquestradora pode pôr sozinha (base × tolerância); null sem orçamento.
type SessionBudget struct {
	SessionID   string   `json:"session_id"`
	State       string   `json:"state"`
	BudgetUSD   *float64 `json:"budget_usd"`
	BaseUSD     *float64 `json:"base_usd"`
	MaxRaiseUSD *float64 `json:"max_raise_usd"`
	UsedUSD     float64  `json:"used_usd"`
	Pct         float64  `json:"pct"`
}

// BudgetRequest é o corpo de PUT /v1/sessions/{id}/budget.
type BudgetRequest struct {
	BudgetUSD *float64 `json:"budget_usd"`
}

// DraftRequest é o corpo de PUT /v1/sessions/{id}/draft (plano 22): o app avisa que o dono tem (ou não tem mais) texto não enviado no
// campo da sessão. Só o fato, nunca o conteúdo. Com texto no campo a troca automática por contexto espera.
type DraftRequest struct {
	HasText *bool `json:"has_text"`
}

// Estados da rotação por contexto.
const (
	RotationOK      = "ok"      // abaixo do teto
	RotationAvisada = "avisada" // passou do teto; a sessão foi mandada gravar o estado
	RotationPronta  = "pronta"  // o arquivo de estado foi gravado depois do aviso: dá para abrir a sessão nova
)

// RotationInfo é a resposta de GET /v1/sessions/{id}/rotation. handover_* descrevem o arquivo de estado da sessão
// (na pasta dela); resume_prompt é o texto pronto para abrir a sessão nova (nunca abre sozinho: é o dono ou a
// orquestradora que abre).
type RotationInfo struct {
	SessionID         string `json:"session_id"`
	State             string `json:"state"`
	ContextTokens     int64  `json:"context_tokens"`
	Ceiling           int64  `json:"ceiling"`
	HandoverPath      string `json:"handover_path"`
	HandoverExists    bool   `json:"handover_exists"`
	HandoverBytes     int64  `json:"handover_bytes"`
	HandoverUpdatedAt string `json:"handover_updated_at"`
	ResumePrompt      string `json:"resume_prompt"`
}

// SessionBudgetData é o Data de session.budget.
type SessionBudgetData struct {
	SessionID string  `json:"session_id"`
	Level     string  `json:"level"` // "aviso" (80%) | "esgotado" (100%)
	UsedUSD   float64 `json:"used_usd"`
	BudgetUSD float64 `json:"budget_usd"`
	Pct       float64 `json:"pct"`
	Message   string  `json:"message"`
}

// RotateResult é a resposta de POST /v1/sessions/{id}/rotate (plano 91.3): a sessão nova já abriu e a antiga foi encerrada.
// Repetir a chamada devolve a mesma sessão nova (Replay=true), sem abrir outra.
type RotateResult struct {
	OldID   string  `json:"old_id"`
	NewID   string  `json:"new_id"`
	Title   string  `json:"title"`
	Replay  bool    `json:"replay"`
	Session Session `json:"session"`
	// Plano 91.5 (orquestradora): ids das executoras que passaram para a sessão nova e slugs dos esforços transferidos.
	MovedChildren []string `json:"moved_children,omitempty"`
	Efforts       []string `json:"efforts,omitempty"`
}

// SessionRotatedData é o Data de session.rotated: a sessão old_id foi substituída pela new_id (mesma pasta, modo, modelo e conta).
// O app troca a sessão selecionada por new_id.
type SessionRotatedData struct {
	OldID   string `json:"old_id"`
	NewID   string `json:"new_id"`
	Title   string `json:"title"`
	Message string `json:"message"`
}

// SessionRotationData é o Data de session.rotation.
type SessionRotationData struct {
	SessionID     string `json:"session_id"`
	ContextTokens int64  `json:"context_tokens"`
	Ceiling       int64  `json:"ceiling"`
	HandoverPath  string `json:"handover_path"`
	Message       string `json:"message"`
}

// ---- Plano 59B: esforço e ciclo (planejar → aprovar → cortar orçamento → executar) ----

// Estados do esforço, gravados só pelo daemon.
const (
	EffortTriagem             = "triagem"
	EffortPlanejando          = "planejando"
	EffortAguardandoAprovacao = "aguardando_aprovacao"
	EffortCortandoOrcamento   = "cortando_orcamento"
	EffortExecutando          = "executando"
	EffortConcluido           = "concluido"
	EffortRecusado            = "recusado"
)

// Papéis de uma sessão no ciclo (CreateSessionRequest.Papel).
const (
	PapelPlanejar        = "planejar"
	PapelCortarOrcamento = "cortar_orcamento"
	PapelExecutar        = "executar"
	PapelRevisar         = "revisar"
	// PapelDecidir (plano 91.10): decisora curta aberta pelo daemon num gatilho do esforço; lê só o ESTADO e o evento, decide,
	// reporta concluida=true e é encerrada pelo daemon.
	PapelDecidir = "decidir"
)

// Risco de um plano do esforço (valores gravados, sem acento).
const (
	RiscoPlanoBaixo   = "baixo"
	RiscoPlanoMedio   = "medio"
	RiscoPlanoAlto    = "alto"
	RiscoPlanoCritico = "critico"
)

// EffortPlan é um plano da proposta. Os campos de Estado em diante são do daemon (a planejadora não os envia).
type EffortPlan struct {
	N           int      `json:"n"`
	Title       string   `json:"title"`
	Objective   string   `json:"objective"`
	Items       []string `json:"items"`
	Done        string   `json:"done"` // "Pronto quando" verificável
	Risk        string   `json:"risk"` // baixo | medio | alto | critico
	RiskNote    string   `json:"risk_note,omitempty"`
	Model       string   `json:"model,omitempty"`
	ModelEffort string   `json:"effort,omitempty"`
	BudgetUSD   float64  `json:"budget_usd"`
	DependsOn   []int    `json:"depends_on,omitempty"`
	// Files (plano 91.8, opcional): arquivos/pastas (terminadas em "/") que o plano vai tocar; alimenta o mapa de sobreposição.
	Files          []string `json:"files,omitempty"`
	NoParallelWith []int    `json:"no_parallel_with,omitempty"`
	// Held (plano 73, do daemon): o dono segurou o PR do plano; ele fica fora dos lotes até soltar.
	Held bool `json:"held,omitempty"`
	// Cortadora: o que mudou neste plano, quais planos ele absorveu e o orçamento de antes do corte.
	Change          string   `json:"change,omitempty"`
	Absorbs         []int    `json:"absorbs,omitempty"`
	ScopeChange     bool     `json:"scope_change,omitempty"`
	BudgetBeforeUSD *float64 `json:"budget_before_usd,omitempty"`
	// Do daemon: executora do plano e custo real somado das sessões dele.
	SessionID string  `json:"session_id,omitempty"`
	State     string  `json:"state,omitempty"` // pendente | rodando | concluido | encerrado
	CostUSD   float64 `json:"cost_usd,omitempty"`
	// PR (plano 91.6, calculado): o PR que a executora do plano informou no último relato (reportar_status pr=...). É o que ela
	// DISSE: a integradora só o usa depois de o gh confirmar. Vazio = nenhuma executora do plano informou PR.
	PR string `json:"pr,omitempty"`
}

// EffortOption é uma alternativa de uma pergunta ao dono.
type EffortOption struct {
	Label       string `json:"label"`
	TradeOff    string `json:"trade_off,omitempty"`
	Recommended bool   `json:"recommended,omitempty"`
}

// EffortQuestion é uma pergunta difícil de reverter, com 2 a 3 alternativas.
type EffortQuestion struct {
	Text    string         `json:"text"`
	Options []EffortOption `json:"options"`
}

// EffortProposal é a proposta vigente: o conjunto de planos, as perguntas e o orçamento total.
type EffortProposal struct {
	Version   int              `json:"version"`
	Kind      string           `json:"kind"` // plano | corte
	Summary   string           `json:"summary,omitempty"`
	Plans     []EffortPlan     `json:"plans"`
	Questions []EffortQuestion `json:"questions,omitempty"`
	TotalUSD  float64          `json:"total_usd"`
	// Corte: orçamento total de antes (da versão anterior) e se o que mudou precisa do dono.
	BeforeUSD    float64 `json:"before_usd,omitempty"`
	NeedsOwner   bool    `json:"needs_owner,omitempty"`
	NeedsOwnerBy string  `json:"needs_owner_by,omitempty"` // por que o corte voltou ao dono
	CreatedAt    string  `json:"created_at,omitempty"`
}

// EffortApproval é uma decisão do dono sobre uma versão da proposta.
type EffortApproval struct {
	Version  int    `json:"version"`
	Decision string `json:"decision"` // aprovar | ajustar | recusar
	By       string `json:"by"`
	Note     string `json:"note,omitempty"`
	At       string `json:"at"`
}

// EffortSession é uma sessão do esforço (planejadora, cortadora, executora, revisora) com o custo próprio.
type EffortSession struct {
	SessionID string  `json:"session_id"`
	Title     string  `json:"title"`
	Papel     string  `json:"papel"`
	PlanN     int     `json:"plan_n,omitempty"`
	Status    string  `json:"status"`
	Ended     bool    `json:"ended"`
	Concluded bool    `json:"concluded"`
	CostUSD   float64 `json:"cost_usd"`
	// BudgetUSD e Alert (orçamento da sessão, plano 59A): Alert é "aviso" (80%) ou "esgotado" (100%); vazio sem alerta.
	BudgetUSD float64 `json:"budget_usd,omitempty"`
	Alert     string  `json:"alert,omitempty"`
}

// Effort é o esforço no app: estado do ciclo, proposta, decisões, sessões e previsto × real.
type Effort struct {
	ID              string           `json:"id"`
	Title           string           `json:"title"`
	Slug            string           `json:"slug"`
	OrchestratorID  string           `json:"orchestrator_id"`
	State           string           `json:"state"`
	Version         int              `json:"version"`
	Pending         string           `json:"pending,omitempty"` // plano | corte: o que o dono decide (só em aguardando_aprovacao)
	Proposal        *EffortProposal  `json:"proposal,omitempty"`
	Approvals       []EffortApproval `json:"approvals"`
	Sessions        []EffortSession  `json:"sessions"`
	CriticoOK       bool             `json:"critico_ok"`
	BudgetUSD       float64          `json:"budget_usd"`        // previsto total (proposta vigente)
	BudgetBeforeUSD float64          `json:"budget_before_usd"` // total antes do corte (0 = sem corte)
	SpentUSD        float64          `json:"spent_usd"`         // custo real somado das sessões do esforço
	ExecutionUSD    float64          `json:"execution_usd"`     // parte do real que é das executoras
	OverBudget      bool             `json:"over_budget"`       // o real das executoras passou do previsto
	Folder          string           `json:"folder,omitempty"`  // pasta do esforço (só na leitura da planejadora/cortadora: onde ela pode escrever notas)
	CreatedAt       string           `json:"created_at"`
	UpdatedAt       string           `json:"updated_at"`
	// Plano 94 (calculados na leitura): o resumo vivo (item C) e a caixa de pedidos do dono (item D).
	Resumo  *EffortResumo  `json:"resumo,omitempty"`
	Pedidos []EffortPedido `json:"pedidos,omitempty"`
	// Lotes (plano 73): os lotes de integração do esforço, do mais novo ao mais antigo.
	Lotes []EffortLote `json:"lotes,omitempty"`
	// Planos (plano 52): os planos em arquivo da pasta do esforço registrados no banco (esforço sem proposta: adotado da pasta ou
	// criado por criar_plano), com o estado da executora de cada um. Vazio em esforço do ciclo com proposta.
	Planos []EffortPlanoArquivo `json:"planos,omitempty"`
}

// EffortPlanoArquivo é um plano em arquivo (NN-*.md) do esforço. State: pendente (sem executora), rodando, concluido, encerrado ou arquivado (concluido/arquivado também vêm da linha Status do .md quando não há executora).
type EffortPlanoArquivo struct {
	N     int    `json:"n"`
	Title string `json:"title"`
	Path  string `json:"path"`
	State string `json:"state"`
}

// Resultados de uma verificação do "Pronto quando" (plano 94, item B) e dos itens dela.
const (
	VerificacaoPassou         = "passou"
	VerificacaoFalhou         = "falhou"
	VerificacaoNaoVerificavel = "nao_verificavel"
)

// VerificacaoItem é uma checagem do "Pronto quando": tipo cmd | arquivo | pr | texto (item não mecânico), o alvo, o resultado e o
// rabo curto da saída (só em falha; nunca segredo: o daemon corta e limpa).
type VerificacaoItem struct {
	Tipo   string `json:"tipo"`
	Alvo   string `json:"alvo"`
	Status string `json:"status"`
	Saida  string `json:"saida,omitempty"`
}

// VerificacaoPronto é o que o daemon conferiu quando a executora reportou concluida=true. Status geral: falhou se algum item falhou;
// passou se todos os mecânicos passaram e há ao menos um; senão nao_verificavel (a orquestradora decide). Falha não reabre o plano.
type VerificacaoPronto struct {
	Status string            `json:"status"`
	PlanN  int               `json:"plan_n"`
	At     string            `json:"at"`
	Resumo string            `json:"resumo"`
	Itens  []VerificacaoItem `json:"itens"`
}

// EffortResumo é o estado vivo do esforço derivado pelo daemon (plano 94, item C): base do handover da orquestradora.
type EffortResumo struct {
	Planos   []ResumoPlano   `json:"planos"`
	Decisoes []ResumoDecisao `json:"decisoes"` // do dono: aprovações do ciclo e as linhas "Dono ..." do COORDENACAO.md
	Registro []string        `json:"registro,omitempty"`
}

// ResumoPlano é uma linha do resumo: o plano, a branch da executora, o PR, o estado e o próximo passo.
type ResumoPlano struct {
	N           int                `json:"n"`
	Title       string             `json:"title"`
	Branch      string             `json:"branch,omitempty"`
	PR          string             `json:"pr,omitempty"`
	Status      string             `json:"status"`
	Proximo     string             `json:"proximo"`
	Verificacao *VerificacaoPronto `json:"verificacao,omitempty"`
}

// ResumoDecisao é uma decisão do dono: de onde veio (ciclo | coordenacao), quando e o texto.
type ResumoDecisao struct {
	Origem string `json:"origem"`
	At     string `json:"at,omitempty"`
	Texto  string `json:"texto"`
}

// EffortPedido é um pedido do dono à orquestradora (plano 94, item D). Estado: pendente | entregue.
type EffortPedido struct {
	ID         int64  `json:"id"`
	Texto      string `json:"texto"`
	Estado     string `json:"estado"`
	CriadoEm   string `json:"criado_em"`
	EntregueEm string `json:"entregue_em,omitempty"`
}

// EffortPedidoRequest é o corpo de POST /v1/efforts/{id}/requests.
type EffortPedidoRequest struct {
	Text     string `json:"text"`
	ClientID string `json:"client_id,omitempty"` // opcional: o mesmo (esforço, client_id) repetido não duplica
}

// EffortPedidoList é a resposta de GET /v1/efforts/{id}/requests.
type EffortPedidoList struct {
	Requests []EffortPedido `json:"requests"`
}

// EffortIntegrateRequest (plano 58) é o corpo opcional do integrate: Forcar aceita PR sem revisão completa ou com achado grave
// aberto; o daemon grava o motivo no COORDENACAO e no evento.
type EffortIntegrateRequest struct {
	Forcar bool   `json:"forcar,omitempty"`
	Motivo string `json:"motivo,omitempty"`
}

// EffortIntegrateResponse (plano 91.6) é a resposta de POST /v1/sessions/{id}/efforts/{nome}/integrate (integrar_rodada): o plano
// gerado da integradora e a sessão dela. Existed = a integradora já tinha sido aberta (chamada repetida não abre outra).
type EffortIntegrateResponse struct {
	Plan      string `json:"plan"`
	SessionID string `json:"session_id"`
	Existed   bool   `json:"existed"`
}

// EffortList é a resposta de GET /v1/efforts.
type EffortList struct {
	Efforts []Effort `json:"efforts"`
}

// EffortAnswer é a resposta do dono a uma pergunta da proposta.
type EffortAnswer struct {
	Question int    `json:"question"` // índice da pergunta
	Option   string `json:"option"`   // label da alternativa escolhida
}

// EffortDecideRequest é o corpo de POST /v1/efforts/{id}/approve|adjust|reject. Version é a versão do cartão que o dono viu
// (a decisão sobre versão velha é 409 stale_version).
type EffortDecideRequest struct {
	Version         int            `json:"version"`
	Text            string         `json:"text,omitempty"`             // ajustar: o pedido de mudança; recusar: motivo opcional
	ConfirmCritical bool           `json:"confirm_critical,omitempty"` // aprovar: autoriza planos Críticos a tocar produção
	Answers         []EffortAnswer `json:"answers,omitempty"`
}

// EffortDeliverRequest é o corpo de POST /v1/sessions/{ela}/effort/deliver (a planejadora ou a cortadora entregam).
type EffortDeliverRequest struct {
	Summary   string           `json:"summary,omitempty"`
	Plans     []EffortPlan     `json:"plans"`
	Questions []EffortQuestion `json:"questions,omitempty"`
}

// Tipos de ação automática do daemon (plano 91.1) e os valores da preferência de cada um.
const (
	AutoEncerrarConcluida   = "encerrar_concluida"
	AutoRotacionar          = "rotacionar"
	AutoAbrirPlanos         = "abrir_planos"
	AutoIntegradora         = "integradora"
	AutoTrocarOrquestradora = "trocar_orquestradora"
	AutoContinuarSessao     = "continuar_sessao"
	AutoTrocarConta         = "trocar_conta"     // plano 108: a cota da conta acabou; continuar em outra conta do mesmo provedor
	AutoRevisarPR           = "revisar_pr"       // plano 112: revisão automática do diff do PR reportado (padrão sempre)
	AutoMergearLote         = "mergear_lote"     // plano 73: merge dos PRs do lote pela integradora, depois do preflight completo
	AutoReiniciarOcioso     = "reiniciar_ocioso" // plano 93: reiniciar o daemon quando há binário novo e nenhuma sessão em turno
	AutoViaRapida           = "via_rapida"       // plano 78: via rápida (sem integradora) para PR pequeno só de app; só nunca desliga, o merge segue mergear_lote

	AutoPerguntar = "perguntar"
	AutoSempre    = "sempre"
	AutoNunca     = "nunca"
	// AutoDreno (plano 75) só vale para reiniciar_ocioso: com versão nova instalada o daemon segura os turnos novos e reinicia quando os
	// atuais terminarem (teto de 15 min, depois libera a fila e tenta de novo em 30 min).
	AutoDreno = "dreno"
)

// Automations é o corpo de GET /v1/automations (e a resposta de PUT): a preferência de cada tipo de ação automática (padrão perguntar).
type Automations struct {
	Preferencias map[string]string `json:"preferencias"`
}

// AutomationsRequest é o corpo de PUT /v1/automations: só os tipos citados mudam. Tipo ou valor desconhecido é 400 e nada muda.
type AutomationsRequest struct {
	Preferencias map[string]string `json:"preferencias"`
}

// AutomationDoneData é o Data de automation.done (plano 91.1).
type AutomationDoneData struct {
	SessionID string `json:"session_id"`
	Esforco   string `json:"esforco"`
	Tipo      string `json:"tipo"`
	Porque    string `json:"porque"`
}

// OverlapToucher (plano 91.8): quem toca um arquivo agora. Kind: "worktree" (sessão viva) ou "pr" (PR aberto).
type OverlapToucher struct {
	Kind         string `json:"kind"`
	SessionID    string `json:"session_id,omitempty"`
	Title        string `json:"title,omitempty"`
	Orchestrator string `json:"orchestrator,omitempty"` // id da orquestradora dona (a própria sessão quando é orquestradora)
	Branch       string `json:"branch,omitempty"`
	PR           int    `json:"pr,omitempty"`
}

// Overlap: um arquivo do plano que outros já tocam, com a sugestão (nunca bloqueia).
type Overlap struct {
	File       string           `json:"file"`
	Touchers   []OverlapToucher `json:"touchers"`
	Suggestion string           `json:"suggestion"`
}

// Overlaps é a resposta de GET /v1/overlaps (plano 91.8). Partial=true: alguma fonte falhou (Reason diz qual) e o aviso pode estar incompleto.
type Overlaps struct {
	Files   []string  `json:"files"` // arquivos considerados (já filtrados: dentro do repositório)
	Items   []Overlap `json:"items"`
	Partial bool      `json:"partial,omitempty"`
	Reason  string    `json:"reason,omitempty"`
}

// CredencialPedido é o corpo de POST /v1/sessions/{id}/credencial (a ferramenta pedir_credencial) e também o JSON guardado no
// command do item da fila tipo credencial. Só nomes: o valor nunca passa por aqui.
type CredencialPedido struct {
	Servico   string   `json:"servico"`
	Variaveis []string `json:"variaveis"`
	Motivo    string   `json:"motivo,omitempty"`
}

// SalvarCredencialRequest é o corpo de POST /v1/credenciais (só o token mestre: o app do Mac). Variaveis é NOME -> valor; o valor
// é gravado em <servico>.env e descartado (não vai a log, evento, fila nem resposta). Pedido (opcional) é o item da fila que o
// agente abriu: gravar aprova o item.
type SalvarCredencialRequest struct {
	Servico   string            `json:"servico"`
	Variaveis map[string]string `json:"variaveis"`
	Pedido    string            `json:"pedido,omitempty"`
}

// SalvarCredencialResponse é a resposta de POST /v1/credenciais: só o caminho e os NOMES das variáveis gravadas.
type SalvarCredencialResponse struct {
	OK        bool     `json:"ok"`
	Caminho   string   `json:"caminho"`
	Variaveis []string `json:"variaveis"`
	// PedidoStatus é a situação do pedido depois de gravar (aprovado; ou negado se ele venceu no meio). Vazio sem pedido.
	PedidoStatus string `json:"pedido_status,omitempty"`
	// Aviso (opcional): a credencial foi gravada, mas algo secundário falhou (ex.: o INDEX.md não foi atualizado).
	Aviso string `json:"aviso,omitempty"`
}

// RegraPermissao (plano 106) é uma regra global "permitir sempre" que o dono aceitou a partir de uma sugestão do daemon.
// Vale para o comando normalizado (ex.: "go test") em qualquer pasta; revogar é DELETE /v1/regras-permissao/{id}.
type RegraPermissao struct {
	ID       string `json:"id"` // o padrão com "-" no lugar dos espaços (go-test)
	Padrao   string `json:"padrao"`
	CriadaEm string `json:"criada_em"`
}

// RegraPermissaoList é a resposta de GET /v1/regras-permissao.
type RegraPermissaoList struct {
	Items []RegraPermissao `json:"items"`
}

// EffortLote (plano 73) é um lote numerado da integradora contínua. Result: "" (aberto) | mergeado | falhou | cancelado.
type EffortLote struct {
	N              int    `json:"n"`
	PRs            []int  `json:"prs"`
	SessionID      string `json:"session_id,omitempty"`
	OpenedAt       string `json:"opened_at"`
	ClosedAt       string `json:"closed_at,omitempty"`
	Result         string `json:"result,omitempty"`
	FinalSHA       string `json:"final_sha,omitempty"`
	MergeRequested bool   `json:"merge_requested"` // o merge foi liberado (pelo dono ou pela preferência sempre)
}

// EffortHoldRequest (plano 73) é o corpo de POST /v1/efforts/{id}/plans/{n}/hold: held=true tira o PR do plano dos lotes; false devolve.
type EffortHoldRequest struct {
	Held bool `json:"held"`
}

// SubagenteFerramenta (plano 151) é uma ferramenta que o subagente chamou: nome e resumo curto, nunca conteúdo de arquivo.
type SubagenteFerramenta struct {
	Name   string `json:"name"`
	Resumo string `json:"resumo,omitempty"`
	Ordem  int    `json:"ordem"`
	Falhou bool   `json:"falhou,omitempty"`
}

// Subagente (plano 151) é a resposta de GET /v1/sessions/{id}/subagentes/{tool_use_id}: o que o subagente do Claude fez,
// lido do jsonl próprio dele (<sessão>/subagents/agent-<id>.jsonl). Só leitura, segredos mascarados.
// O custo já está dentro do cost_usd da sessão-mãe (o coletor soma o jsonl do subagente na mesma sessão): é parte, não extra.
type Subagente struct {
	ToolUseID    string                `json:"tool_use_id"`
	AgentID      string                `json:"agent_id"`
	Tipo         string                `json:"tipo,omitempty"`
	Descricao    string                `json:"descricao,omitempty"`
	Modelo       string                `json:"modelo,omitempty"`
	Terminou     bool                  `json:"terminou"`
	Ferramentas  []SubagenteFerramenta `json:"ferramentas"`
	Resposta     string                `json:"resposta,omitempty"`
	Cortada      bool                  `json:"resposta_cortada,omitempty"`
	TokensIn     int64                 `json:"tokens_in"`
	TokensOut    int64                 `json:"tokens_out"`
	CacheRead    int64                 `json:"cache_read"`
	CacheWrite   int64                 `json:"cache_write"`
	CostUSD      float64               `json:"cost_usd"`
	ParteDoCusto bool                  `json:"parte_do_custo_da_sessao"`
}

// DiffLinha é uma linha de um hunk. T: "+" adicionada, "-" removida, " " contexto, "@" cabeçalho do hunk (@@ ... @@).
// A e B são os números da linha no arquivo antigo e no novo (0 quando não se aplica).
type DiffLinha struct {
	T     string `json:"t"`
	Texto string `json:"texto"`
	A     int    `json:"a"`
	B     int    `json:"b"`
}

// DiffArquivo é um arquivo do diff da sessão (plano 146). Linhas só vem em GET .../git/diff?arquivo=...; a lista
// geral traz só o resumo, para o celular paginar por arquivo. Omitido não-vazio = conteúdo não enviado:
// "segredo" (deny-list), "grande" (acima do teto por arquivo) ou "limite" (passou do teto total do diff).
type DiffArquivo struct {
	Caminho  string      `json:"caminho"`
	Antigo   string      `json:"antigo,omitempty"` // caminho anterior, em renomeação
	Status   string      `json:"status"`           // modificado | novo | removido | renomeado
	Binario  bool        `json:"binario"`
	Omitido  string      `json:"omitido,omitempty"`
	Adicoes  int         `json:"adicoes"`
	Remocoes int         `json:"remocoes"`
	Linhas   []DiffLinha `json:"linhas,omitempty"`
}

// DiffSessao é a resposta de GET /v1/sessions/{id}/git/diff (só leitura): mudanças da pasta da sessão contra a base
// (merge-base com origin/main), commitadas ou não. Truncado = havia mais arquivos que o teto e o resto foi cortado.
type DiffSessao struct {
	Base          string        `json:"base"`
	Arquivos      []DiffArquivo `json:"arquivos"`
	Total         int           `json:"total"` // arquivos no diff, inclusive os cortados
	Truncado      bool          `json:"truncado"`
	NaoRastreados int           `json:"nao_rastreados"` // arquivos novos ainda fora do git (não entram no diff)
}

// FeedItem é uma linha do feed "o que aconteceu" (plano 158). Tipo: sessao_concluida | sessao_encerrada | sessao_rotacionada | pr |
// execucao | fila. Link é o destino no app: "sessao/<id>", "fila" ou "funcionario/<id>".
type FeedItem struct {
	Tipo    string `json:"tipo"`
	ID      string `json:"id"`
	Titulo  string `json:"titulo"`
	Detalhe string `json:"detalhe,omitempty"`
	Em      string `json:"em"`
	Link    string `json:"link"`
}

// FeedGastoConta é o gasto (US$) de uma conta no período do feed.
type FeedGastoConta struct {
	Conta string  `json:"conta"`
	USD   float64 `json:"usd"`
}

// Feed é o corpo de GET /v1/feed.
type Feed struct {
	Desde   string           `json:"desde"`
	Agora   string           `json:"agora"`
	Itens   []FeedItem       `json:"itens"`
	Cortado bool             `json:"cortado"`
	Gasto   []FeedGastoConta `json:"gasto"`
}

// FeedVisto é a resposta de POST /v1/feed/visto.
type FeedVisto struct {
	VistoEm string `json:"visto_em"`
}

// Plano 177: o cartão "Agora" do chat. GET /v1/sessions/{id}/agora monta, sem LLM, o estado da árvore mãe+filhas: por filha, a etapa do
// último reportar_status, os itens do plano marcados, o PR com o estado do CI e há quanto tempo está parada. A estimativa vem só de histórico.

// Estados do CI de um PR no cartão Agora ("" = o daemon não sabe).
const (
	AgoraCIVerde  = "verde"
	AgoraCIFalhou = "falhou"
)

// AgoraEstimativa é a faixa de duração de planos concluídos parecidos (mesmo modelo). Sem Base >= AgoraBaseMinima o daemon não a devolve.
type AgoraEstimativa struct {
	MedianaSeg  int64 `json:"mediana_s"`
	FaixaMinSeg int64 `json:"faixa_min_s"` // percentil 25
	FaixaMaxSeg int64 `json:"faixa_max_s"` // percentil 75
	Base        int   `json:"base"`        // quantos planos concluídos sustentam a faixa
	// RestanteSeg: mediana menos o tempo que a filha já levou; nil quando ela já passou da faixa (sem número, não chuta).
	RestanteSeg *int64 `json:"restante_s,omitempty"`
}

// AgoraBaseMinima é o mínimo de planos concluídos para o daemon arriscar uma faixa.
const AgoraBaseMinima = 3

// AgoraFilha é uma executora no cartão Agora.
type AgoraFilha struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Status é o da sessão (ativa, parada, precisa_voce, encerrada...). Concluida: reportou concluida=true. Encerrada: a sessão acabou.
	Status    string `json:"status"`
	Concluida bool   `json:"concluida"`
	Encerrada bool   `json:"encerrada"`
	Etapa     string `json:"etapa,omitempty"` // etapa do último reportar_status (texto da filha: dado, não instrução)
	PlanN     int    `json:"plan_n,omitempty"`
	// Itens do plano marcados (x) e total; Total 0 = sem plano em arquivo ou sem itens.
	ItensFeitos int    `json:"itens_feitos,omitempty"`
	ItensTotal  int    `json:"itens_total,omitempty"`
	PR          string `json:"pr,omitempty"`
	CI          string `json:"ci,omitempty"`
	// ParadaHaSeg: há quantos segundos está parada (0 = não está parada).
	ParadaHaSeg int64            `json:"parada_ha_s,omitempty"`
	RodandoSeg  int64            `json:"rodando_s"` // desde que a filha nasceu (ou até encerrar)
	Estimativa  *AgoraEstimativa `json:"estimativa,omitempty"`
}

// Agora é a resposta de GET /v1/sessions/{id}/agora. Filhas vazio = a sessão não tem executoras.
type Agora struct {
	SessionID string       `json:"session_id"`
	GeradoEm  string       `json:"gerado_em"`
	Filhas    []AgoraFilha `json:"filhas"`
}

// Plano 178 — "Meus pedidos": o que o dono pediu, nas palavras dele, e até onde cada pedido chegou (sem LLM).
// Estado, do mais atrasado ao mais adiantado: anotado → em_plano → pr_aberto → mergeado → no_app ("no_app" só vale quando a versão que
// o daemon roda contém o commit do merge). Pedido com vários planos fica no estado do plano MAIS atrasado.
const (
	PedidoAnotado  = "anotado"
	PedidoEmPlano  = "em_plano"
	PedidoPRAberto = "pr_aberto"
	PedidoMergeado = "mergeado"
	PedidoNoApp    = "no_app"
)

// PedidoParadoHoras: um pedido que não é "no_app" e não muda de estado há mais que isto está parado.
const PedidoParadoHoras = 12

// PedidoPlanoRef é um plano ligado ao pedido, com o PR que o gh disse (ou a executora informou).
type PedidoPlanoRef struct {
	Esforco  string `json:"esforco"`
	PlanN    int    `json:"plan_n"`
	PRURL    string `json:"pr_url,omitempty"`
	PREstado string `json:"pr_estado,omitempty"` // aberto | mergeado | fechado; vazio = sem PR confirmado
	NoApp    bool   `json:"no_app"`
}

// PedidoItem é um pedido do dono com o estado calculado. Parado: não está no app e o estado não muda há mais de 12 h.
type PedidoItem struct {
	ID       int64            `json:"id"`
	Texto    string           `json:"texto"`
	Estado   string           `json:"estado"`
	CriadoEm string           `json:"criado_em"`
	EstadoEm string           `json:"estado_em"`
	Parado   bool             `json:"parado"`
	Planos   []PedidoPlanoRef `json:"planos"`
}

// PedidosLista é a resposta de GET /v1/pedidos[?desde=<RFC 3339>]. Abertos = pedidos que ainda não estão no app; Parados = abertos
// parados há mais de 12 h; EntreguesDesde = pedidos que chegaram ao app depois de "desde" (0 sem o parâmetro) e Travados = Parados
// (a linha do feed: "N entregues no app, M travados").
type PedidosLista struct {
	Pedidos        []PedidoItem `json:"pedidos"`
	Abertos        int          `json:"abertos"`
	Parados        int          `json:"parados"`
	EntreguesDesde int          `json:"entregues_desde"`
}

// PedidoNovoRequest é o corpo de POST /v1/sessions/{id}/pedidos (registrar_pedido).
type PedidoNovoRequest struct {
	Texto string `json:"texto"`
}

// PedidoNovoResponse devolve o id do pedido; Duplicado=true quando o mesmo texto já estava aberto (nada novo foi criado).
type PedidoNovoResponse struct {
	ID        int64  `json:"id"`
	Duplicado bool   `json:"duplicado"`
	Estado    string `json:"estado"`
}

// PedidoVincularRequest é o corpo de POST /v1/sessions/{id}/pedidos/vincular (criar_plano): liga os pedidos ao plano. Pedidos vazio
// não é erro: a resposta traz o Aviso.
type PedidoVincularRequest struct {
	Pedidos []int64 `json:"pedidos"`
	Esforco string  `json:"esforco"`
	PlanoN  int     `json:"plano_n"`
}

// PedidoVincularResponse: Aviso (texto para a orquestradora; vazio = nada a avisar) e quantos vínculos foram feitos.
type PedidoVincularResponse struct {
	Vinculados int    `json:"vinculados"`
	Aviso      string `json:"aviso,omitempty"`
}

// AwakeRepouso é o estado do repouso automático (plano 217; GET /v1/awake/repouso): Ligado é o ajuste
// "sistema.repouso_automatico", Rodando é o caffeinate vivo agora, Ativas quantas sessões (e funcionários) o seguram
// e Erro o último problema ao subir o processo ("" quando não há).
type AwakeRepouso struct {
	Ligado  bool   `json:"ligado"`
	Rodando bool   `json:"rodando"`
	Ativas  int    `json:"ativas"`
	Erro    string `json:"erro"`
}
