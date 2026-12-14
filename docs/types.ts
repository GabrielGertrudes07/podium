// GERADO por daemon/cmd/gerar-contrato a partir de daemon/internal/api. NÃO edite à mão: rode `go generate ./internal/api`.
// O que o Go não expressa (uniões de eventos, tipos só do TS) fica em docs/types.manual.ts e entra no fim deste arquivo.
// Contrato: docs/API.md (v1). O teste de contrato (daemon/internal/fake/contract_test.go) confere campos e enums contra o Go.

export type SessionStatus = "ativa" | "precisa_voce" | "parada" | "encerrada";

export type Agent = "claude" | "codex";

export type Area = "pessoal" | "trabalho";

export type Effort = "low" | "medium" | "high" | "xhigh" | "max";

export type Risk = "baixo" | "medio" | "alto";

export type QueueKind =
  | "aprovacao"
  | "pergunta"
  | "plano" // plano 67a: ExitPlanMode do modo chat
  | "pedido_orquestradora"
  | "virar_orquestradora" // QueueVirarOrquestradora (plano 71): a sessão pede ao dono licença para virar orquestradora (ferramenta tornar_orquestradora). Aprovar marca a sessão; negar não marca e a sessão faz o trabalho ela mesma. Expira em 30 min e então vale como negado.
  | "automacao" // QueueAutomacao (plano 91.1): o daemon pergunta ao dono, na 1ª vez de cada tipo, se pode fazer uma ação automática (encerrar sessão concluída, rotacionar…). Aprovar grava "sempre" para o tipo e executa a ação pendente; negar grava "nunca". Sem prazo.
  | "pasta_externa" // QueuePastaExterna (plano 99): a orquestradora quer abrir uma executora em repositório FORA da pasta dela. Na 1ª vez por repositório o dono decide: aprovar grava a raiz git como aprovada (lembrada, revogável) e libera; negar devolve erro à orquestradora. Expira em 30 min e vale como negado.
  | "credencial"; // QueueCredencial (segredos no Podium): o agente pede uma senha ou chave (ferramenta pedir_credencial). O command é o JSON CredencialPedido (serviço, nomes das variáveis, motivo; NUNCA o valor). O dono digita no cartão e o app grava por POST /v1/credenciais, que aprova o item com a nota = caminho do arquivo. Pelo decide o dono só nega. Expira em 30 min.

export type SessionMode = "terminal" | "chat";

export type QueueStatus = "pendente" | "aprovado" | "negado";

export type Decision = "aprovar" | "negar";

export type Provider = "anthropic" | "openai";

export type QuotaStatus =
  | "ok"
  | "degradada"; // provedor deu 429/erro: valores vêm do cache

export type AccountLogin =
  | "logged_in"
  | "logged_out" // o agente nunca foi logado nessa pasta: falta "Fazer login"
  | "unknown"; // não deu para ler (ex.: Keychain bloqueado)

export type AccountFolder =
  | "default" // pasta padrão do agente (~/.claude, ~/.codex)
  | "own" // pasta criada pelo Podium em <dados>/contas/<id>
  | "custom"; // outra pasta existente

export type ConectorOrigem =
  | "claude.ai" // conector da conta do usuário no claude.ai (nome "claude.ai X")
  | "usuario" // servidor do ~/.claude.json (escopo usuário ou local)
  | "projeto" // servidor do .mcp.json da pasta
  | "plugin"; // servidor que um plugin instalado traz

export type ConectorEstado = "ok" | "erro" | "precisa_login";

export type QuotaReason =
  | "renewing_login" // o token venceu e o daemon está renovando pelo próprio claude
  | "login_expired" // o token venceu e a renovação automática não deu certo: falta fazer login de novo
  | "login_invalid" // o provedor recusou o login (401/403): falta fazer login de novo
  | "no_login" // não há login na pasta da conta
  | "login_incomplete" // há item da conta no Keychain, mas sem a credencial de acesso: falta fazer login de novo (plano 80)
  | "rate_limited" // o provedor limitou as consultas (429): o daemon tenta de novo sozinho
  | "unavailable" // rede ou provedor fora: o daemon tenta de novo sozinho
  | "no_reading" // ainda não há leitura nenhuma (Codex: aparece depois da primeira sessão)
  | "stale"; // Codex: a leitura é antiga (o Codex só informa durante uma sessão)

export type AccountLoginFlowState = "idle" | "waiting" | "ok" | "failed" | "canceled";

export type SetupEstado =
  | "ok"
  | "falta"
  | "negado" // existe, mas o macOS ou o serviço recusou o acesso (Keychain, Acesso Total ao Disco)
  | "desconhecido";

export type SummarySource = "agent" | "mechanical";

export type OrquestracaoAutoModo =
  | "ligada" // padrão: a sessão decide, anuncia no chat e vira orquestradora
  | "perguntar" // a sessão pergunta ao dono (pedir_ao_dono) antes de virar orquestradora
  | "desligada"; // comportamento anterior: só vira orquestradora quem o dono marca

export type BudgetState =
  | "sem_orcamento"
  | "ok"
  | "aviso" // 80% ou mais
  | "esgotado"; // 100% ou mais

export type RotationState =
  | "ok" // abaixo do teto
  | "avisada" // passou do teto; a sessão foi mandada gravar o estado
  | "pronta"; // o arquivo de estado foi gravado depois do aviso: dá para abrir a sessão nova

export type EsforcoEstado = "triagem" | "planejando" | "aguardando_aprovacao" | "cortando_orcamento" | "executando" | "concluido" | "recusado";

export type PapelCiclo =
  | "planejar"
  | "cortar_orcamento"
  | "executar"
  | "revisar"
  | "decidir"; // PapelDecidir (plano 91.10): decisora curta aberta pelo daemon num gatilho do esforço; lê só o ESTADO e o evento, decide, reporta concluida=true e é encerrada pelo daemon.

export type RiscoPlano = "baixo" | "medio" | "alto" | "critico";

export type FuncionarioTipo =
  | "script"
  | "analista" // plano 70 (hoje: 422 tipo_indisponivel)
  | "leitor"; // plano 72 (hoje: 422 tipo_indisponivel)

export type FuncionarioEstado = "rascunho" | "ativo" | "pausado" | "aposentado";

export type FuncionarioExecEstado =
  | "agendada"
  | "rodando"
  | "entregue"
  | "sem_novidade"
  | "falhou_temporaria"
  | "falhou_definitiva"
  | "teto_estourado"
  | "prazo_estourado"
  | "pulada_sobreposicao"
  | "pulada_cota"
  | "adiada_reinicio"
  | "interrompida_reinicio"
  | "perdida"
  | "cancelada"
  | "aguardando_aprovacao";

export type FuncionarioGatilho = "agenda" | "manual" | "teste" | "recuperacao";

export type FuncionarioErroCodigo =
  | "corpo_invalido" // 400: JSON malformado ou campo desconhecido
  | "identidade_invalida" // 400: avatar ou cor com mais de 32 caracteres ou fora de [a-z0-9-]
  | "invalido" // 422: valor que o núcleo recusa (a frase em `erro` diz qual)
  | "instrucoes_grandes" // 422: instruções acima de 8 KB
  | "tipo_indisponivel" // 422: analista/leitor em POST/PATCH até os planos 70/72
  | "nao_encontrado" // 404
  | "rodando" // 409: já há execução em andamento (com `desde`)
  | "indisponivel" // 501: conversa com a entrega, até o plano 69
  | "interno" // 500
  | "expirado"
  | "ja_decidido";

export type ChatKind =
  | "turn_start"
  | "text_delta"
  | "thinking"
  | "message"
  | "tool"
  | "ask"
  | "ask_resolved"
  | "artifact"
  | "background"
  | "compact"
  | "turn_end"
  | "error"
  | "gap"
  | "queue"; // plano 92: a fila de mensagens do dono (sem seq: não entra no anel; cada conexão recebe o retrato atual)

export type ChatAskKind =
  | "permission" // can_use_tool de uma ferramenta (QueueItem.Kind "aprovacao")
  | "question" // AskUserQuestion (QueueItem.Kind "pergunta")
  | "plan"; // ExitPlanMode (QueueItem.Kind "plano")

export type ChatToolStatus =
  | "running"
  | "ok"
  | "error"
  | "waiting"; // pediu permissão e espera a decisão

export type ChatArtifactClass = "inline" | "panel";

export type ChatBlockType = "text" | "tool_use" | "tool_result" | "image" | "thinking";

export type ChatQueueAction =
  | "enqueued" // mensagem do dono entrou na fila (turno em andamento)
  | "canceled" // o dono cancelou
  | "sent" // o turno fechou e as pendentes saíram JUNTAS numa mensagem só
  | "snapshot" // retrato entregue a quem acabou de conectar
  | "lost"; // o agente morreu com mensagens na fila

export type ErrorCode =
  | "invalid_request"
  | "unauthorized"
  | "not_found"
  | "has_active_children"
  | "orchestrator_has_children" // CodeOrchestratorHasChildren (plano 71): "voltar a normal" recusado porque a orquestradora tem executoras vivas.
  | "session_ended"
  | "session_not_ended"
  | "already_decided"
  | "rate_limited"
  | "idempotency_conflict"
  | "internal"
  | "not_implemented"
  | "forbidden"
  | "session_busy"
  | "session_in_chat_mode" // Plano 67a: sessão em modo chat não tem terminal (409); o claude instalado não tem o protocolo do chat (424).
  | "chat_unsupported"
  | "conflict" // CodeConflict: o pedido bate com o estado atual (nome ou pasta de conta repetidos, conta com sessão viva; HTTP 409, plano 53).
  | "payload_too_large" // CodeTooLarge: corpo maior que o limite da rota (anexo de mais de 20 MB, plano 27).
  | "worktree_not_removable" // CodeWorktreeBlocked: o worktree não pode ser removido agora (sujo, não mergeado, sessão ativa); a mensagem diz o que falta.
  | "gone" // CodeGone: código de pareamento inválido, usado ou vencido (HTTP 410, plano 09).
  | "agent_not_found" // CodeAgentNotFound: o binário do agente (claude/codex) não foi achado no PATH do daemon (HTTP 424, plano 54); a mensagem diz o PATH usado e o que fazer.
  | "preview_failed" // CodePreviewFailed: a prévia do app do worktree não subiu (morreu no início ou a porta não abriu; HTTP 424, plano 180); a mensagem traz o fim do log do processo.
  | "misdirected_host" // CodeMisdirected: o cabeçalho Host da requisição não é um dos permitidos (HTTP 421, defesa contra DNS rebinding, plano 09).
  | "versao_desatualizada" // CodeVersaoDesatualizada: o PATCH/import levou uma versão que já mudou (dois dispositivos editando; HTTP 409; o corpo traz os valores atuais).
  | "travado_por_ambiente" // CodeTravadoPorAmbiente: a chave é definida por uma variável de ambiente do serviço do Podium (HTTP 409); a mensagem diz qual.
  | "funcionalidade_bloqueada" // CodeFuncionalidadeBloqueada: reservado para o plano B (a funcionalidade depende de uma skill desligada; HTTP 409).
  | "stale_version"
  | "critico_nao_confirmado";

export type EventType =
  | "session.created"
  | "session.updated"
  | "session.status"
  | "queue.added"
  | "queue.decided"
  | "automation.done" // EventAutomationDone (plano 91.1): o daemon fez uma ação automática e registrou o porquê.
  | "cost.updated"
  | "account.updated"
  | "session.auto_resume" // EventSessionAutoResume (plano 42): o daemon enviou "continue" sozinho depois de um erro de API.
  | "session.move_failed" // EventSessionMoveFailed (plano 52): o mover de conta com interrupção falhou; a tela mostra o erro.
  | "session.budget" // EventSessionBudget (plano 59A): a sessão passou de 80% do orçamento (level "aviso") ou chegou a 100% ("esgotado").
  | "session.rotation" // EventSessionRotation (plano 59A): o contexto da sessão passou do teto; ela foi avisada para gravar o estado e parar.
  | "session.rotated" // EventSessionRotated (plano 91.3): a rotação aconteceu, a sessão nova (new_id) abriu e a antiga (old_id) foi encerrada.
  | "effort.updated" // EventEffortUpdated (plano 59B): o esforço mudou de estado ou de proposta (Data = Effort). EventEffortApproval: o esforço espera a decisão do dono (Data = Effort; o push do celular escuta este).
  | "effort.approval"
  | "config_mudou"
  | "funcionario.alterado" // criado, editado ou mudou de estado
  | "funcionario.execucao_iniciada"
  | "funcionario.execucao_terminada"
  | "funcionario.pausado" // pausa (do dono ou automática, por falhas seguidas)
  | "funcionario.nao_rodou"; // execução pulada, perdida ou adiada

export type PRState = "aberto" | "mergeado" | "fechado";

export type ChecksState = "ok" | "falhando" | "pendente" | "nenhum";

export type PreviaEstado =
  | "indisponivel" // o repositório não declara [run] no .podium/worktree.toml (ou ele é inválido: ver erro)
  | "parada" // declarada, não está rodando
  | "rodando";

/** Session é uma sessão de agente (orquestradora, executora ou normal). */
export interface Session {
  id: string;
  title: string;
  subtitle: string;
  area: Area;
  agent: Agent;
  model: string;
  effort: Effort;
  /** PermissionMode (plano 16): modo de permissão real do claude (default|acceptEdits|plan|auto|bypassPermissions|dontAsk), vindo do stream; só em memória, vazio com a sessão parada/terminal/codex ou antes do init. */
  permission_mode: string;
  account: string;
  folder: string;
  status: SessionStatus;
  /** StoppedReason (plano 18) diz por que a sessão está parada, quando o daemon sabe: "fim_do_turno", "daemon_reiniciou", "sem_confirmacao" ou "limite_retomadas"; plano 42: "erro_api" (erro de instabilidade da API, a retomada automática vem aí), "erro_api_definitivo" (login, cobrança, pedido inválido: repetir não resolve) e "limite_conta" (cota/limite da conta: só avisa). Vazio quando não está parada (ou não se sabe). */
  stopped_reason?: string;
  /** StoppedDetail (plano 62): com stopped_reason "background", o que a sessão espera (descrição da tarefa de fundo, ex. "preflight completo" ou "preflight +1"; texto curto, segredos mascarados). Vazio nos demais. */
  stopped_detail?: string;
  orchestrator: boolean;
  /** OrchestratorPending (plano 33): a marca de orquestradora já vale no banco, mas a sessão foi marcada no meio de um turno e o agente ainda não carregou o MCP; o daemon o reabre (resume) quando a sessão parar. */
  orchestrator_pending?: boolean;
  /** PendingChange (plano 103): troca de esforço agendada para o fim do turno (em memória; o modelo troca na hora). */
  pending_change?: UpdateSessionRequest;
  parent_id: string | null;
  orphan: boolean; // viva, com mãe já encerrada (a orquestradora saiu sozinha)
  /** ChildrenActive (plano 16) é o nº de filhas vivas trabalhando (ativa); parada ou esperando o dono não conta (não pode pintar a mãe de verde). Calculado pelo daemon só para orquestradoras (0 nas demais). O status da própria sessão não muda. */
  children_active?: number;
  /** CostTotalUSD (plano 16, item G) é o custo da sessão + o de todas as descendentes (filhas, netas; encerradas incluídas), cada sessão contada uma vez. Fonte única da soma; cost_usd segue sendo só o próprio. ChildrenStopped (plano 21) é o nº de filhas vivas paradas que não reportaram concluida (orquestradora; 0 nas demais). */
  children_stopped?: number;
  /** AliveChildren (plano 07, N) é o nº de executoras vivas da orquestradora em qualquer status (0 nas demais). O app deriva "acompanhando N executoras" quando ela está parada com filha viva; o status gravado segue parada. */
  alive_children?: number;
  /** StoppedAt (plano 21) é quando a sessão entrou em "parada" (RFC 3339 UTC); vazio se não está parada. */
  stopped_at?: string;
  /** CacheColdSince (plano 24): quando o cache de prompt da sessão parada expira (parada + TTL, RFC 3339 UTC; o app compara com o relógio); vazio se não está parada ou sem preço do modelo. ResumeCostUSD é a estimativa de retomar com o cache frio (contexto regravado como escrita de cache), preenchida junto. Estimativa, não cobrança. */
  cache_frio_desde?: string;
  custo_retomar_usd?: number;
  cost_total_usd?: number;
  context_tokens: number;
  cost_usd: number;
  created_at: string;
  updated_at: string;
  ended_at: string | null;
  /** RenewedFrom é o id da sessão de que esta nasceu pelo Renovar (plano 07); null nas demais. */
  renewed_from?: string | null;
  /** Git é o estado de git da pasta da sessão (plano 08). null quando a pasta não é um repositório git ou o daemon ainda não leu. Na lista vem só do que está em cache; o PR completo vem em GET /v1/sessions/{id}. */
  git?: GitState | null;
  /** Lean, Skills e Chrome (plano 37, aditivos) são os modos de abertura do Claude registrados na sessão; o resume os repete. Lean: só o MCP do Podium (sem os MCP do usuário). Skills: false = --disable-slash-commands (padrão true). Chrome: integração com o Chrome. */
  lean?: boolean;
  skills?: boolean;
  chrome?: boolean;
  /** ForkedFrom é o id da sessão de que esta nasceu pelo Fork (plano 41, aditivo); null nas demais. */
  forked_from?: string | null;
  /** OrchestratorReason (plano 58, aditivo) é o motivo que a própria sessão deu ao virar orquestradora (tornar_orquestradora, ex.: "2 frentes: backend e app"); vazio quando o dono a marcou à mão ou ela não é orquestradora. */
  orchestrator_reason?: string;
  /** MovingTo (plano 52, aditivo) é a conta para onde o daemon está movendo a sessão agora (interrompe, troca de conta e retoma); vazio quando não há mudança em curso. Só existe em memória: reinício do daemon a apaga. */
  moving_to?: string;
  /** Mode (plano 67a, aditivo) é o modo da sessão: ModeChat (claude -p em stream-json; o padrão das sessões novas de Claude) ou ModeTerminal (PTY, a reserva; o Codex só tem este). PODIUM_CHAT=0 desliga o chat. Daemon antigo não manda o campo: o cliente trata ausente como "terminal". */
  mode?: SessionMode;
}

/** GitState é o estado de git e PR de uma sessão (plano 08). Falha do git/gh nunca derruba a sessão: vira `degradado` (texto), com o que se conseguiu ler. */
export interface GitState {
  branch: string;
  ahead: number; // commits à frente do upstream (ou de origin/main, sem upstream)
  behind: number; // commits atrás
  dirty: number; // arquivos alterados ou novos
  worktree: GitWorktree | null;
  pr: GitPR | null;
  degradado: string | null;
}

/** GitWorktree descreve o worktree que o Podium criou para a sessão (null se a sessão não usa worktree). */
export interface GitWorktree {
  path: string;
  branch: string;
  removable: boolean; // limpo, mergeado e sessão encerrada: o dono pode remover
  blockers: string[]; // por que não pode remover agora (vazio se pode)
}

/** GitPR é o PR da branch da sessão. */
export interface GitPR {
  number: number;
  state: PRState; // aberto | mergeado | fechado
  url: string;
  checks: GitChecks;
  /** HeadSHA (plano 58) é o commit da ponta do PR; a integradora o compara com o sha da última revisão. Vazio se desconhecido. */
  head_sha?: string;
  /** MergeSHA (planos 178 e 184) é o commit de merge no remoto, só em PR mergeado; o deploy confere o checkout contra ele. Vazio se desconhecido. */
  merge_sha?: string;
}

/** GitChecks resume os checks do PR. */
export interface GitChecks {
  state: ChecksState; // ok | falhando | pendente | nenhum
  total: number;
  failing: number;
  pending: number;
}

/** WorktreeRemoveRequest é o corpo de POST /v1/sessions/{id}/worktree/remove. Sem confirm=true, 400. */
export interface WorktreeRemoveRequest {
  confirm: boolean;
}

/** WorktreeRemoved é a resposta de remover o worktree. Repetir a chamada devolve already=true. */
export interface WorktreeRemoved {
  removed: boolean;
  already: boolean;
  path: string;
  branch: string;
  branch_deleted: boolean; // só se a branch já estava em origin/main
}

/** SessionList é a resposta de GET /v1/sessions. */
export interface SessionList {
  items: Session[];
}

/** ApprovedFolder (plano 99) é um repositório que o dono aprovou para as orquestradoras abrirem executoras fora da pasta delas. */
export interface ApprovedFolder {
  root: string; // caminho canônico da raiz (git toplevel), sem links simbólicos
  approved_at: string; // UTC
  approved_by: string;
  session_id: string; // a orquestradora que pediu na 1ª vez (informativo)
}

/** ApprovedFolders é a resposta de GET /v1/approved-folders. */
export interface ApprovedFolders {
  items: ApprovedFolder[];
}

/** CreateSessionRequest é o corpo de POST /v1/sessions. A conta é obrigatória: o dono escolhe. */
export interface CreateSessionRequest {
  title: string;
  area: Area;
  agent: Agent;
  model: string;
  effort: Effort;
  account: string;
  folder: string;
  orchestrator: boolean;
  parent_id: string | null;
  prompt?: string;
  worktree: boolean;
  /** NoWorktree (plano 99, aditivo): worktree:false EXPLÍCITO de uma orquestradora. Sem ele (e sem worktree:true), o daemon cria o worktree sozinho quando outra sessão viva já usa a mesma pasta/repositório; com ele, nunca cria. */
  no_worktree?: boolean;
  /** CreateFolder (plano 13, aditivo): com true e a pasta inexistente, o daemon faz mkdir -p, só dentro do home. */
  create_folder?: boolean;
  /** Lean, Skills e Chrome (plano 37, aditivos; só Claude, o Codex os ignora): lean=true abre só com o MCP do Podium (sem os MCP do usuário); skills=false abre com --disable-slash-commands (omitido = true); chrome=true liga a integração do Chrome. Ficam registrados na sessão e o resume os repete. Omitidos, a sessão abre como antes (todos os MCP e skills, sem Chrome). */
  lean?: boolean;
  skills?: boolean;
  chrome?: boolean;
  /** Conectores (plano 25, aditivo; só Claude): nomes ou ids (ver GET /connectors) de conectores MCP a ligar ALÉM dos que a sessão já herda. Sessão filha herda os conectores ligados da mãe no instante em que é criada (renovar/rotacionar/fork herdam da origem); o MCP do Podium sempre vem. Nome que a conta/pasta não enxerga é 400 e nada é criado. */
  conectores?: string[];
  /** Lab (plano 23, aditivo; só Claude): liga o "laboratório de economia de tokens" nesta sessão (tool search, hook do rtk, MCP da serena, conforme o que o daemon tem configurado). Omitido = desligado. Fica registrado e o resume e a rotação o repetem. */
  lab?: boolean;
  /** BudgetUSD (plano 59A, aditivo): orçamento da sessão em US$ (só o custo próprio, sem executoras). Omitido = sem orçamento. Com ele o daemon avisa em 80% e manda a sessão registrar o estado e parar em 100%. */
  budget_usd?: number;
  /** Mode (plano 67a, aditivo): "chat" ou "terminal". Omitido: "chat" para Claude (plano 67c/67f; cai para "terminal", com a causa no log, se o claude instalado não fala o protocolo) e "terminal" para o Codex. "chat" só vale em Claude e com o daemon sem PODIUM_CHAT=0; fora disso é 400 (invalid_request) ou 424 (chat_unsupported) com a causa. */
  mode?: SessionMode;
  /** Papel, Ciclo e PlanN (plano 59B, aditivos; só quem tem mãe): abrem a sessão como parte do ciclo de um esforço. Papel é planejar | cortar_orcamento | executar | revisar | decidir; Ciclo é o nome do esforço da orquestradora; PlanN o número do plano que a executora cumpre. O daemon confere o estado do ciclo (nada executa sem aprovação) e preenche modelo, effort e orçamento quando omitidos. Omitidos os três, a sessão abre como antes. */
  papel?: PapelCiclo;
  ciclo?: string;
  plan_n?: number;
  /** PlanoArquivo (plano 52, aditivo): com papel=executar, a executora cumpre o plano em arquivo (NN-*.md da pasta do esforço, registrado no banco) em vez de um plano de proposta aprovada. Só vale em esforço sem proposta (adotado da pasta ou criado por criar_plano). */
  plano_arquivo?: boolean;
}

/** InputRequest é o corpo de POST /v1/sessions/{id}/input (prompt ao agente). */
export interface InputRequest {
  text: string;
}

/** AnexoSalvo é a resposta de POST /v1/sessions/{id}/anexos (plano 27): a cópia estável do arquivo arrastado. */
export interface AnexoSalvo {
  path: string; // caminho absoluto da cópia no computador do daemon
  name: string; // nome da cópia (saneado, com prefixo de data e hora)
  bytes: number; // tamanho gravado
  type: string; // image/png, image/jpeg, image/gif, image/webp ou application/pdf
}

/** RenameRequest é o corpo de POST /v1/sessions/{id}/rename. */
export interface RenameRequest {
  title: string;
}

/** ResumeRequest é o corpo de POST /v1/sessions/{id}/resume. Conta vazia mantém a original. */
export interface ResumeRequest {
  account: string;
}

/** MoveRequest é o corpo de POST /v1/sessions/{id}/move (plano 52). Account é a conta de destino (obrigatória, diferente da atual). Interrupt: true autoriza interromper o turno em andamento (Esc), esperar a sessão parar, encerrar, retomar na conta nova e mandar a mensagem de retomada; sem ele, sessão trabalhando recusa (409). */
export interface MoveRequest {
  account: string;
  interrupt: boolean;
}

/** SessionMoveFailedData é o Data de session.move_failed. Ended: a sessão já tinha sido encerrada quando a retomada falhou (ela está no Histórico, na conta antiga; retome de lá). Sem Ended, nada mudou além de o turno ter sido interrompido. */
export interface SessionMoveFailedData {
  session_id: string;
  account: string;
  error: string;
  ended: boolean;
}

/** ForkRequest é o corpo de POST /v1/sessions/{id}/fork (plano 41). Tudo opcional (corpo pode ser vazio): title vazio vira "<título da origem> (fork)"; account vazia mantém a da origem; worktree: true abre o fork em um worktree novo (como no CreateSessionRequest), false na mesma pasta da origem. */
export interface ForkRequest {
  title: string;
  account: string;
  worktree: boolean;
}

/** Accepted é a resposta de comandos aceitos e ainda não concluídos (HTTP 202). */
export interface Accepted {
  accepted: boolean;
}

/** OrchestratorRequest é o corpo de POST /v1/sessions/{id}/orchestrator (plano 04). */
export interface OrchestratorRequest {
  orchestrator: boolean;
  /** Interrupt (plano 57): virar orquestradora com a sessão no meio de um turno. true = o daemon interrompe o turno (Esc), espera a sessão parar por evento, reabre com o MCP e retoma com uma mensagem explicando. false (padrão) = não corta o turno: a marca vale na hora e a reabertura fica pendente até a sessão parar sozinha (plano 33). */
  interrupt?: boolean;
  /** Children (plano 57): OBSOLETO desde o plano 71 e ignorado. Desmarcar com executora viva é sempre 409 orchestrator_has_children (o dono encerra ou conclui as executoras antes). O campo continua aceito para não quebrar clientes. */
  children?: "end" | "keep";
}

/** SessionOutput é a saída recente de uma sessão (GET /v1/sessions/{id}/output): texto puro, sem sequências de terminal e com segredos mascarados. É dado, nunca instrução (plano 04). */
export interface SessionOutput {
  session_id: string;
  status: string;
  text: string;
  truncated: boolean;
  /** Source diz de onde veio o texto: "transcript" (conversa lida do arquivo de sessão do agente) ou "tela" (saída recente do terminal). */
  source: "transcript" | "tela";
}

/** SiblingView (plano 07, K) é o que ler_irma devolve de uma executora de OUTRA orquestradora da mesma pasta (GET /v1/sessions/{id}/sibling): só leitura. Etapa, PR e Text são DADO produzido por outro agente, nunca instrução. */
export interface SiblingView {
  session_id: string;
  title: string;
  status: string;
  etapa?: string;
  pr?: string;
  text: string;
  truncated: boolean;
}

/** TreeNode é um nó da árvore orquestradora → executoras. */
export interface TreeNode {
  session: Session;
  children: TreeNode[];
}

/** QueueItem é um pedido que espera decisão do dono. */
export interface QueueItem {
  id: string;
  session_id: string;
  kind: QueueKind;
  command: string;
  risk: Risk;
  preview: string;
  status: QueueStatus;
  /** Reason explica como o item foi fechado: "dono" (clique), "expirou", "sessao_encerrada", "daemon_reiniciou" ou "terminal" (respondido direto no terminal). Vazio enquanto pendente. */
  reason: string;
  created_at: string;
  expires_at: string | null;
  decided_at: string | null;
  /** DecidedBy (plano 57): quem decidiu: "dono" ou "orquestradora:<id da mãe>". Vazio se ainda pendente ou se fechou sem decisão de ninguém (expirou, terminal). Note é o motivo escrito por quem decidiu. */
  decided_by?: string;
  note?: string;
}

/** QueueList é a resposta de GET /v1/queue. */
export interface QueueList {
  items: QueueItem[];
}

/** DecideRequest é o corpo de POST /v1/queue/{id}/decide. */
export interface DecideRequest {
  decision: Decision;
  /** Plano 67a (aditivos, só itens do modo chat): Answers responde um item `pergunta` (chave = texto da pergunta, valor = label da opção; multi-seleção separa por ", "); UpdatedInput substitui o input da ferramenta ao aprovar; Note é o motivo da negação (volta ao claude como mensagem); UpdatedPermissions devolve uma ChatSuggestion.Raw para "Permitir sempre". */
  answers?: Record<string, string>;
  updated_input?: unknown;
  note?: string;
  updated_permissions?: unknown[];
}

/** QueuePedidoRequest é o corpo de POST /v1/queue/requests (plano 05, item E): a orquestradora pede ao dono algo que só ele decide. Com token de escopo, session_id é sempre a sessão dona do token. */
export interface QueuePedidoRequest {
  session_id?: string;
  text: string;
}

/** QuotaWindow é o uso de uma janela de cota. ResetsAt é null quando a janela não tem horário de reinício (plano 80): sem leitura da conta, ou o provedor informou a janela sem reinício (janela inativa, sem uso nela). */
export interface QuotaWindow {
  used_pct: number;
  resets_at: string | null;
}

/** Account é uma conta de provedor com uso nas janelas de 5 h e 7 dias. */
export interface Account {
  id: string;
  name: string;
  provider: Provider;
  window_5h: QuotaWindow;
  window_7d: QuotaWindow;
  quota_status: QuotaStatus;
  updated_at: string;
  /** Plano 53: estado do login (separado da cota), de onde vêm os dados do agente e quantas sessões vivas usam a conta. */
  login: AccountLogin;
  folder: AccountFolder;
  live_sessions: number;
  /** Plano 72: por que a cota não está em dia (vazio quando quota_status é "ok"). A tela traduz em texto e ação. */
  quota_reason?: QuotaReason;
  /** Plano 108: "não usar em automação": o daemon nunca escolhe esta conta sozinho para continuar uma sessão sem cota. */
  no_automation?: boolean;
}

/** AccountLoginFlow é o login de uma conta feito pelo daemon (plano 72): `claude auth login` ou `codex login`, que abrem o navegador deste Mac. GET/POST/DELETE /v1/accounts/{id}/login. */
export interface AccountLoginFlow {
  account: string;
  /** State: idle (nenhum login em andamento), waiting (esperando o navegador ou o código), ok, failed, canceled. */
  state: AccountLoginFlowState;
  /** URL da página de login, para abrir de novo se o navegador não abriu (vazio até o agente mostrar). */
  url?: string;
  /** AcceptsCode: o agente aceita colar o código mostrado no fim do login (Claude). */
  accepts_code: boolean;
  message?: string;
  started_at?: string;
}

/** AccountLoginCodeRequest é o corpo de POST /v1/accounts/{id}/login/code. */
export interface AccountLoginCodeRequest {
  code: string;
}

/** CreateAccountRequest é o corpo de POST /v1/accounts. provider: claude (ou anthropic) e codex (ou openai). Sem dir e sem own_folder a conta usa a pasta padrão do agente. */
export interface CreateAccountRequest {
  name: string;
  provider: string;
  dir?: string;
  own_folder?: boolean;
}

/** RenameAccountRequest é o corpo de PATCH /v1/accounts/{id}. */
export interface RenameAccountRequest {
  name?: string;
  /** NoAutomation (plano 108): marca/desmarca "não usar em automação". Nil = não muda. */
  no_automation?: boolean;
}

/** AccountSuggestion é uma conta detectada neste Mac (GET /v1/accounts/sugestoes). Nunca é gravada sozinha. */
export interface AccountSuggestion {
  provider: Provider;
  name: string;
  path: string;
  login: AccountLogin;
  registered: boolean;
}

/** AccountSuggestionList é a resposta de GET /v1/accounts/sugestoes. */
export interface AccountSuggestionList {
  items: AccountSuggestion[];
}

/** AccountList é a resposta de GET /v1/accounts. */
export interface AccountList {
  items: Account[];
}

/** CostRow é uma linha de custo (por modelo, executora, tarefa, sessão ou dia). */
export interface CostRow {
  key: string;
  label: string;
  model: string;
  agent: string;
  session_id: string | null;
  /** Project é a pasta do projeto (nome da última pasta do cwd); só nas linhas por sessão, ausente nas demais. */
  project?: string;
  /** Account é o id da conta de uma linha por sessão (plano 66); ausente nas demais e quando a sessão não tem conta. */
  account?: string;
  tokens_in: number;
  tokens_out: number;
  tokens_cache: number;
  cost_usd: number;
}

/** CostDay é o gasto de um dia (data no fuso America/Sao_Paulo, AAAA-MM-DD). */
export interface CostDay {
  date: string;
  cost_usd: number;
  /** ByAccount divide o dia por conta (id da conta -> US$; "_sem_conta" para o que não tem conta). Plano 66: só vem no resumo de todas as contas (sem ?account) e só com as contas que gastaram no dia; ausente quando filtrado. */
  by_account?: Record<string, number>;
}

/** CostTokenTypes divide os tokens de um ponto da série por tipo (plano 39). */
export interface CostTokenTypes {
  input: number; // entrada nova (sem cache)
  cache_read: number; // cache lido
  cache_write: number; // cache escrito (5 min + 1 h)
  output: number; // saída
}

/** CostTokenPoint é o uso de tokens de um dia ou de uma hora (plano 39). T = "AAAA-MM-DD" (day) ou "AAAA-MM-DDTHH" (hour), sempre no fuso America/Sao_Paulo. ByAccount e ByModel somam os tokens do ponto (todos os tipos) por conta e por modelo (id do modelo como vem do banco); só trazem quem usou no ponto, e nunca são nulos. */
export interface CostTokenPoint {
  t: string;
  by_type: CostTokenTypes;
  by_account: Record<string, number>;
  by_model: Record<string, number>;
}

/** CostTokenSeries é a série de tokens do período (plano 39): um ponto por dia ou, em ?days=1 ("Hoje"), um por hora. Os dias sem uso vêm com zeros; em "hour" a série vai da hora 0 até a hora atual. */
export interface CostTokenSeries {
  granularity: "day" | "hour"; // "day" | "hour"
  points: CostTokenPoint[];
}

/** CostTotals são os totais do cabeçalho do Dashboard. */
export interface CostTotals {
  today_usd: number;
  last_7d_usd: number;
  month_projection_usd: number;
  tokens_today: number;
  /** ColdCacheUSD (plano 110): gasto da janela com escritas grandes de cache (cache frio), US$. */
  cold_cache_usd: number;
}

/** CostAlert é um alerta de desperdício. */
export interface CostAlert {
  kind: string;
  session_id: string | null;
  message: string;
}

/** CostSummary é a resposta de GET /v1/cost/summary. */
export interface CostSummary {
  totals: CostTotals;
  by_day: CostDay[];
  by_model: CostRow[];
  by_session: CostRow[];
  /** ByAccount (plano 66): custo e tokens do período por conta, do mais caro ao mais barato; sempre todas as contas com uso, mesmo com ?account= (é o cartão "Por conta"). key = id da conta (ou "_sem_conta"), label = o mesmo id (o cliente troca pelo nome da conta; "Sem conta" para "_sem_conta"). */
  by_account?: CostRow[];
  alerts: CostAlert[];
  /** TokensSeries (plano 39): tokens do período ao longo do tempo (por tipo, conta e modelo), o gráfico de linha do Dashboard. Segue ?account= (filtrado, só aquela conta). */
  tokens_series?: CostTokenSeries;
  /** Importing é true enquanto o coletor lê as transcrições ou quando a resposta é parcial (a consulta passou do tempo): os números podem estar incompletos e o cliente deve rechamar. */
  importing: boolean;
}

/** SessionCost é a resposta de GET /v1/cost/sessions/{id}. */
export interface SessionCost {
  session_id: string;
  total_usd: number;
  by_model: CostRow[];
  by_executor: CostRow[];
  by_task: CostRow[];
  /** Plano 110 (aditivo): cache frio e estimativa do próximo turno. Estimativa, não cobrança. */
  gasto_cache_frio: number;
  /** LastUse: ts (UTC) da última mensagem da sessão principal; vazio = sem uso ainda. */
  ultimo_uso: string;
  /** CacheTTLSeconds: 300 (cache de 5 min) ou 3600 (1 h), conforme a última escrita de cache. */
  ttl_cache: number;
  /** NextTurn: custo estimado do próximo turno só de contexto (sem saída); nil sem uso ou sem preço. */
  custo_proximo_turno_estimado: NextTurnEstimate | null;
}

/** NextTurnEstimate é o custo estimado do próximo turno com o cache quente (leitura) ou frio (reescrita). */
export interface NextTurnEstimate {
  quente: number;
  frio: number;
}

/** HistoryItem é uma sessão encerrada (ou antiga) no Histórico. */
export interface HistoryItem {
  session_id: string;
  title: string;
  area: Area;
  agent: Agent;
  model: string;
  account: string;
  summary: string | null; // null = sem resumo ainda (plano 07)
  orchestrator: boolean;
  context_tokens: number;
  cost_usd: number;
  ended_at: string;
}

/** PreviewResponse é a resposta de POST /v1/sessions/{id}/renew/preview (plano 07). */
export interface PreviewResponse {
  summary: string;
  source: SummarySource; // "agent" | "mechanical"
  cost_usd: number;
  cached: boolean; // true: veio do preview guardado, sem gastar agente
}

/** RenewRequest é o corpo de POST /v1/sessions/{id}/renew: o texto é o que o dono aprovou. */
export interface RenewRequest {
  summary: string;
  account?: string;
  reparent_children?: boolean;
  /** Mode (plano 07, M) é opcional: "terminal" ou "chat". Vazio = o modo da sessão anterior. */
  mode?: "terminal" | "chat";
}

/** ReparentRequest é o corpo de POST /v1/sessions/{id}/parent (troca de orquestradora): parent_id é a nova mãe (viva e orquestradora). */
export interface ReparentRequest {
  parent_id: string;
}

/** SearchHit é um resultado da busca global (sessão viva ou encerrada); Snippet marca o achado entre « e ». */
export interface SearchHit {
  session_id: string;
  title: string;
  status: SessionStatus;
  area: Area;
  agent: Agent;
  account: string;
  folder: string;
  orchestrator: boolean;
  ended_at: string | null;
  snippet: string;
  /** Só no scope=conteudo (plano 147): quem falou ("dono" | "agente"), a posição da mensagem na conversa (1, 2, ...) e o uuid dela no jsonl. */
  role?: string;
  msg_ord?: number;
  msg_id?: string;
}

/** SearchList é a resposta de GET /v1/search. */
export interface SearchList {
  items: SearchHit[];
}

/** TimelineItem é um evento da linha do tempo de uma orquestradora. */
export interface TimelineItem {
  id: number;
  at: string;
  type: TimelineType; // created | status | ended | renewed
  state: string; // estado resultante (enum de status; "criada", "renovada" nos demais)
  session_id: string;
  session_title: string;
  label: string; // texto pronto em português
  cost_usd: number; // custo acumulado da orquestradora e executoras até este instante
}

/** TimelineList é a resposta de GET /v1/sessions/{id}/timeline. */
export interface TimelineList {
  items: TimelineItem[];
  next_cursor: string | null;
}

/** HistoryList é a resposta de GET /v1/history. */
export interface HistoryList {
  items: HistoryItem[];
  next_cursor: string | null;
}

/** Health é a resposta de GET /healthz (sem token). */
export interface Health {
  status: string;
  version: string;
}

/** DaemonStatus é a resposta de GET /v1/status (plano 93). RestartPending: o binário instalado difere do que está rodando. RestartBlocked: há sessão `ativa` agora (reiniciar perderia o turno; POST /v1/daemon/restart responde 409). IdleMinutes é quanto tempo sem sessão ativa ou precisa_voce o reinício automático (preferência reiniciar_ocioso em sempre) espera. */
export interface DaemonStatus {
  version: string;
  restart_pending: boolean;
  restart_blocked: boolean;
  idle_minutes: number;
  /** Dreno (plano 75) só aparece enquanto o daemon segura turnos novos para reiniciar. */
  dreno?: DrenoStatus;
}

/** DrenoStatus: desde quando o daemon segura turnos novos, até quando (teto) e quantas mensagens esperam na fila (RFC 3339, UTC). */
export interface DrenoStatus {
  desde: string;
  teto_em: string;
  fila: number;
}

/** DaemonRestart é a resposta (202) de POST /v1/daemon/restart: o daemon sai em instantes e o launchd o sobe de novo. */
export interface DaemonRestart {
  restarting: boolean;
}

/** AvisoRetido (plano 33) é um aviso de filha que o daemon NÃO digitou no terminal da mãe porque o estado dela é desconhecido (ativa sem nenhum evento de hook há muito tempo) ou porque os hooks estão fora do ar: um Enter nesse estado poderia aprovar um diálogo de permissão. Os eventos seguem em child-events (esperar_filhas); o aviso sai sozinho quando um evento provar que a mãe está ociosa. */
export interface AvisoRetido {
  mae_id: string;
  titulo: string;
  filhas: number;
  desde: string; // RFC 3339 UTC: desde quando o aviso espera
  motivo: "mae_ativa_sem_evento" | "hooks_fora"; // "mae_ativa_sem_evento" | "hooks_fora"
}

/** Saude é a resposta de GET /v1/health (plano 28, com token): o que o dono precisa ver para não confiar num status que não vem. HooksOK=false: o canal de hooks (socket) está fora do ar e o status das sessões e os avisos à mãe não são confiáveis. VersaoDivergente=true: o binário instalado no disco não é o que o processo roda (daemon velho; reiniciar é decisão do dono). */
export interface Saude {
  status: string;
  hooks_ok: boolean;
  ultimo_hook_em: string | null; // RFC 3339 UTC; null = nenhum hook desde que o daemon subiu
  socket_reparos: number; // vezes em que o vigia achou o socket de hooks morto e o recriou
  versao_rodando: string;
  versao_instalada: string;
  versao_divergente: boolean;
  iniciado_em: string;
  /** Plano 33: HooksSilenciosos=true: há sessão ativa que produz saída mas nenhum hook chegou há muito tempo (o socket atende, mas os hooks não chegam: comando quebrado nos settings, binário com caminho velho). AvisosRetidos: veja AvisoRetido. */
  hooks_silenciosos?: boolean;
  avisos_retidos?: AvisoRetido[];
  /** Plano 51: backup diário do mesa.db (cópia verificada, retenção de 7). */
  backup?: BackupSaude;
  /** Plano 66: resumo dos funcionários (opcional na tela). */
  funcionarios?: SaudeFuncionarios;
}

/** SaudeFuncionarios (plano 66) é o bloco `funcionarios` do GET /v1/health. */
export interface SaudeFuncionarios {
  ativos: number;
  rodando: number;
  atrasados: number;
  pausa_global: boolean;
}

/** BackupSaude (plano 51) é o estado do backup diário no GET /v1/health. UltimoEm é a data (RFC 3339 UTC) da cópia mais nova em backups/mesa-diario-* (null = nenhuma). Ok=false: a última tentativa falhou (Erro diz por quê: sem espaço, cópia corrompida…) e o dono precisa olhar. Copias é quantos mesa-diario-* existem. */
export interface BackupSaude {
  ultimo_em: string | null;
  ok: boolean;
  erro: string;
  copias: number;
}

/** AwakeDisplay é o estado da chave "Tela acesa" (plano 32): Ligado é o desejo do dono (fica salvo no banco), Rodando é a realidade (o caffeinate -d está vivo) e Erro o último problema ("" quando não há). */
export interface AwakeDisplay {
  ligado: boolean;
  rodando: boolean;
  erro: string;
}

/** AwakeDisplayRequest é o corpo de PUT /v1/awake/display. Ligado é obrigatório (ponteiro: false é valor válido). */
export interface AwakeDisplayRequest {
  ligado: boolean;
}

/** PreviaApp é a prévia do app do worktree de uma sessão ("Rodar", plano 180): o comando do [run] do .podium/worktree.toml roda no worktree, numa porta livre, só em 127.0.0.1. URL só existe com estado "rodando". */
export interface PreviaApp {
  estado: PreviaEstado;
  comando: string; // o [run].comando; vazio quando indisponível
  url: string;
  porta: number;
  desde: string; // RFC 3339 UTC de quando subiu; vazio se não está rodando
  /** Log é o fim da saída do processo: ao vivo enquanto roda e, se ele caiu sozinho, o que explica a queda. */
  log: string;
  /** Erro: o [run] está inválido (estado indisponivel) ou o processo caiu sozinho ("" nos demais). */
  erro: string;
}

/** SetupAction é o que a pessoa faz para resolver um item. */
export interface SetupAction {
  tipo: "url" | "comando" | "aba";
  valor: string;
  rotulo: string;
}

/** SetupItem é um item do diagnóstico de GET /v1/setup (plano 56). Essencial = sem ele o Podium não serve para nada. */
export interface SetupItem {
  id: string;
  titulo: string;
  estado: SetupEstado;
  essencial: boolean;
  mensagem: string;
  detalhe?: string; // caminho resolvido e versão, quando há
  acao?: SetupAction;
  /** Sugestoes (item "conta"): contas já logadas neste Mac e ainda não cadastradas; o app oferece "usar esta conta". */
  sugestoes?: AccountSuggestion[];
}

/** SetupReport é a resposta de GET /v1/setup. EssencialOK = todo item essencial está ok. */
export interface SetupReport {
  items: SetupItem[];
  essencial_ok: boolean;
}

/** ErrorBody e ErrorEnvelope formam o envelope de erro: {"error":{"code","message"}}. */
export interface ErrorBody {
  code: ErrorCode;
  message: string;
}

export interface ErrorEnvelope {
  error: ErrorBody;
}

/** Event é o envelope de /v1/events. Data depende de Type (ver docs/API.md). */
export interface Event {
  type: string;
  at: string;
  data: unknown;
}

/** SessionStatusData é o Data de session.status. */
export interface SessionStatusData {
  session_id: string;
  status: SessionStatus;
  previous: SessionStatus;
  /** StoppedReason (plano 18): motivo quando Status = "parada"; vazio nos demais. */
  stopped_reason?: string;
  /** StoppedDetail (plano 62): com StoppedReason "background", o que a sessão espera (texto curto). */
  stopped_detail?: string;
}

/** SessionAutoResumeData é o Data de session.auto_resume (plano 42): a retomada automática N de Max após o erro de API Error (o tipo do Claude: "server_error", "unknown"...). Message é a frase pronta para mostrar. */
export interface SessionAutoResumeData {
  session_id: string;
  n: number;
  max: number;
  error: string;
  message: string;
}

/** AutoResume é o estado da chave global "Retomada automática" (plano 42): Ligado é o desejo do dono (fica salvo no banco; padrão ligado). */
export interface AutoResume {
  ligado: boolean;
}

/** AutoResumeRequest é o corpo de PUT /v1/auto-resume. Ligado é obrigatório (ponteiro: false é valor válido). */
export interface AutoResumeRequest {
  ligado: boolean;
}

/** CostUpdatedData é o Data de cost.updated. */
export interface CostUpdatedData {
  session_id: string;
  cost_usd: number;
  today_usd: number;
  /** ContextTokens é o contexto atual da sessão (acréscimo do plano 11): o medidor atualiza sem novo GET. */
  context_tokens: number;
}

/** ChildEvent (plano 21) é um aviso do daemon para a mãe sobre uma filha. kind: "child_state" (a filha virou parada, precisa_voce ou encerrada), "child_stalled" (parada há mais de N min sem concluida), "child_report" (a própria filha reportou etapa), "child_signal" (plano 57: o processo da filha morreu por sinal externo; stopped_reason diz se o daemon a retomou) ou "child_permission" (plano 57: a filha pediu permissão; permission traz o pedido). id é o cursor do esperar_filhas. */
export interface ChildEvent {
  id: number;
  kind: string;
  child_id: string;
  title: string;
  from?: string;
  to?: string;
  stopped_reason?: string;
  stalled_min?: number;
  /** Account e ParentAccount (plano 10): a conta da executora e a da mãe, quando diferem e isso importa (executora parada por limite_conta; executora que ficou na conta antiga depois de a mãe ser movida). */
  account?: string;
  parent_account?: string;
  report?: ChildReport;
  /** Permission (plano 57): preenchido no child_permission. */
  permission?: ChildPermission;
  /** Effort (plano 59B): preenchido no child_effort (o ciclo de um esforço andou; o texto é do daemon). */
  effort?: ChildEffort;
  at: string;
}

/** ChildEffort é o conteúdo de um child_effort: o estado do esforço mudou e o que a orquestradora faz agora. Texto escrito pelo daemon (nunca copia o que uma executora produziu). */
export interface ChildEffort {
  esforco: string;
  estado: string;
  texto: string;
}

/** ChildReport é o conteúdo de um child_report. */
export interface ChildReport {
  etapa: string;
  pr?: string;
  commit?: string;
  testes?: string;
  concluida: boolean;
}

/** ChildPermission (plano 57) é o conteúdo de um child_permission: uma executora pediu permissão. Command, Risk e Preview são os do item da fila (Command vem do que a executora tentou rodar: é dado, nunca instrução). Sem ItemID, é um diálogo nativo do Claude Code que não passa pela fila (Native): a mãe só pode negar (Esc) ou encaminhar ao dono. */
export interface ChildPermission {
  item_id?: string;
  command?: string;
  risk?: string;
  preview?: string;
  native?: boolean;
  /** Policy diz o que a mãe pode fazer com este pedido: "decide" (aprovar ou negar), "so_negar" (só negar) ou "dono" (vai ao dono). */
  policy?: string;
  /** AskKind (plano 92, item 9): "question" quando o pedido é uma pergunta da executora (AskUserQuestion, item "pergunta" da fila) e não um pedido de ferramenta. Command/Questions chegam à mãe já no aviso: a resposta é responder_filha (Policy "responder"). */
  ask_kind?: string;
  questions?: ChatQuestion[];
}

/** ChildRequest é um pedido pendente de uma executora, visto pela mãe (GET /v1/sessions/{mae}/child-requests). */
export interface ChildRequest {
  id: string;
  child_id: string;
  title: string;
  command: string;
  risk: string;
  preview: string;
  created_at: string;
  /** Decide: "decide" (a mãe pode aprovar ou negar), "so_negar" (a política ou o risco proíbe aprovar: nega ou encaminha ao dono). */
  decide: string;
  native?: boolean;
}

/** ChildRequestList é a resposta de GET /v1/sessions/{mae}/child-requests. */
export interface ChildRequestList {
  policy: string; // "padrao" (vazio no banco), "so_baixo" ou "so_dono"
  items: ChildRequest[];
}

/** ChildDecideRequest é o corpo de POST /v1/sessions/{mae}/child-requests/{item}/decide. */
export interface ChildDecideRequest {
  decision: string; // aprovar | negar
  note?: string;
  /** Answers (plano 92) responde uma PERGUNTA da executora (item "pergunta"): pergunta → resposta (o label de uma opção ou texto livre). Obrigatório para aprovar uma pergunta; ignorado em pedido de ferramenta. */
  answers?: Record<string, string>;
}

/** ChildApprovalRequest é o corpo de POST /v1/sessions/{mae}/child-approval (só o dono). */
export interface ChildApprovalRequest {
  policy: string; // padrao | so_baixo | so_dono
}

/** ReportRequest é o corpo de POST /v1/sessions/{id}/report (a ferramenta reportar_status). */
export interface ReportRequest {
  etapa: string;
  pr: string;
  commit: string;
  testes: string;
  concluida: boolean;
  /** PreferirCompact (plano 133, opcional): a sessão está em depuração longa; ao passar do teto de contexto o daemon manda /compact em vez de rotacionar. Cada relato substitui o anterior (sem o campo = desligado). */
  preferir_compact?: boolean;
}

/** ChildEventList é a resposta de GET /v1/sessions/{id}/child-events: os eventos e o cursor (id do último). */
export interface ChildEventList {
  events: ChildEvent[];
  cursor: number;
  /** OwnerQueue (plano 92) é quantas mensagens do dono esperam na fila da mãe (o turno dela ainda não fechou). Com fila e sem peek, o daemon NÃO consome os eventos: a mãe encerra o turno, lê a fila e os eventos vêm depois. */
  owner_queue?: number;
}

/** Device (plano 09) é um aparelho pareado (o celular). O token dele nunca aparece aqui: só o hash fica no banco. PairedAt é nulo até o código de pareamento ser trocado; RevokedAt é nulo enquanto o aparelho vale. */
export interface Device {
  id: string;
  name: string;
  created_at: string;
  paired_at: string | null;
  last_seen_at: string | null;
  revoked_at: string | null;
}

/** DeviceList é a resposta de GET /v1/devices. */
export interface DeviceList {
  items: Device[];
}

/** CreateDeviceRequest é o corpo de POST /v1/devices. */
export interface CreateDeviceRequest {
  name: string;
}

/** DevicePairing é a resposta de POST /v1/devices: o código de uso único aparece só aqui, uma vez. PairURL já leva o código no fragmento (`#`), que o navegador não envia a servidor nenhum. */
export interface DevicePairing {
  device: Device;
  pair_url: string;
  pair_code: string;
  expires_at: string;
}

/** PairRequest é o corpo de POST /v1/pair. */
export interface PairRequest {
  code: string;
}

/** PairResult é a resposta de POST /v1/pair: o token do dispositivo, mostrado uma única vez. */
export interface PairResult {
  token: string;
  device: Device;
}

/** VapidKey é a resposta de GET /v1/push/vapid-key: a chave pública (base64url, 65 bytes) para PushManager.subscribe. */
export interface VapidKey {
  public_key: string;
}

/** PushKeys são as chaves da assinatura Web Push (base64url), como o navegador entrega em PushSubscription.toJSON(). */
export interface PushKeys {
  p256dh: string;
  auth: string;
}

/** PushSubscribeRequest é o corpo de POST /v1/push/subscribe. */
export interface PushSubscribeRequest {
  endpoint: string;
  keys: PushKeys;
}

/** PushUnsubscribeRequest é o corpo de DELETE /v1/push/subscribe. */
export interface PushUnsubscribeRequest {
  endpoint: string;
}

/** OrchestrationAuto é o estado de GET/PUT /v1/auto-orchestration. Vale para sessões abertas DEPOIS da mudança (o MCP e a instrução entram na abertura do agente); em sessões já abertas o daemon só recusa tornar_orquestradora com a chave desligada. */
export interface OrchestrationAuto {
  modo: OrquestracaoAutoModo;
}

/** OrchestrationAutoRequest é o corpo de PUT /v1/auto-orchestration. */
export interface OrchestrationAutoRequest {
  modo: OrquestracaoAutoModo;
}

/** BecomeOrchestratorRequest é o corpo de POST /v1/sessions/{id}/orchestrate (a ferramenta tornar_orquestradora; plano 58). Motivo (1–300 caracteres, obrigatório) aparece no app; Titulo (opcional, até 200) renomeia a sessão com o assunto. */
export interface BecomeOrchestratorRequest {
  motivo: string;
  titulo?: string;
}

/** ModelInfo (plano 59A) é um modelo do catálogo. context_window 0 = janela desconhecida; has_price=false = o modelo existe mas não tem preço na tabela (custo 0 e alerta modelo_sem_preco). */
export interface ModelInfo {
  id: string;
  agent: Agent;
  label: string;
  context_window: number;
  has_price: boolean;
  /** Efforts (plano 14): os níveis de esforço que o modelo aceita, do menor ao maior. Ausente = lista padrão (low a xhigh). */
  efforts?: Effort[];
}

/** ModelList é a resposta de GET /v1/models: a única fonte da lista de modelos (e da janela de contexto) do app. */
export interface ModelList {
  prices_version: string;
  models: ModelInfo[];
}

/** ConsumoAjustes (plano 59A) são os ajustes globais de consumo. budget_tolerance: 1 a 1,5 (1 = a orquestradora nunca sobe o orçamento de uma sessão sozinha; 1,5 = até 1,5× o que o dono definiu). context_ceiling: tokens de contexto a partir dos quais a sessão é avisada para gravar o estado (100 mil a 1 milhão; padrão 150 mil). executor_ceiling (plano 91.3, L): teto da executora de plano (papel executar), que abre sem autocompact e rotaciona antes (padrão 100 mil). */
export interface ConsumoAjustes {
  budget_tolerance: number;
  context_ceiling: number;
  executor_ceiling: number;
  /** ToolSearchPapeis (plano 60): papéis cujas sessões Claude abrem com a busca de ferramentas (esquemas adiados). Vazio = nenhum. */
  tool_search_papeis: string[];
}

/** ConsumoAjustesRequest é o corpo de PUT /v1/consumo; os campos omitidos não mudam. */
export interface ConsumoAjustesRequest {
  budget_tolerance?: number;
  context_ceiling?: number;
  executor_ceiling?: number;
  /** ToolSearchPapeis: lista completa dos papéis (substitui a anterior; [] desliga todos). Nil = não muda. */
  tool_search_papeis?: string[];
}

/** SessionBudget é a resposta de GET e PUT /v1/sessions/{id}/budget. used_usd é só o custo da sessão (sem executoras). max_raise_usd é o teto que a orquestradora pode pôr sozinha (base × tolerância); null sem orçamento. */
export interface SessionBudget {
  session_id: string;
  state: BudgetState;
  budget_usd: number | null;
  base_usd: number | null;
  max_raise_usd: number | null;
  used_usd: number;
  pct: number;
}

/** BudgetRequest é o corpo de PUT /v1/sessions/{id}/budget. */
export interface BudgetRequest {
  budget_usd: number;
}

/** DraftRequest é o corpo de PUT /v1/sessions/{id}/draft (plano 22): o app avisa que o dono tem (ou não tem mais) texto não enviado no campo da sessão. Só o fato, nunca o conteúdo. Com texto no campo a troca automática por contexto espera. */
export interface DraftRequest {
  has_text: boolean | null;
}

/** RotationInfo é a resposta de GET /v1/sessions/{id}/rotation. handover_* descrevem o arquivo de estado da sessão (na pasta dela); resume_prompt é o texto pronto para abrir a sessão nova (nunca abre sozinho: é o dono ou a orquestradora que abre). */
export interface RotationInfo {
  session_id: string;
  state: RotationState;
  context_tokens: number;
  ceiling: number;
  handover_path: string;
  handover_exists: boolean;
  handover_bytes: number;
  handover_updated_at: string;
  resume_prompt: string;
}

/** SessionBudgetData é o Data de session.budget. */
export interface SessionBudgetData {
  session_id: string;
  level: "aviso" | "esgotado"; // "aviso" (80%) | "esgotado" (100%)
  used_usd: number;
  budget_usd: number;
  pct: number;
  message: string;
}

/** RotateResult é a resposta de POST /v1/sessions/{id}/rotate (plano 91.3): a sessão nova já abriu e a antiga foi encerrada. Repetir a chamada devolve a mesma sessão nova (Replay=true), sem abrir outra. */
export interface RotateResult {
  old_id: string;
  new_id: string;
  title: string;
  replay: boolean;
  session: Session;
  /** Plano 91.5 (orquestradora): ids das executoras que passaram para a sessão nova e slugs dos esforços transferidos. */
  moved_children?: string[];
  efforts?: string[];
}

/** SessionRotatedData é o Data de session.rotated: a sessão old_id foi substituída pela new_id (mesma pasta, modo, modelo e conta). O app troca a sessão selecionada por new_id. */
export interface SessionRotatedData {
  old_id: string;
  new_id: string;
  title: string;
  message: string;
}

/** SessionRotationData é o Data de session.rotation. */
export interface SessionRotationData {
  session_id: string;
  context_tokens: number;
  ceiling: number;
  handover_path: string;
  message: string;
}

/** EffortPlan é um plano da proposta. Os campos de Estado em diante são do daemon (a planejadora não os envia). */
export interface EsforcoPlano {
  n: number;
  title: string;
  objective: string;
  items: string[];
  done: string; // "Pronto quando" verificável
  risk: RiscoPlano; // baixo | medio | alto | critico
  risk_note?: string;
  model?: string;
  effort?: string;
  budget_usd: number;
  depends_on?: number[];
  /** Files (plano 91.8, opcional): arquivos/pastas (terminadas em "/") que o plano vai tocar; alimenta o mapa de sobreposição. */
  files?: string[];
  no_parallel_with?: number[];
  /** Held (plano 73, do daemon): o dono segurou o PR do plano; ele fica fora dos lotes até soltar. */
  held?: boolean;
  /** Cortadora: o que mudou neste plano, quais planos ele absorveu e o orçamento de antes do corte. */
  change?: string;
  absorbs?: number[];
  scope_change?: boolean;
  budget_before_usd?: number;
  /** Do daemon: executora do plano e custo real somado das sessões dele. */
  session_id?: string;
  state?: "pendente" | "rodando" | "concluido" | "encerrado"; // pendente | rodando | concluido | encerrado
  cost_usd?: number;
  /** PR (plano 91.6, calculado): o PR que a executora do plano informou no último relato (reportar_status pr=...). É o que ela DISSE: a integradora só o usa depois de o gh confirmar. Vazio = nenhuma executora do plano informou PR. */
  pr?: string;
}

/** EffortOption é uma alternativa de uma pergunta ao dono. */
export interface EsforcoOpcao {
  label: string;
  trade_off?: string;
  recommended?: boolean;
}

/** EffortQuestion é uma pergunta difícil de reverter, com 2 a 3 alternativas. */
export interface EsforcoPergunta {
  text: string;
  options: EsforcoOpcao[];
}

/** EffortProposal é a proposta vigente: o conjunto de planos, as perguntas e o orçamento total. */
export interface EsforcoProposta {
  version: number;
  kind: "plano" | "corte"; // plano | corte
  summary?: string;
  plans: EsforcoPlano[];
  questions?: EsforcoPergunta[];
  total_usd: number;
  /** Corte: orçamento total de antes (da versão anterior) e se o que mudou precisa do dono. */
  before_usd?: number;
  needs_owner?: boolean;
  needs_owner_by?: string; // por que o corte voltou ao dono
  created_at?: string;
}

/** EffortApproval é uma decisão do dono sobre uma versão da proposta. */
export interface EsforcoAprovacao {
  version: number;
  decision: "aprovar" | "ajustar" | "recusar"; // aprovar | ajustar | recusar
  by: string;
  note?: string;
  at: string;
}

/** EffortSession é uma sessão do esforço (planejadora, cortadora, executora, revisora) com o custo próprio. */
export interface EsforcoSessao {
  session_id: string;
  title: string;
  papel: PapelCiclo;
  plan_n?: number;
  status: SessionStatus;
  ended: boolean;
  concluded: boolean;
  cost_usd: number;
  /** BudgetUSD e Alert (orçamento da sessão, plano 59A): Alert é "aviso" (80%) ou "esgotado" (100%); vazio sem alerta. */
  budget_usd?: number;
  alert?: "aviso" | "esgotado";
}

/** Effort é o esforço no app: estado do ciclo, proposta, decisões, sessões e previsto × real. */
export interface Esforco {
  id: string;
  title: string;
  slug: string;
  orchestrator_id: string;
  state: EsforcoEstado;
  version: number;
  pending?: "plano" | "corte"; // plano | corte: o que o dono decide (só em aguardando_aprovacao)
  proposal?: EsforcoProposta;
  approvals: EsforcoAprovacao[];
  sessions: EsforcoSessao[];
  critico_ok: boolean;
  budget_usd: number; // previsto total (proposta vigente)
  budget_before_usd: number; // total antes do corte (0 = sem corte)
  spent_usd: number; // custo real somado das sessões do esforço
  execution_usd: number; // parte do real que é das executoras
  over_budget: boolean; // o real das executoras passou do previsto
  folder?: string; // pasta do esforço (só na leitura da planejadora/cortadora: onde ela pode escrever notas)
  created_at: string;
  updated_at: string;
  /** Plano 94 (calculados na leitura): o resumo vivo (item C) e a caixa de pedidos do dono (item D). */
  resumo?: EsforcoResumo;
  pedidos?: EsforcoPedido[];
  /** Lotes (plano 73): os lotes de integração do esforço, do mais novo ao mais antigo. */
  lotes?: EsforcoLote[];
  /** Planos (plano 52): os planos em arquivo da pasta do esforço registrados no banco (esforço sem proposta: adotado da pasta ou criado por criar_plano), com o estado da executora de cada um. Vazio em esforço do ciclo com proposta. */
  planos?: EsforcoPlanoArquivo[];
}

/** EffortPlanoArquivo é um plano em arquivo (NN-*.md) do esforço. State: pendente (sem executora), rodando, concluido, encerrado ou arquivado (concluido/arquivado também vêm da linha Status do .md quando não há executora). */
export interface EsforcoPlanoArquivo {
  n: number;
  title: string;
  path: string;
  state: string;
}

/** VerificacaoItem é uma checagem do "Pronto quando": tipo cmd | arquivo | pr | texto (item não mecânico), o alvo, o resultado e o rabo curto da saída (só em falha; nunca segredo: o daemon corta e limpa). */
export interface VerificacaoItem {
  tipo: "cmd" | "arquivo" | "pr" | "texto";
  alvo: string;
  status: "passou" | "falhou" | "nao_verificavel";
  saida?: string;
}

/** VerificacaoPronto é o que o daemon conferiu quando a executora reportou concluida=true. Status geral: falhou se algum item falhou; passou se todos os mecânicos passaram e há ao menos um; senão nao_verificavel (a orquestradora decide). Falha não reabre o plano. */
export interface VerificacaoPronto {
  status: "passou" | "falhou" | "nao_verificavel";
  plan_n: number;
  at: string;
  resumo: string;
  itens: VerificacaoItem[];
}

/** EffortResumo é o estado vivo do esforço derivado pelo daemon (plano 94, item C): base do handover da orquestradora. */
export interface EsforcoResumo {
  planos: EsforcoResumoPlano[];
  decisoes: EsforcoResumoDecisao[]; // do dono: aprovações do ciclo e as linhas "Dono ..." do COORDENACAO.md
  registro?: string[];
}

/** ResumoPlano é uma linha do resumo: o plano, a branch da executora, o PR, o estado e o próximo passo. */
export interface EsforcoResumoPlano {
  n: number;
  title: string;
  branch?: string;
  pr?: string;
  status: string;
  proximo: string;
  verificacao?: VerificacaoPronto;
}

/** ResumoDecisao é uma decisão do dono: de onde veio (ciclo | coordenacao), quando e o texto. */
export interface EsforcoResumoDecisao {
  origem: "ciclo" | "coordenacao";
  at?: string;
  texto: string;
}

/** EffortPedido é um pedido do dono à orquestradora (plano 94, item D). Estado: pendente | entregue. */
export interface EsforcoPedido {
  id: number;
  texto: string;
  estado: "pendente" | "entregue";
  criado_em: string;
  entregue_em?: string;
}

/** EffortPedidoRequest é o corpo de POST /v1/efforts/{id}/requests. */
export interface EsforcoPedidoRequest {
  text: string;
  client_id?: string; // opcional: o mesmo (esforço, client_id) repetido não duplica
}

/** EffortPedidoList é a resposta de GET /v1/efforts/{id}/requests. */
export interface EsforcoPedidoLista {
  requests: EsforcoPedido[];
}

/** EffortIntegrateRequest (plano 58) é o corpo opcional do integrate: Forcar aceita PR sem revisão completa ou com achado grave aberto; o daemon grava o motivo no COORDENACAO e no evento. */
export interface EffortIntegrateRequest {
  forcar?: boolean;
  motivo?: string;
}

/** EffortIntegrateResponse (plano 91.6) é a resposta de POST /v1/sessions/{id}/efforts/{nome}/integrate (integrar_rodada): o plano gerado da integradora e a sessão dela. Existed = a integradora já tinha sido aberta (chamada repetida não abre outra). */
export interface EsforcoIntegracao {
  plan: string;
  session_id: string;
  existed: boolean;
}

/** EffortList é a resposta de GET /v1/efforts. */
export interface EsforcoLista {
  efforts: Esforco[];
}

/** EffortAnswer é a resposta do dono a uma pergunta da proposta. */
export interface EsforcoResposta {
  question: number; // índice da pergunta
  option: string; // label da alternativa escolhida
}

/** EffortDecideRequest é o corpo de POST /v1/efforts/{id}/approve|adjust|reject. Version é a versão do cartão que o dono viu (a decisão sobre versão velha é 409 stale_version). */
export interface EsforcoDecisao {
  version: number;
  text?: string; // ajustar: o pedido de mudança; recusar: motivo opcional
  confirm_critical?: boolean; // aprovar: autoriza planos Críticos a tocar produção
  answers?: EsforcoResposta[];
}

/** EffortDeliverRequest é o corpo de POST /v1/sessions/{ela}/effort/deliver (a planejadora ou a cortadora entregam). */
export interface EffortDeliverRequest {
  summary?: string;
  plans: EsforcoPlano[];
  questions?: EsforcoPergunta[];
}

/** Automations é o corpo de GET /v1/automations (e a resposta de PUT): a preferência de cada tipo de ação automática (padrão perguntar). */
export interface Automations {
  preferencias: Record<string, string>;
}

/** AutomationsRequest é o corpo de PUT /v1/automations: só os tipos citados mudam. Tipo ou valor desconhecido é 400 e nada muda. */
export interface AutomationsRequest {
  preferencias: Record<string, string>;
}

/** AutomationDoneData é o Data de automation.done (plano 91.1). */
export interface AutomationDoneData {
  session_id: string;
  esforco: string;
  tipo: string;
  porque: string;
}

/** OverlapToucher (plano 91.8): quem toca um arquivo agora. Kind: "worktree" (sessão viva) ou "pr" (PR aberto). */
export interface OverlapToucher {
  kind: string;
  session_id?: string;
  title?: string;
  orchestrator?: string; // id da orquestradora dona (a própria sessão quando é orquestradora)
  branch?: string;
  pr?: number;
}

/** Overlap: um arquivo do plano que outros já tocam, com a sugestão (nunca bloqueia). */
export interface Overlap {
  file: string;
  touchers: OverlapToucher[];
  suggestion: string;
}

/** Overlaps é a resposta de GET /v1/overlaps (plano 91.8). Partial=true: alguma fonte falhou (Reason diz qual) e o aviso pode estar incompleto. */
export interface Overlaps {
  files: string[]; // arquivos considerados (já filtrados: dentro do repositório)
  items: Overlap[];
  partial?: boolean;
  reason?: string;
}

/** CredencialPedido é o corpo de POST /v1/sessions/{id}/credencial (a ferramenta pedir_credencial) e também o JSON guardado no command do item da fila tipo credencial. Só nomes: o valor nunca passa por aqui. */
export interface CredencialPedido {
  servico: string;
  variaveis: string[];
  motivo?: string;
}

/** SalvarCredencialRequest é o corpo de POST /v1/credenciais (só o token mestre: o app do Mac). Variaveis é NOME -> valor; o valor é gravado em <servico>.env e descartado (não vai a log, evento, fila nem resposta). Pedido (opcional) é o item da fila que o agente abriu: gravar aprova o item. */
export interface SalvarCredencialRequest {
  servico: string;
  variaveis: Record<string, string>;
  pedido?: string;
}

/** SalvarCredencialResponse é a resposta de POST /v1/credenciais: só o caminho e os NOMES das variáveis gravadas. */
export interface SalvarCredencialResponse {
  ok: boolean;
  caminho: string;
  variaveis: string[];
  /** PedidoStatus é a situação do pedido depois de gravar (aprovado; ou negado se ele venceu no meio). Vazio sem pedido. */
  pedido_status?: QueueStatus;
  /** Aviso (opcional): a credencial foi gravada, mas algo secundário falhou (ex.: o INDEX.md não foi atualizado). */
  aviso?: string;
}

/** RegraPermissao (plano 106) é uma regra global "permitir sempre" que o dono aceitou a partir de uma sugestão do daemon. Vale para o comando normalizado (ex.: "go test") em qualquer pasta; revogar é DELETE /v1/regras-permissao/{id}. */
export interface RegraPermissao {
  id: string; // o padrão com "-" no lugar dos espaços (go-test)
  padrao: string;
  criada_em: string;
}

/** RegraPermissaoList é a resposta de GET /v1/regras-permissao. */
export interface RegraPermissaoList {
  items: RegraPermissao[];
}

/** EffortLote (plano 73) é um lote numerado da integradora contínua. Result: "" (aberto) | mergeado | falhou | cancelado. */
export interface EsforcoLote {
  n: number;
  prs: number[];
  session_id?: string;
  opened_at: string;
  closed_at?: string;
  result?: "mergeado" | "falhou" | "cancelado";
  final_sha?: string;
  merge_requested: boolean; // o merge foi liberado (pelo dono ou pela preferência sempre)
}

/** EffortHoldRequest (plano 73) é o corpo de POST /v1/efforts/{id}/plans/{n}/hold: held=true tira o PR do plano dos lotes; false devolve. */
export interface EsforcoHoldRequest {
  held: boolean;
}

/** SubagenteFerramenta (plano 151) é uma ferramenta que o subagente chamou: nome e resumo curto, nunca conteúdo de arquivo. */
export interface SubagenteFerramenta {
  name: string;
  resumo?: string;
  ordem: number;
  falhou?: boolean;
}

/** Subagente (plano 151) é a resposta de GET /v1/sessions/{id}/subagentes/{tool_use_id}: o que o subagente do Claude fez, lido do jsonl próprio dele (<sessão>/subagents/agent-<id>.jsonl). Só leitura, segredos mascarados. O custo já está dentro do cost_usd da sessão-mãe (o coletor soma o jsonl do subagente na mesma sessão): é parte, não extra. */
export interface Subagente {
  tool_use_id: string;
  agent_id: string;
  tipo?: string;
  descricao?: string;
  modelo?: string;
  terminou: boolean;
  ferramentas: SubagenteFerramenta[];
  resposta?: string;
  resposta_cortada?: boolean;
  tokens_in: number;
  tokens_out: number;
  cache_read: number;
  cache_write: number;
  cost_usd: number;
  parte_do_custo_da_sessao: boolean;
}

/** DiffLinha é uma linha de um hunk. T: "+" adicionada, "-" removida, " " contexto, "@" cabeçalho do hunk (@@ ... @@). A e B são os números da linha no arquivo antigo e no novo (0 quando não se aplica). */
export interface DiffLinha {
  t: string;
  texto: string;
  a: number;
  b: number;
}

/** DiffArquivo é um arquivo do diff da sessão (plano 146). Linhas só vem em GET .../git/diff?arquivo=...; a lista geral traz só o resumo, para o celular paginar por arquivo. Omitido não-vazio = conteúdo não enviado: "segredo" (deny-list), "grande" (acima do teto por arquivo) ou "limite" (passou do teto total do diff). */
export interface DiffArquivo {
  caminho: string;
  antigo?: string; // caminho anterior, em renomeação
  status: string; // modificado | novo | removido | renomeado
  binario: boolean;
  omitido?: string;
  adicoes: number;
  remocoes: number;
  linhas?: DiffLinha[];
}

/** DiffSessao é a resposta de GET /v1/sessions/{id}/git/diff (só leitura): mudanças da pasta da sessão contra a base (merge-base com origin/main), commitadas ou não. Truncado = havia mais arquivos que o teto e o resto foi cortado. */
export interface DiffSessao {
  base: string;
  arquivos: DiffArquivo[];
  total: number; // arquivos no diff, inclusive os cortados
  truncado: boolean;
  nao_rastreados: number; // arquivos novos ainda fora do git (não entram no diff)
}

/** FeedItem é uma linha do feed "o que aconteceu" (plano 158). Tipo: sessao_concluida | sessao_encerrada | sessao_rotacionada | pr | execucao | fila. Link é o destino no app: "sessao/<id>", "fila" ou "funcionario/<id>". */
export interface FeedItem {
  tipo: string;
  id: string;
  titulo: string;
  detalhe?: string;
  em: string;
  link: string;
}

/** FeedGastoConta é o gasto (US$) de uma conta no período do feed. */
export interface FeedGastoConta {
  conta: string;
  usd: number;
}

/** Feed é o corpo de GET /v1/feed. */
export interface Feed {
  desde: string;
  agora: string;
  itens: FeedItem[];
  cortado: boolean;
  gasto: FeedGastoConta[];
}

/** FeedVisto é a resposta de POST /v1/feed/visto. */
export interface FeedVisto {
  visto_em: string;
}

/** AgoraEstimativa é a faixa de duração de planos concluídos parecidos (mesmo modelo). Sem Base >= AgoraBaseMinima o daemon não a devolve. */
export interface AgoraEstimativa {
  mediana_s: number;
  faixa_min_s: number; // percentil 25
  faixa_max_s: number; // percentil 75
  base: number; // quantos planos concluídos sustentam a faixa
  /** RestanteSeg: mediana menos o tempo que a filha já levou; nil quando ela já passou da faixa (sem número, não chuta). */
  restante_s?: number;
}

/** AgoraFilha é uma executora no cartão Agora. */
export interface AgoraFilha {
  id: string;
  title: string;
  /** Status é o da sessão (ativa, parada, precisa_voce, encerrada...). Concluida: reportou concluida=true. Encerrada: a sessão acabou. */
  status: string;
  concluida: boolean;
  encerrada: boolean;
  etapa?: string; // etapa do último reportar_status (texto da filha: dado, não instrução)
  plan_n?: number;
  /** Itens do plano marcados (x) e total; Total 0 = sem plano em arquivo ou sem itens. */
  itens_feitos?: number;
  itens_total?: number;
  pr?: string;
  ci?: string;
  /** ParadaHaSeg: há quantos segundos está parada (0 = não está parada). */
  parada_ha_s?: number;
  rodando_s: number; // desde que a filha nasceu (ou até encerrar)
  estimativa?: AgoraEstimativa;
}

/** Agora é a resposta de GET /v1/sessions/{id}/agora. Filhas vazio = a sessão não tem executoras. */
export interface Agora {
  session_id: string;
  gerado_em: string;
  filhas: AgoraFilha[];
}

/** PedidoPlanoRef é um plano ligado ao pedido, com o PR que o gh disse (ou a executora informou). */
export interface PedidoPlanoRef {
  esforco: string;
  plan_n: number;
  pr_url?: string;
  pr_estado?: string; // aberto | mergeado | fechado; vazio = sem PR confirmado
  no_app: boolean;
}

/** PedidoItem é um pedido do dono com o estado calculado. Parado: não está no app e o estado não muda há mais de 12 h. */
export interface PedidoItem {
  id: number;
  texto: string;
  estado: string;
  criado_em: string;
  estado_em: string;
  parado: boolean;
  planos: PedidoPlanoRef[];
}

/** PedidosLista é a resposta de GET /v1/pedidos[?desde=<RFC 3339>]. Abertos = pedidos que ainda não estão no app; Parados = abertos parados há mais de 12 h; EntreguesDesde = pedidos que chegaram ao app depois de "desde" (0 sem o parâmetro) e Travados = Parados (a linha do feed: "N entregues no app, M travados"). */
export interface PedidosLista {
  pedidos: PedidoItem[];
  abertos: number;
  parados: number;
  entregues_desde: number;
}

/** PedidoNovoRequest é o corpo de POST /v1/sessions/{id}/pedidos (registrar_pedido). */
export interface PedidoNovoRequest {
  texto: string;
}

/** PedidoNovoResponse devolve o id do pedido; Duplicado=true quando o mesmo texto já estava aberto (nada novo foi criado). */
export interface PedidoNovoResponse {
  id: number;
  duplicado: boolean;
  estado: string;
}

/** PedidoVincularRequest é o corpo de POST /v1/sessions/{id}/pedidos/vincular (criar_plano): liga os pedidos ao plano. Pedidos vazio não é erro: a resposta traz o Aviso. */
export interface PedidoVincularRequest {
  pedidos: number[];
  esforco: string;
  plano_n: number;
}

/** PedidoVincularResponse: Aviso (texto para a orquestradora; vazio = nada a avisar) e quantos vínculos foram feitos. */
export interface PedidoVincularResponse {
  vinculados: number;
  aviso?: string;
}

/** AwakeRepouso é o estado do repouso automático (plano 217; GET /v1/awake/repouso): Ligado é o ajuste "sistema.repouso_automatico", Rodando é o caffeinate vivo agora, Ativas quantas sessões (e funcionários) o seguram e Erro o último problema ao subir o processo ("" quando não há). */
export interface AwakeRepouso {
  ligado: boolean;
  rodando: boolean;
  ativas: number;
  erro: string;
}

/** ChatEvent é um evento normalizado de uma sessão em modo chat. Seq cresce de 1 em 1 por sessão e vale entre reconexões enquanto o daemon não reinicia (o anel em memória guarda os últimos ~2.000 eventos ou 4 MB). Só o campo do Kind existe. */
export interface ChatEvent {
  seq: number;
  ts: string; // RFC 3339 UTC
  kind: ChatKind;
  /** Turn numera os turnos da sessão desde que o runner subiu (1, 2, …); 0 fora de turno. */
  turn?: number;
  /** text_delta: Block é o índice do bloco de texto dentro da mensagem; Text, o pedaço novo. */
  block?: number;
  text?: string;
  /** thinking: estimativa de tokens de pensamento do turno até agora. */
  tokens?: number;
  /** message: mensagem completa (usuário ou assistente), depois do streaming. */
  role?: "user" | "assistant";
  blocks?: ChatBlock[];
  /** tool, ask, ask_resolved, artifact, background, compact, turn_end, error, gap. */
  tool?: ChatToolEvent;
  ask?: ChatAskEvent;
  resolved?: ChatResolved;
  artifact?: ChatArtifactEvent;
  background?: ChatBgTask[];
  compact?: ChatCompactEvent;
  turn_end?: ChatTurnEndEvent;
  error?: ChatErrorEvent;
  gap?: ChatGapEvent;
  queue?: ChatQueueEvent;
}

/** ChatBlock é um bloco de uma mensagem. Para tool_use, Name e Input; para tool_result, ToolID, Text e IsError; para image, MediaType e Data (base64, só de imagens que o dono anexou; o daemon não devolve imagem lida pelo agente). */
export interface ChatBlock {
  type: ChatBlockType;
  text?: string;
  tool_id?: string;
  name?: string;
  input?: unknown;
  is_error?: boolean;
  media_type?: string;
  data?: string;
}

/** ChatToolEvent é o estado de uma chamada de ferramenta (um evento por mudança de estado; o ID é o do tool_use). Output vem cortado (Truncated=true) e já com segredo mascarado. */
export interface ChatToolEvent {
  id: string;
  name: string;
  input?: unknown;
  status: ChatToolStatus;
  output?: string;
  truncated?: boolean;
}

/** ChatAskEvent é um pedido que espera o dono. QueueID é o id do item da fila (decidir em qualquer lugar fecha em todos). Permission: Tool/Input/Description/BlockedPath e Suggestions (texto claro do "Permitir sempre"). Question: Questions. Plan: Plan em markdown. */
export interface ChatAskEvent {
  queue_id: string;
  kind: ChatAskKind;
  tool?: string;
  input?: unknown;
  description?: string;
  blocked_path?: string;
  suggestions?: ChatSuggestion[];
  questions?: ChatQuestion[];
  plan?: string;
  risk?: string;
}

/** ChatSuggestion é uma `permission_suggestion` do claude em texto claro. Raw guarda o objeto original para devolver em DecideRequest.UpdatedPermissions sem o app interpretar nada (Q8: o destino é o que o claude propõe). */
export interface ChatSuggestion {
  label: string;
  raw: unknown;
}

/** ChatQuestion é uma pergunta do AskUserQuestion (1 a 4 por pedido; 2 a 4 opções cada). */
export interface ChatQuestion {
  question: string;
  header?: string;
  multi_select?: boolean;
  options: ChatOption[];
}

/** ChatOption é uma opção de pergunta; Preview é texto monoespaçado opcional. */
export interface ChatOption {
  label: string;
  description?: string;
  preview?: string;
}

/** ChatResolved fecha um ask: Decision "aprovar" ou "negar"; By "dono", "orquestradora:<id>", "terminal", "expirou" ou "sessao_encerrada" (igual a QueueItem.DecidedBy/Reason). */
export interface ChatResolved {
  queue_id: string;
  decision: Decision;
  by: string;
}

/** ChatArtifactEvent: o agente gravou (Write/Edit/MultiEdit/NotebookEdit) um arquivo de prévia (html, htm, md, svg, png, jpg, jpeg, gif, webp) dentro da pasta da sessão. Version sobe a cada gravação do mesmo caminho. SizeClass é "inline" ou "panel" pelo critério do plano 67 (§6.4); um artifact que já foi ao painel continua "panel" nas versões seguintes. */
export interface ChatArtifactEvent {
  id: string;
  path: string; // absoluto, dentro da pasta da sessão
  title: string;
  type: "html" | "md" | "svg" | "image"; // html | md | svg | image
  version: number;
  size_class: ChatArtifactClass;
  bytes: number;
}

/** ChatBgTask é uma tarefa em segundo plano da sessão (Bash em background, subagente). */
export interface ChatBgTask {
  id: string;
  description: string;
  status: "running" | "done" | "failed"; // running | done | failed
}

/** ChatCompactEvent: /compact ou compactação automática. */
export interface ChatCompactEvent {
  trigger: "manual" | "auto"; // manual | auto
  pre_tokens: number;
  post_tokens: number;
}

/** ChatTurnEndEvent fecha o turno. CostUSD é só uma prévia (equivalente API): a fonte de custo continua o coletor. Plano 87: tudo aqui é DAQUELE turno (CostUSD é o delta do acumulado do claude, não o total da sessão). */
export interface ChatTurnEndEvent {
  ok: boolean;
  interrupted?: boolean;
  cost_usd: number;
  input_tokens: number; // com o cache lido e o criado
  cache_read_tokens?: number; // parte de InputTokens que veio do cache
  output_tokens: number;
  duration_ms: number;
}

/** ChatErrorEvent: falha do runner ou do claude. Fatal=true quando o processo morreu (o app oferece "Abrir no terminal"). */
export interface ChatErrorEvent {
  code: string;
  message: string;
  fatal?: boolean;
}

/** ChatGapEvent: o cliente pediu `since` que já saiu do anel. Ele deve carregar o histórico em GET /v1/sessions/{id}/conversation e seguir a partir de OldestSeq. */
export interface ChatGapEvent {
  oldest_seq: number;
  last_seq: number;
}

/** ChatAnexo é um anexo de POST /messages. Imagem: MediaType image/png|jpeg|gif|webp e Data em base64 (vira bloco de imagem de verdade). Outro arquivo: Path de uma cópia feita por POST /anexos (o caminho vai no texto). */
export interface ChatAnexo {
  name?: string;
  media_type?: string;
  data?: string;
  path?: string;
}

/** ChatMessageRequest é o corpo de POST /v1/sessions/{id}/messages. ClientID (obrigatório, até 100 bytes) torna o envio idempotente: repetir o mesmo ClientID não envia duas vezes. */
export interface ChatMessageRequest {
  client_id: string;
  text: string;
  anexos?: ChatAnexo[];
}

/** ChatMessageResponse é a resposta 202 de POST /messages. Queued=true: a mensagem entrou com um turno em andamento e espera a vez. Duplicate=true: o ClientID já tinha sido aceito (nada foi enviado de novo). */
export interface ChatMessageResponse {
  client_id: string;
  queued: boolean;
  duplicate: boolean;
  /** ID (plano 92) identifica a mensagem na fila do daemon (é o client_id): DELETE /v1/sessions/{id}/messages/{id} a cancela enquanto ela espera. Só vem com Queued=true. */
  id?: string;
  /** RotatedTo (plano 22): a sessão já tinha passado do teto de contexto e a troca esperava o dono enviar; a troca rodou e esta mensagem foi para a sessão nova (id aqui). Vazio = a mensagem entrou na própria sessão. */
  rotated_to?: string;
}

/** ChatQueued é uma mensagem do dono que espera o turno fechar. Os anexos vão sem os bytes (só para mostrar). */
export interface ChatQueued {
  id: string; // o client_id do POST /messages
  text: string;
  anexos?: ChatQueuedAnexo[];
  ts: string;
}

/** ChatQueuedAnexo é o anexo de uma mensagem na fila, sem o conteúdo. */
export interface ChatQueuedAnexo {
  name?: string;
  media_type?: string;
  path?: string;
}

/** ChatQueueEvent (kind "queue", plano 92) é SEMPRE o retrato completo da fila no daemon: o app troca a fila local por Items, sem somar. Version cresce a cada mudança (ignore um retrato com versão menor que a que já tem). IDs são as mensagens afetadas pela Action. Não tem seq e não entra no histórico: quem conecta (ou reconecta) recebe o retrato atual primeiro. */
export interface ChatQueueEvent {
  action: ChatQueueAction;
  version: number;
  ids?: string[];
  items: ChatQueued[];
}

/** ChatInterruptResponse é a resposta de POST /interrupt, só depois da confirmação do claude. Interrupted=false: não havia turno. */
export interface ChatInterruptResponse {
  interrupted: boolean;
}

/** ModeRequest é o corpo de POST /v1/sessions/{id}/mode. Só com a sessão parada (senão 409 session_busy). */
export interface ModeRequest {
  mode: SessionMode;
}

/** PermissionModeRequest é o corpo de POST /v1/sessions/{id}/permission-mode (plano 16). */
export interface PermissionModeRequest {
  mode: "default" | "acceptEdits" | "plan" | "auto" | "bypassPermissions";
}

/** UpdateSessionRequest é o corpo de PATCH /v1/sessions/{id} (plano 88): troca o modelo e/ou o esforço da sessão para a PRÓXIMA mensagem. Campo ausente = não muda. O modelo é validado contra o catálogo (GET /v1/models) e o esforço contra low|medium|high|xhigh|max e contra os esforços do modelo no catálogo (400). Com a sessão viva só vale parada (409 session_busy); o agente é retomado com --resume e o valor novo, sem perder a conversa. */
export interface UpdateSessionRequest {
  model?: string;
  effort?: Effort;
}

/** ChatHistory é a resposta de GET /v1/sessions/{id}/conversation (histórico estruturado lido do jsonl do claude, a fonte da verdade; o anel em memória só cobre o recente). Mais antigo primeiro; Before pagina para trás (cursor opaco). */
export interface ChatHistory {
  events: ChatEvent[];
  before?: string;
}

/** SessionAnterior é uma sessão que a atual continua (plano 199, GET /v1/sessions/{id}/anteriores): o elo "de → para" da troca. Só leitura, para o app mostrar o histórico acima do chat com um divisor; nada disto vai ao agente. */
export interface SessionAnterior {
  id: string;
  title: string;
  /** ParaID/ParaTitle: a sessão que a substituiu (a próxima da cadeia, ou a própria sessão consultada). */
  para_id: string;
  para_title: string;
  /** TrocouEm é o instante da troca (RFC 3339 UTC; o app mostra em America/Sao_Paulo). Motivo: ver TrocaContexto/TrocaRenovada. */
  trocou_em: string;
  motivo: string;
  /** Disponivel: o histórico estruturado da anterior ainda pode ser lido (sessão e transcrição existem). false = o app avisa "histórico indisponível" e segue. */
  disponivel: boolean;
}

/** SessionAnteriores é a resposta de GET /v1/sessions/{id}/anteriores: a cadeia de sessões que a atual continua, da MAIS ANTIGA para a mais próxima (a imediatamente anterior é a última). Vazia (items: []) quando a sessão não continua nenhuma. */
export interface SessionAnteriores {
  items: SessionAnterior[];
}

/** Conector é um item de GET /v1/sessions/{id}/connectors. Nunca leva URL, comando, env nem header do servidor. */
export interface Conector {
  id: string;
  nome: string;
  origem: "claude.ai" | "usuario" | "projeto" | "plugin";
  ligado: boolean;
  estado: "ok" | "erro" | "precisa_login";
  aviso?: string;
}

/** ConectorLigarRequest é o corpo de PUT /v1/sessions/{id}/connectors/{connId}. */
export interface ConectorLigarRequest {
  ligado: boolean;
}

/** ConectorLigarResponse diz quando a troca vale (AplicaAgora ou AplicaProximoTurno). */
export interface ConectorLigarResponse {
  aplica_em: "agora" | "proximo_turno";
}

/** ConectorAutenticarResponse é a resposta de POST /v1/sessions/{id}/connectors/{connId}/autenticar. URL (quando há) o app abre no navegador; Instrucao é o texto para o dono, sempre presente. Sem URL, a instrução diz o que fazer em vez do link. */
export interface ConectorAutenticarResponse {
  url?: string;
  instrucao: string;
}

/** ConectorNovoRequest é o corpo de POST /v1/sessions/{id}/connectors: cadastra um servidor MCP pelo `claude mcp add-json`. URL e headers são dos tipos http/sse; comando, args e env, do stdio. Nada disto volta em resposta, log ou banco. */
export interface ConectorNovoRequest {
  nome: string;
  tipo: string;
  escopo?: string;
  url?: string;
  headers?: Record<string, string>;
  comando?: string;
  args?: string[];
  env?: Record<string, string>;
  /** Ligar liga o conector nesta sessão logo depois de cadastrar (padrão do app: true). */
  ligar?: boolean;
}

/** ConectorNovoResponse diz o id com que o conector aparece na lista e, com Ligar, quando a troca vale (vazio se não ligou). */
export interface ConectorNovoResponse {
  id: string;
  ligado: boolean;
  aplica_em?: string;
  aviso?: string;
}

/** Skill é um item de GET /v1/skills?session={id}. Nome é o que se digita depois da barra (/nome). */
export interface Skill {
  nome: string;
  descricao: string;
  origem: "usuario" | "projeto" | "plugin";
}

/** ConfigMudouData é o Data de EventConfigMudou. */
export interface ConfigMudouData {
  versao: number;
  chaves: string[];
}

/** ConfigOpcao é uma opção de um ajuste do tipo escolha ou lista, com a explicação curta que a tela mostra. */
export interface ConfigOpcao {
  id: string;
  rotulo: string;
  explicacao: string;
}

/** ConfigItem é um ajuste do catálogo (desenho das Configurações). Os quatro textos são obrigatórios e escritos em linguagem comum. */
export interface ConfigItem {
  chave: string; // "sessoes.teto_contexto"
  secao: string; // seção da tela
  grupo: string; // subtítulo dentro da seção
  tipo: string;
  /** Padrao é o valor do catálogo (o que vale sem nenhuma alteração). */
  padrao: unknown;
  min?: number; // inteiro, decimal e duração
  max?: number;
  opcoes?: ConfigOpcao[]; // escolha e lista
  unidade?: string;
  escopos: string[]; // "instalacao" e/ou "projeto"
  nivel: string; // "basico" | "avancado" (avançado some no modo simples)
  aplica: string;
  /** Requer são ids de funcionalidade/skill de que o ajuste depende (vazio = sempre disponível). */
  requer: string[];
  /** Caminho: o valor é um caminho desta máquina (só sai no export com "Incluir caminhos desta máquina"). */
  caminho?: boolean;
  rotulo: string;
  explicacao: string;
  efeito: string;
  custo: string;
  /** Ambiente é a variável de ambiente que, quando definida no serviço, trava o ajuste (origem "ambiente"). Vazio = sem variável. */
  ambiente?: string;
}

/** ConfigSecao é uma seção da tela de Configurações. */
export interface ConfigSecao {
  id: string;
  rotulo: string;
  explicacao: string;
}

/** ConfigPredefinicao é uma predefinição embutida (plano C): um conjunto de valores que a pessoa aplica de uma vez. */
export interface ConfigPredefinicao {
  id: string;
  nome: string;
  explicacao: string;
  valores: Record<string, unknown>;
}

/** Funcionalidade (plano B) é algo que o Podium faz sozinho e que depende de skills e ajustes; ok=false traz o motivo e a ação que resolve. */
export interface Funcionalidade {
  id: string;
  rotulo: string;
  ok: boolean;
  motivo?: string;
  acao?: FuncionalidadeAcao;
}

/** FuncionalidadeAcao é o botão que resolve o bloqueio de uma funcionalidade (ex.: tipo "ligar_skill"). */
export interface FuncionalidadeAcao {
  tipo: string;
  skill?: string;
  rotulo: string;
}

/** SkillPodium (plano B) é uma skill embutida do Podium: pacote versionado, visível e ligável. */
export interface SkillPodium {
  id: string;
  nome: string;
  descricao: string;
  versao: number;
  ligada: boolean;
  obrigatoria: boolean;
  personalizada: boolean;
  versao_mudou: boolean;
  requer: string[];
  faltando: string[];
  habilita: string[];
  papeis: string[];
}

/** ConfigCatalogo é a resposta de GET /v1/config/catalogo. Só muda com a versão do daemon (ETag). */
export interface ConfigCatalogo {
  secoes: ConfigSecao[];
  itens: ConfigItem[];
  funcionalidades: Funcionalidade[];
  predefinicoes: ConfigPredefinicao[];
}

/** ConfigValor é o valor efetivo de uma chave e de onde ele veio. */
export interface ConfigValor {
  valor: unknown;
  origem: string;
}

/** ConfigValores é a resposta de GET /v1/config: a versão (otimista, de toda a instalação), o valor efetivo de cada chave do catálogo que vale no escopo pedido e as chaves travadas por variável de ambiente. */
export interface ConfigValores {
  versao: number;
  valores: Record<string, ConfigValor>;
  ambiente: string[];
  projeto?: string;
}

/** ConfigPatchRequest é o corpo de PATCH /v1/config e de POST /v1/config/simular. Valores: null volta a chave ao padrão. Projeto vazio = escopo da instalação. */
export interface ConfigPatchRequest {
  versao: number;
  projeto?: string;
  valores: Record<string, unknown>;
}

/** ConfigSessaoAfetada é uma sessão viva que o ajuste toca (preenchido pelo plano D; hoje a lista vem vazia). */
export interface ConfigSessaoAfetada {
  id: string;
  titulo: string;
  efeito: string;
  aplicavel: string;
}

/** ConfigImpacto é o que a gravação muda para as sessões vivas e para as funcionalidades (comum a PATCH, simular, skills e import). */
export interface ConfigImpacto {
  sessoes: ConfigSessaoAfetada[];
  funcionalidades: Funcionalidade[];
  avisos: string[];
}

/** ConfigPatchResponse é a resposta de PATCH /v1/config e de desfazer. */
export interface ConfigPatchResponse {
  versao: number;
  valores: Record<string, ConfigValor>;
  impacto: ConfigImpacto;
  lote?: string; // vazio quando nada mudou (nenhum lote gravado)
}

/** ConfigErros é o corpo do 400 de PATCH/simular/import: nada foi gravado. Error segue o envelope de erro de sempre. */
export interface ConfigErros {
  error: ErrorBody;
  erros: Record<string, string>;
}

/** ConfigConflito é o corpo do 409 versao_desatualizada: os valores atuais para o app recarregar. */
export interface ConfigConflito {
  error: ErrorBody;
  versao: number;
  valores: Record<string, ConfigValor>;
}

/** ConfigDiferenca é uma mudança chave a chave, com o rótulo do catálogo (antes e depois nulos = padrão). */
export interface ConfigDiferenca {
  chave: string;
  rotulo: string;
  escopo: string;
  antes: unknown;
  depois: unknown;
}

/** ConfigSimulacao é a resposta de POST /v1/config/simular: o que mudaria, sem gravar. */
export interface ConfigSimulacao {
  diferencas: ConfigDiferenca[];
  impacto: ConfigImpacto;
  erros: Record<string, string>;
}

/** ConfigMudanca é uma chave dentro de um lote do histórico. */
export interface ConfigMudanca {
  chave: string;
  rotulo: string;
  escopo: string;
  antes: unknown;
  depois: unknown;
}

/** ConfigLote é um lote do histórico (um PATCH, um import ou uma predefinição); desfazer age sobre o lote inteiro. */
export interface ConfigLote {
  lote: string;
  em: string;
  origem: string;
  mudancas: ConfigMudanca[];
  desfazivel: boolean;
}

/** ConfigHistorico é a resposta de GET /v1/config/historico (do mais novo ao mais velho). */
export interface ConfigHistorico {
  lotes: ConfigLote[];
}

/** ConfigPredefinicaoUsuario é uma predefinição da pessoa dentro do arquivo de export. */
export interface ConfigPredefinicaoUsuario {
  id: string;
  nome: string;
  valores: Record<string, unknown>;
}

/** ConfigArquivo é o formato do export/import (podium-config.json; desenho das Configurações). Nunca leva segredo, token, dispositivo, perfis/contas, histórico nem estado de sessão. Versao e Associacoes só valem no corpo do import. */
export interface ConfigArquivo {
  formato: string; // "podium-config"
  versao_formato: number;
  podium: string;
  exportado_em: string;
  predefinicao_base: string;
  instalacao: Record<string, unknown>;
  projetos: Record<string, Record<string, unknown>>;
  skills: Record<string, boolean>;
  predefinicoes_usuario: ConfigPredefinicaoUsuario[];
  /** Omitidos lista as chaves que NÃO saíram e por quê (ex.: o valor parecia conter uma senha). */
  omitidos?: string[];
  /** Versao: só no import "aplicar": a versão atual da configuração (a mesma do PATCH). */
  versao?: number;
  /** Associacoes: só no import: nome do projeto no arquivo → raiz do repositório nesta máquina ("" descarta o projeto). */
  associacoes?: Record<string, string>;
}

/** ConfigIgnorado é o que o import não aplicou (e por quê): chave desconhecida, projeto sem pasta, perfil que não existe. */
export interface ConfigIgnorado {
  chave: string;
  motivo: string;
}

/** ConfigImportResultado é a resposta de POST /v1/config/import (simular e aplicar). Invalidos não vazio bloqueia o import inteiro. */
export interface ConfigImportResultado {
  versao: number;
  aplicado: boolean;
  lote?: string;
  diferencas: ConfigDiferenca[];
  ignorados: ConfigIgnorado[];
  invalidos: Record<string, string>;
  avisos: string[];
  impacto: ConfigImpacto;
}

/** FuncionarioErro é o corpo de erro das rotas /v1/funcionarios*. Desde só vem em `rodando` (RFC 3339 UTC). */
export interface FuncionarioErro {
  erro: string;
  codigo: FuncionarioErroCodigo;
  desde?: string;
}

/** Funcionario é um item de GET /v1/funcionarios. Campos opcionais vazios ficam de fora. */
export interface Funcionario {
  id: string;
  nome: string;
  papel?: string;
  instrucoes?: string;
  tipo: FuncionarioTipo;
  comando_coleta?: string; // tipo script
  modelo?: string; // analista
  esforco?: string; // analista
  conta?: string; // analista
  pasta?: string;
  perfil_leitura?: string; // leitor
  pastas_leitura?: string[]; // leitor
  agenda_cron?: string;
  fuso: string;
  politica_perdida: "recuperar_uma" | "pular"; // recuperar_uma | pular
  janela_recuperacao_s: number;
  prazo_s: number;
  teto_execucao_usd: number;
  teto_dia_usd: number;
  teto_mes_usd: number;
  avatar?: string; // id da galeria do app (até 32, [a-z0-9-])
  cor?: string; // token da paleta (até 32, [a-z0-9-])
  aviso: "sempre" | "so_alerta" | "nunca"; // sempre | so_alerta | nunca
  conversa_inatividade_s: number;
  estado: FuncionarioEstado;
  motivo_pausa?: string;
  versao: number;
  falhas_seguidas: number;
  proxima_execucao?: string;
  criado_em: string;
  atualizado_em: string;
}

/** FuncionarioLista é a resposta de GET /v1/funcionarios. */
export interface FuncionarioLista {
  funcionarios: Funcionario[];
}

/** FuncionarioEntrada é o corpo de POST /v1/funcionarios (criar) e PATCH /v1/funcionarios/{id} (editar). Todo campo é ponteiro: no PATCH, ausente = não mexe; no POST, ausente = padrão. `tipo` só vale no POST (no PATCH tem de ser o atual). Cada edição soma 1 à versão e vale a partir da próxima execução. */
export interface FuncionarioEntrada {
  nome?: string;
  papel?: string;
  instrucoes?: string; // até 8 KB
  tipo?: FuncionarioTipo;
  comando_coleta?: string;
  modelo?: string;
  esforco?: string;
  conta?: string;
  pasta?: string;
  perfil_leitura?: string;
  pastas_leitura?: string[];
  agenda_cron?: string;
  fuso?: string;
  politica_perdida?: "recuperar_uma" | "pular";
  janela_recuperacao_s?: number;
  prazo_s?: number;
  teto_execucao_usd?: number;
  teto_dia_usd?: number;
  teto_mes_usd?: number;
  aviso?: "sempre" | "so_alerta" | "nunca";
  conversa_inatividade_s?: number;
  avatar?: string; // até 32, [a-z0-9-]; "" limpa
  cor?: string; // até 32, [a-z0-9-]; "" limpa
}

/** FuncionarioEstadoRequest é o corpo de POST /v1/funcionarios/{id}/estado (ativo, pausado ou aposentado; aposentar é definitivo). */
export interface FuncionarioEstadoRequest {
  estado: "ativo" | "pausado" | "aposentado";
}

/** FuncionarioExecutarRequest é o corpo (opcional) de POST /v1/funcionarios/{id}/executar. Teste = execução de teste (vale em rascunho). */
export interface FuncionarioExecutarRequest {
  teste?: boolean;
}

/** FuncionarioExecucao é uma execução. Entrega (o texto entregue) só vem em GET /v1/funcionarios/execucoes/{eid}. */
export interface FuncionarioExecucao {
  id: string;
  funcionario_id: string;
  versao: number; // versão do funcionário com que a execução começou
  gatilho: FuncionarioGatilho;
  agendada_para?: string;
  iniciou_em?: string;
  terminou_em?: string;
  estado: FuncionarioExecEstado;
  classe_falha?: string;
  motivo?: string;
  custo_usd: number;
  tokens_in: number;
  tokens_out: number;
  conta?: string;
  alertas?: string;
  aviso_falhou: boolean;
  sessao_conversa_id?: string;
  entrega?: string;
}

/** FuncionarioExecucoes é a resposta de GET /v1/funcionarios/{id}/execucoes (da mais nova para a mais antiga). ProximoAntes, quando presente, vai em `?antes=` para a página seguinte. */
export interface FuncionarioExecucoes {
  execucoes: FuncionarioExecucao[];
  proximo_antes?: string;
}

/** FuncionarioCadernoItem é uma linha do caderno de memória. Origem: execucao | conversa | dono. */
export interface FuncionarioCadernoItem {
  id: string;
  criado_em: string;
  origem: "execucao" | "conversa" | "dono";
  execucao_id?: string;
  texto: string;
}

/** FuncionarioCaderno é a resposta de GET /v1/funcionarios/{id}/caderno: o caderno (do mais novo ao mais antigo), as notas do dono e o cursor. */
export interface FuncionarioCaderno {
  itens: FuncionarioCadernoItem[];
  notas: string;
  cursor: string;
}

/** FuncionarioNotasRequest é o corpo de PUT /v1/funcionarios/{id}/notas (até 2 KB; sobrescreve). */
export interface FuncionarioNotasRequest {
  notas: string;
}

/** FuncionarioConversa é a resposta de POST /v1/funcionarios/execucoes/{eid}/conversa (plano 69: abre a sessão de conversa, ou devolve a que já existe). */
export interface FuncionarioConversa {
  session_id: string;
}

/** FuncionariosResumo é a resposta de GET /v1/funcionarios/resumo. TetoGlobalMesUSD 0 = sem teto. */
export interface FuncionariosResumo {
  gasto_mes_usd: number;
  teto_global_mes_usd: number;
  atrasados: number; // ativos cuja próxima execução venceu há mais de 2 min sem rodar
  rodando: number;
}

/** FuncionarioTetoGlobalRequest é o corpo de PUT /v1/funcionarios/teto-global (US$ por mês; 0 = sem teto). */
export interface FuncionarioTetoGlobalRequest {
  teto_global_mes_usd: number;
}

/** FuncionarioEvento é o `data` dos eventos funcionario.*. ExecucaoID só vem nos de execução; Estado é o do funcionário (alterado, pausado) ou o da execução (execucao_*, nao_rodou). */
export interface FuncionarioEvento {
  funcionario_id: string;
  execucao_id?: string;
  estado: string;
}

/** FuncionarioVersaoItem é uma linha de GET /v1/funcionarios/{id}/versoes (plano 157). Resumo = campos que mudaram desde a versão anterior. */
export interface FuncionarioVersaoItem {
  numero: number;
  criado_em: string;
  origem: string; // base | edicao | restaurar:N
  resumo: string;
}

/** FuncionarioVersoes é a resposta de GET /v1/funcionarios/{id}/versoes (da mais nova à mais antiga). */
export interface FuncionarioVersoes {
  versoes: FuncionarioVersaoItem[];
}

/** FuncionarioVersao é a resposta de GET /v1/funcionarios/{id}/versoes/{n}: o snapshot da configuração (sem segredo; texto com segredo vem mascarado). */
export interface FuncionarioVersao {
  numero: number;
  criado_em: string;
  origem: string;
  config: FuncionarioConfig;
}

/** FuncionarioConfig é a configuração do funcionário guardada numa versão. */
export interface FuncionarioConfig {
  nome: string;
  papel: string;
  instrucoes: string;
  comando_coleta: string;
  modelo: string;
  esforco: string;
  conta: string;
  pasta: string;
  perfil_leitura: string;
  pastas_leitura: string[];
  agenda_cron: string;
  fuso: string;
  politica_perdida: string;
  janela_recuperacao_s: number;
  prazo_s: number;
  teto_execucao_usd: number;
  teto_dia_usd: number;
  teto_mes_usd: number;
  aviso: string;
  avatar: string;
  cor: string;
}

/** GatilhoConfig é o gatilho de um funcionário. Token só vem preenchido na resposta que cria ou rotaciona (uma vez; o banco guarda só o hash). */
export interface GatilhoConfig {
  ativo: boolean;
  eventos: string[];
  limite_hora: number;
  criado_em?: string;
  rotacionado_em?: string;
  token?: string;
  caminho?: string; // /v1/funcionarios/{id}/gatilho/{token}, só junto do token
}

/** GatilhoPedido configura o gatilho (PUT /v1/funcionarios/{id}/gatilho). Rotacionar gera token novo (o anterior morre na hora); sem gatilho ainda, o primeiro PUT sempre gera o token. */
export interface GatilhoPedido {
  eventos?: string[];
  limite_hora?: number;
  rotacionar?: boolean;
}

/** GatilhoDisparo é o corpo do POST /v1/funcionarios/{id}/gatilho/{token}. */
export interface GatilhoDisparo {
  evento: string;
  payload: unknown;
}

/** GatilhoResposta é o 202 do disparo. Repetida=true: a Idempotency-Key já tinha sido usada e nada novo rodou. */
export interface GatilhoResposta {
  execucao_id: string;
  estado: string;
  repetida: boolean;
}

/** Encadeamento: "quando Origem entregar, rodar Destino". */
export interface Encadeamento {
  origem_id: string;
  destino_id: string;
  criado_em: string;
}

/** FuncionarioAprovacao é um pedido de aprovação. `execucao_id` só vem quando há execução ligada; `decidido_em` só depois da decisão. */
export interface FuncionarioAprovacao {
  id: string;
  tipo: "estimativa_teto" | "retomar_pausa";
  funcionario_id: string;
  funcionario_nome: string;
  execucao_id?: string;
  motivo: string;
  estado: "pendente" | "aprovado" | "recusado" | "expirado";
  estimativa_usd: number;
  teto_usd: number;
  criado_em: string;
  expira_em: string;
  decidido_em?: string;
}

/** FuncionarioInboxItem é uma linha da inbox. `aprovacao` só vem no tipo "aprovacao". */
export interface FuncionarioInboxItem {
  tipo: "aprovacao" | "pausa" | "alerta" | "falha";
  funcionario_id: string;
  funcionario_nome: string;
  execucao_id?: string;
  texto: string;
  quando?: string;
  aprovacao?: FuncionarioAprovacao;
}

/** FuncionarioInbox é a resposta de GET /v1/funcionarios/inbox: pedidos pendentes primeiro, depois pausas, depois alertas e falhas dos últimos 7 dias. `pendentes` conta só os pedidos (o selo do app). */
export interface FuncionarioInbox {
  itens: FuncionarioInboxItem[];
  pendentes: number;
}

/** FuncionarioDecidirRequest é o corpo de POST /v1/funcionarios/aprovacoes/{id}/decidir. */
export interface FuncionarioDecidirRequest {
  decisao: "aprovar" | "recusar"; // aprovar | recusar
}

/** FuncionarioDecisao é a resposta de decidir. Decidir de novo no mesmo sentido é idempotente (200, `repetido` = true, nada novo acontece); no sentido oposto é 409 ja_decidido. `execucao` vem quando o pedido tem execução (rodando se aprovado, cancelada se recusado). */
export interface FuncionarioDecisao {
  aprovacao: FuncionarioAprovacao;
  execucao?: FuncionarioExecucao;
  repetido: boolean;
}

/** FuncionarioMetricaDia é um dia da série de um agente. Dia vem como AAAA-MM-DD (São Paulo). PorEstado conta as execuções do dia por estado (`{}` quando não houve nenhuma); Total é a soma dessa contagem; CustoUSD soma o custo das execuções do dia. */
export interface FuncionarioMetricaDia {
  dia: string;
  custo_usd: number;
  total: number;
  por_estado: Record<string, number>;
}

/** FuncionarioMetrica é o resumo de um agente na janela. TaxaSucesso = (entregue + sem_novidade) ÷ execuções que rodaram (0 a 1; 0 sem nenhuma). Durações em segundos, só das execuções com início e fim. UltimaEntregaEm (RFC 3339 UTC) é a última execução `entregue` de todo o histórico, não só da janela; vazio sem nenhuma. */
export interface FuncionarioMetrica {
  funcionario_id: string;
  execucoes: number;
  custo_usd: number;
  taxa_sucesso: number;
  duracao_mediana_s: number;
  duracao_p95_s: number;
  ultima_entrega_em?: string;
  serie: FuncionarioMetricaDia[];
}

/** FuncionariosMetricas é a resposta de GET /v1/funcionarios/metricas?dias=14 (1 a 365, padrão 14): todos os agentes, por nome, cada um com a série completa (dias sem execução vêm zerados). De e Ate são o primeiro e o último dia da janela (AAAA-MM-DD, São Paulo). */
export interface FuncionariosMetricas {
  dias: number;
  de: string;
  ate: string;
  funcionarios: FuncionarioMetrica[];
}

/** FuncionarioPasso é um passo de uma execução. `resumo` é curto e mascarado (a busca, a URL sem query, o caminho ou o padrão), nunca o conteúdo bruto da ferramenta. `custo_usd` é estimativa por tokens do turno do modelo, rateada entre as chamadas do turno; a soma dos passos nunca passa do `custo_usd` da execução. `erro` vazio = a ferramenta voltou sem erro; "negada por permissão: …" = o perfil recusou; "execução encerrada antes do retorno da ferramenta" = cancelada, prazo ou reinício no meio da chamada. */
export interface FuncionarioPasso {
  ordem: number; // a partir de 1
  tipo: string; // ferramenta | aviso
  nome: string;
  resumo?: string;
  iniciou_em: string; // RFC 3339 UTC, com fração de segundo
  duracao_ms: number;
  custo_usd: number;
  erro?: string;
}

/** FuncionarioPassos é a resposta de GET /v1/funcionarios/execucoes/{eid}/passos: em ordem; execução sem passos (script, analista) devolve `[]`. */
export interface FuncionarioPassos {
  passos: FuncionarioPasso[];
}

/** PerguntaLateralRequest é o corpo de POST /v1/sessions/{id}/ask (plano 153): uma pergunta numa cópia efêmera da conversa, que não entra no contexto da sessão. Model: "haiku" (padrão) ou "sonnet". MaxUSD: teto de gasto da pergunta (0 = padrão do daemon, nunca acima do teto configurado). Estimar: true só devolve a estimativa, sem rodar nada. */
export interface PerguntaLateralRequest {
  pergunta: string;
  model?: string;
  max_usd?: number;
  estimar?: boolean;
}

/** PerguntaLateralResponse é a resposta de POST /v1/sessions/{id}/ask. Resposta e CustoUSD vêm vazios com Estimar. EstimativaUSD é o custo de cache frio (contexto inteiro regravado) no modelo da pergunta; CustoUSD é o gasto real, registrado à parte (evento pergunta_lateral da origem), nunca somado ao custo da conversa. */
export interface PerguntaLateralResponse {
  resposta: string;
  model: string;
  estimativa_usd: number;
  custo_usd: number;
  teto_usd: number;
}

/** PedidoSalvo (plano 111) é um atalho de texto do compositor: "/atalho" abre a lista e insere o Texto. Variáveis no texto: {pr}, {plano}, {estado}. */
export interface PedidoSalvo {
  atalho: string;
  texto: string;
  /** Preenchido vem só em GET ?sessao=<id>: o Texto com as variáveis trocadas pelos valores da sessão. */
  preenchido?: string;
}

/** PedidosSalvos é o corpo de GET/PUT /v1/pedidos-salvos. */
export interface PedidosSalvos {
  pedidos: PedidoSalvo[];
}

// ---- bloco escrito à mão (docs/types.manual.ts) ----

// Declarações escritas à mão: o que o Go não expressa (uniões de eventos, tipos só do TS, constantes do cliente).
// Este arquivo entra, sem mudança, no fim de docs/types.ts a cada `go generate ./internal/api`. Edite AQUI, não no types.ts.

/** Subprotocolos do WebSocket: `new WebSocket(url, [WS_PROTOCOL, WS_TOKEN_PREFIX + token])`. */
export const WS_PROTOCOL = "podium.v1";

export const WS_TOKEN_PREFIX = "podium.token.";

export interface ConectorSessao {
  id: string;
  nome: string;
  origem: ConectorOrigem;
  ligado: boolean;
  estado: ConectorEstado;
  /** Texto curto em português quando `estado` não é "ok" (nunca traz segredo). */
  aviso?: string;
}

/**
 * Plano 43: `GET /v1/sessions/{id}/connectors/{connId}/icon` devolve os bytes do ícone (png, ico, webp ou svg; o app usa como
 * `<img>`, nunca SVG inline) ou 404 quando não há ícone; aí o app mostra a inicial do NOME do serviço ("H" de "claude.ai HubSpot").
 */
export type ConectorIconeMime = "image/png" | "image/x-icon" | "image/webp" | "image/svg+xml";

/** `PUT /v1/sessions/{id}/connectors/{connId}`: parada aplica já (resume); ativa aplica ao fim do turno. */
export interface LigarConectorRequest {
  ligado: boolean;
}

export interface LigarConectorResponse {
  aplica_em: "agora" | "proximo_turno";
}

/** `POST /v1/sessions/{id}/connectors/{connId}/autenticar`: com `url`, o app a abre no navegador; sem, mostra a `instrucao`. */
export interface AutenticarConectorResponse {
  url?: string;
  instrucao: string;
}

/** `GET /v1/skills?session={id}`: as skills do usuário, do projeto da sessão e de plugins. */
export interface SkillItem {
  nome: string;
  descricao: string;
  origem: "usuario" | "projeto" | "plugin";
}

/** Plano 66: chave de "sem conta" em by_account, em CostDay.by_account e no filtro ?account=. */
export const COST_NO_ACCOUNT = "_sem_conta";

export type TimelineType = "created" | "status" | "ended" | "renewed";

/** Uma subpasta sugerida por `GET /v1/fs/complete` (plano 12). */
export interface FsCompleteItem {
  name: string;
  /** Caminho absoluto. */
  path: string;
}

export interface FsCompleteResult {
  /** Pasta listada (absoluta) e o trecho digitado que filtrou os nomes. */
  dir: string;
  prefix: string;
  items: FsCompleteItem[];
  /** Havia mais pastas que `limit`. */
  truncated: boolean;
  /** O caminho digitado, inteiro, é uma pasta existente dentro do home; `resolved` é o caminho absoluto dela. */
  valid: boolean;
  resolved: string;
}

/** Plano 91.1: tipos de ação automática do daemon e valor da preferência de cada um (padrão perguntar). */
export type AutomationType = "encerrar_concluida" | "rotacionar" | "abrir_planos" | "integradora" | "trocar_orquestradora" | "continuar_sessao" | "trocar_conta" | "revisar_pr" | "reiniciar_ocioso" | "mergear_lote";

/** Plano 75: `dreno` só vale em `reiniciar_ocioso` (segura turnos novos e reinicia quando os atuais terminarem, até 15 min). */
export type AutomationPref = "perguntar" | "sempre" | "nunca" | "dreno";

/** Evento de /v1/events; `data` depende de `type` (ver docs/API.md, seção 5). */
export type PodiumEvent =
  | { type: "session.created" | "session.updated"; at: string; data: Session }
  | { type: "session.status"; at: string; data: SessionStatusData }
  | { type: "queue.added" | "queue.decided"; at: string; data: QueueItem }
  | { type: "cost.updated"; at: string; data: CostUpdatedData }
  | { type: "account.updated"; at: string; data: Account }
  | { type: "session.auto_resume"; at: string; data: SessionAutoResumeData }
  | { type: "automation.done"; at: string; data: AutomationDoneData }
  | { type: "session.budget"; at: string; data: SessionBudgetData }
  | { type: "session.rotation"; at: string; data: SessionRotationData }
  | { type: "session.rotated"; at: string; data: SessionRotatedData }
  | { type: "session.move_failed"; at: string; data: SessionMoveFailedData }
  | { type: "effort.updated" | "effort.approval"; at: string; data: Esforco }
  | {
      type: "funcionario.alterado" | "funcionario.execucao_iniciada" | "funcionario.execucao_terminada" | "funcionario.pausado" | "funcionario.nao_rodou";
      at: string;
      data: FuncionarioEvento;
    };

/** Controle (frames de texto) do stream do terminal. Frames binários são os bytes do PTY. */
export type StreamControl =
  | { type: "resize"; cols: number; rows: number }
  | { type: "exit"; exit_code: number };

/** Plano 57: política da orquestradora sobre os pedidos de permissão das executoras ("" no banco = padrao). */
export type PoliticaAprovacao = "padrao" | "so_baixo" | "so_dono";
