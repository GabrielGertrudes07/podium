// Cliente da API v1 do podiumd. Sem dependência de Electron: a PWA (fase 09) usa o mesmo código.
import type { MetricasFuncionarios } from "@/components/agentes/tipos";
import type {
  PerguntaLateralRequest,
  PerguntaLateralResponse,
  Account,
  SalvarCredencialRequest,
  SalvarCredencialResponse,
  AccountList,
  AccountLoginCodeRequest,
  AccountLoginFlow,
  AccountSuggestion,
  AccountSuggestionList,
  CreateAccountRequest,
  DiffSessao,
  Esforco,
  Feed,
  FeedVisto,
  EsforcoDecisao,
  Funcionario,
  FuncionarioCaderno,
  FuncionarioConversa,
  FuncionarioDecisao,
  FuncionarioInbox,
  FuncionarioEntrada,
  FuncionarioErro,
  FuncionarioExecucao,
  FuncionarioExecucoes,
  FuncionarioPassos,
  FuncionarioLista,
  FuncionariosResumo,

  EsforcoLista,
  EsforcoPedido,
  EsforcoPedidoLista,
  EsforcoPedidoRequest,
  RenameAccountRequest,
  AutoResume,
  OrchestrationAuto,
  OrquestracaoAutoModo,
  BudgetRequest,
  ConsumoAjustes,
  ConsumoAjustesRequest,
  ModelList,
  RotationInfo,
  SessionBudget,
  AwakeDisplay,
  PreviaApp,
  AutomationPref,
  Automations,
  DaemonRestart,
  DaemonStatus,
  AnexoSalvo,
  AutenticarConectorResponse,
  ConectorNovoRequest,
  ConectorNovoResponse,
  ConectorSessao,
  LigarConectorRequest,
  LigarConectorResponse,
  SkillItem,
  ChatHistory,
  SessionAnterior,
  SessionAnteriores,
  ChatInterruptResponse,
  ChatMessageRequest,
  PedidoSalvo,
  PedidosSalvos,
  PedidosLista,
  ChatMessageResponse,
  CreateSessionRequest,
  ModeRequest,
  PermissionModeRequest,
  UpdateSessionRequest,
  CreateDeviceRequest,
  CostSummary,
  DeviceList,
  DevicePairing,
  PairResult,
  PushSubscribeRequest,
  VapidKey,
  Decision,
  DecideRequest,
  FsCompleteResult,
  QueueItem,
  QueueList,
  SessionCost,
  ErrorEnvelope,
  Health,
  Saude,
  HistoryList,
  InputRequest,
  OrchestratorRequest,
  RenameRequest,
  PreviewResponse,
  RenewRequest,
  ResumeRequest,
  ForkRequest,
  MoveRequest,
  SearchList,
  Session,
  SessionList,
  SessionOutput,
  Subagente,
  SetupReport,
  TimelineList,
  WorktreeRemoved,
  WorktreeRemoveRequest,
  Agora,
  AwakeRepouso,
  ConfigCatalogo,
  ConfigValores,
  ConfigPatchRequest,
  ConfigPatchResponse,
  ConfigSimulacao,
  ConfigHistorico,
  ConfigArquivo,
  ConfigImportResultado,
} from "@contrato/types";
import type { AvisosDeFilhas } from "@/lib/etapas";
import type { DeployVisao } from "@/lib/deploy";
import { WS_PROTOCOL, WS_TOKEN_PREFIX } from "@contrato/types";

export interface DaemonConfig {
  /** Ex.: http://127.0.0.1:7420 (sem barra final). */
  addr: string;
  token: string;
}

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    /** Só no 409 `rodando` dos agentes: início da execução em andamento (RFC 3339 UTC). */
    public desde?: string,
    /** Corpo JSON do erro, inteiro (plano 217: o 400 de /v1/config traz `erros` por chave; o 409 traz os valores atuais). */
    public corpo?: unknown,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

export type FetchLike = typeof fetch;

export function normalizeAddr(addr: string): string {
  const v = addr.trim().replace(/\/+$/, "");
  return /^https?:\/\//.test(v) ? v : "http://" + v;
}

/** `tamanho` (cols × rows do xterm) vai na query: o daemon o aplica ao PTY antes do scrollback e do primeiro byte ao vivo (plano 35). */
export function streamUrl(cfg: DaemonConfig, id: string, tamanho?: { cols: number; rows: number } | null): string {
  const base = normalizeAddr(cfg.addr).replace(/^http/, "ws");
  const q = tamanho ? `?cols=${tamanho.cols}&rows=${tamanho.rows}` : "";
  return `${base}/v1/sessions/${encodeURIComponent(id)}/stream${q}`;
}

/** Plano 67B: WebSocket do chat. `since` = último seq aplicado (o daemon reenvia do anel; fora dele manda `gap`). */
/** Conteúdo de um artifact já validado pelo daemon. `omitidos`: arquivos relativos do HTML que não puderam ser embutidos. */
export interface ConteudoArtifact {
  tipo: "html" | "md" | "svg" | "image";
  mime: string;
  texto: string;
  /** Só imagem: data URI pronto para <img>. */
  dataUrl?: string;
  omitidos: number;
}

export function chatUrl(cfg: DaemonConfig, id: string, since = 0): string {
  const base = normalizeAddr(cfg.addr).replace(/^http/, "ws");
  return `${base}/v1/sessions/${encodeURIComponent(id)}/chat${since > 0 ? `?since=${since}` : ""}`;
}

export function eventsUrl(cfg: DaemonConfig): string {
  return `${normalizeAddr(cfg.addr).replace(/^http/, "ws")}/v1/events`;
}

/** Subprotocolos do WebSocket: o token vai aqui, nunca na URL (docs/API.md, seção 1). */
export function wsProtocols(cfg: DaemonConfig): string[] {
  return [WS_PROTOCOL, WS_TOKEN_PREFIX + cfg.token];
}

/** Tempo máximo de uma chamada ao daemon (as rotas respondem em milissegundos; criar sessão é a mais lenta). */
export const REQUEST_TIMEOUT_MS = 20_000;
/** Plano 43: os únicos tipos de ícone de conector que o daemon serve (e o app aceita). */
const MIMES_ICONE = new Set(["image/png", "image/x-icon", "image/webp", "image/svg+xml"]);
const timeoutError = (ms = REQUEST_TIMEOUT_MS) =>
  new ApiError(0, "timeout", `O daemon demorou mais de ${ms / 1000} s para responder. Tente de novo.`);

/** As contas respondem em milissegundos (o daemon lê do cache): se passar disso, o dono vê o aviso e pode tentar de novo. */
export const ACCOUNTS_TIMEOUT_MS = 5_000;

/** O diagnóstico roda git, gh e launchctl; o teste do Keychain espera a pessoa clicar no aviso do macOS. */
export const SETUP_TIMEOUT_MS = 40_000;

/** Enviar até 20 MB para o próprio computador leva bem mais que as outras rotas. */
export const ANEXO_TIMEOUT_MS = 60_000;

/** Cadastrar e já ligar um conector espera o `claude mcp add-json` e a descoberta nova (`claude mcp list`, ~14 s). */
export const CONECTOR_NOVO_TIMEOUT_MS = 60_000;

export class Api {
  constructor(
    private cfg: DaemonConfig,
    private fetchImpl: FetchLike = (...a) => fetch(...a),
  ) {}

  private async req<T>(
    method: string,
    path: string,
    body?: unknown,
    extraHeaders: Record<string, string> = {},
    timeoutMs = REQUEST_TIMEOUT_MS,
  ): Promise<T> {
    let res: Response;
    // Sem limite de tempo, um daemon que não responde deixa a tela em "Carregando…" para sempre.
    const ctrl = new AbortController();
    const timer = setTimeout(() => ctrl.abort(), timeoutMs);
    let json: unknown = null;
    try {
      try {
        res = await this.fetchImpl(normalizeAddr(this.cfg.addr) + path, {
          method,
          headers: {
            Authorization: `Bearer ${this.cfg.token}`,
            ...(body === undefined ? {} : { "Content-Type": body instanceof Blob ? "application/octet-stream" : "application/json" }),
            ...extraHeaders,
          },
          body: body === undefined ? undefined : body instanceof Blob ? body : JSON.stringify(body),
          signal: ctrl.signal,
        });
      } catch {
        if (ctrl.signal.aborted) throw timeoutError(timeoutMs);
        throw new ApiError(0, "network", "Não consegui falar com o daemon.");
      }
      if (res.status === 204) return undefined as T;
      try {
        json = await res.json();
      } catch {
        if (ctrl.signal.aborted) throw timeoutError(timeoutMs);
        /* corpo vazio ou não JSON */
      }
    } finally {
      clearTimeout(timer);
    }
    if (!res.ok) {
      // Agentes (plano 65) erram com `FuncionarioErro` ({erro, codigo, desde}), não com o envelope padrão.
      const fe = json as FuncionarioErro | null;
      if (fe && typeof fe.codigo === "string") throw new ApiError(res.status, fe.codigo, fe.erro || `Erro ${res.status} do daemon.`, fe.desde);
      const env = json as ErrorEnvelope | null;
      throw new ApiError(
        res.status,
        env?.error?.code ?? "internal",
        env?.error?.message ?? `Erro ${res.status} do daemon.`,
        undefined,
        json,
      );
    }
    return json as T;
  }

  /** `/healthz` é a única rota sem token. */
  async health(): Promise<Health> {
    let res: Response;
    try {
      res = await this.fetchImpl(normalizeAddr(this.cfg.addr) + "/healthz");
    } catch {
      throw new ApiError(0, "network", "Não consegui falar com o daemon.");
    }
    if (!res.ok) throw new ApiError(res.status, "internal", `Erro ${res.status} do daemon.`);
    return (await res.json()) as Health;
  }

  /** `GET /v1/health` (plano 28, com token): hooks_ok e versão rodando × instalada. */
  async getSaude(): Promise<Saude> {
    return this.req<Saude>("GET", "/v1/health");
  }

  async listSessions(query: Record<string, string> = {}): Promise<Session[]> {
    const qs = new URLSearchParams(query).toString();
    const r = await this.req<SessionList>("GET", "/v1/sessions" + (qs ? `?${qs}` : ""));
    return r.items;
  }

  /** Plano 111: pedidos salvos; com `sessao`, cada um traz `preenchido` (variáveis da sessão). */
  async getPedidosSalvos(sessao?: string): Promise<PedidoSalvo[]> {
    const r = await this.req<PedidosSalvos>("GET", "/v1/pedidos-salvos" + (sessao ? `?sessao=${encodeURIComponent(sessao)}` : ""));
    return r.pedidos;
  }

  /** Plano 178: os pedidos do dono com o estado calculado pelo daemon (só o token mestre). `desde` = RFC 3339 para contar entregues no app. */
  getPedidosDono(desde?: string): Promise<PedidosLista> {
    return this.req<PedidosLista>("GET", "/v1/pedidos" + (desde ? `?desde=${encodeURIComponent(desde)}` : ""));
  }

  async putPedidosSalvos(pedidos: PedidoSalvo[]): Promise<PedidoSalvo[]> {
    return (await this.req<PedidosSalvos>("PUT", "/v1/pedidos-salvos", { pedidos })).pedidos;
  }

  getSession(id: string): Promise<Session> {
    return this.req<Session>("GET", `/v1/sessions/${encodeURIComponent(id)}`);
  }

  /** Plano 177: cartão "Agora" (filhas, etapa, itens, PR, CI, estimativa). Só leitura, sem custo de turno. */
  getAgora(id: string): Promise<Agora> {
    return this.req<Agora>("GET", `/v1/sessions/${encodeURIComponent(id)}/agora`);
  }

  /** Plano 146: diff da pasta da sessão contra a base. Sem `arquivo` só o resumo; com `arquivo` as linhas dele (paginação por arquivo). */
  getGitDiff(id: string, arquivo?: string): Promise<DiffSessao> {
    const q = arquivo ? `?arquivo=${encodeURIComponent(arquivo)}` : "";
    return this.req<DiffSessao>("GET", `/v1/sessions/${encodeURIComponent(id)}/git/diff${q}`);
  }

  /** Plano 181: estado do deploy da sessão (configurado?, trava, "No ar", último run). */
  getDeploy(id: string): Promise<DeployVisao> {
    return this.req<DeployVisao>("GET", `/v1/sessions/${encodeURIComponent(id)}/deploy`);
  }

  /** Liga/desliga "deploy automático após merge verde nesta sessão" (só memória do daemon; expira ao encerrar). */
  autorizarDeploy(id: string, automatico: boolean): Promise<unknown> {
    return this.req("POST", `/v1/sessions/${encodeURIComponent(id)}/deploy/autorizar`, { automatico });
  }

  /** Roda o deploy agora. `confirmar` é exigido pelo daemon: o clique já passou pela confirmação explícita. */
  executarDeploy(id: string): Promise<unknown> {
    return this.req("POST", `/v1/sessions/${encodeURIComponent(id)}/deploy`, { confirmar: true });
  }

  sendInput(id: string, text: string): Promise<{ accepted: boolean }> {
    const body: InputRequest = { text };
    return this.req("POST", `/v1/sessions/${encodeURIComponent(id)}/input`, body);
  }

  /** Plano 67B: mensagem do dono no chat. `client_id` torna o envio idempotente (repetir não envia duas vezes). */
  sendChatMessage(id: string, body: ChatMessageRequest): Promise<ChatMessageResponse> {
    return this.req("POST", `/v1/sessions/${encodeURIComponent(id)}/messages`, body);
  }

  /** Plano 92: cancela uma mensagem que espera na fila do daemon. 404 = já saiu (ou foi cancelada). */
  cancelQueuedMessage(id: string, messageId: string): Promise<void> {
    return this.req("DELETE", `/v1/sessions/${encodeURIComponent(id)}/messages/${encodeURIComponent(messageId)}`);
  }

  /** Plano 67B: Parar. Só responde depois da confirmação do claude; `interrupted:false` = não havia turno. */
  interruptChat(id: string): Promise<ChatInterruptResponse> {
    return this.req("POST", `/v1/sessions/${encodeURIComponent(id)}/interrupt`, {});
  }

  /** Plano 67B: troca o modo da sessão (só parada: senão 409 session_busy). */
  setMode(id: string, mode: ModeRequest["mode"]): Promise<Session> {
    const body: ModeRequest = { mode };
    return this.req("POST", `/v1/sessions/${encodeURIComponent(id)}/mode`, body);
  }

  /** Plano 16: troca o modo de permissão da sessão viva em chat (400 valor inválido/recusa do claude; 409 sem chat). */
  setPermissionMode(id: string, mode: PermissionModeRequest["mode"]): Promise<Session> {
    const body: PermissionModeRequest = { mode };
    return this.req("POST", `/v1/sessions/${encodeURIComponent(id)}/permission-mode`, body);
  }

  /** Plano 88: troca o modelo e/ou o esforço da sessão (vale da próxima mensagem; turno rodando = 409 session_busy; fora do catálogo = 400). */
  updateSession(id: string, body: UpdateSessionRequest): Promise<Session> {
    return this.req<Session>("PATCH", `/v1/sessions/${encodeURIComponent(id)}`, body);
  }

  /** Plano 67B: histórico estruturado (jsonl do claude), mais antigo primeiro; `before` pagina para trás. */
  /**
   * Conteúdo de uma prévia (plano 67d): GET /v1/sessions/{id}/artifacts/{aid}?path=…[&v=]. O corpo não é JSON (HTML já com os
   * arquivos relativos embutidos, markdown, svg ou os bytes da imagem), então não passa por `req`. `versao` pede a cópia guardada
   * daquela versão; sem ela vem o arquivo como está agora.
   */
  async artifact(sessionId: string, art: { id: string; path: string }, versao?: number): Promise<ConteudoArtifact> {
    const qs = new URLSearchParams({ path: art.path });
    if (versao && versao > 0) qs.set("v", String(versao));
    const ctrl = new AbortController();
    const timer = setTimeout(() => ctrl.abort(), REQUEST_TIMEOUT_MS);
    try {
      let res: Response;
      try {
        res = await this.fetchImpl(`${normalizeAddr(this.cfg.addr)}/v1/sessions/${encodeURIComponent(sessionId)}/artifacts/${encodeURIComponent(art.id)}?${qs}`, {
          headers: { Authorization: `Bearer ${this.cfg.token}` },
          signal: ctrl.signal,
        });
      } catch {
        if (ctrl.signal.aborted) throw timeoutError();
        throw new ApiError(0, "network", "Não consegui falar com o daemon.");
      }
      if (!res.ok) {
        let env: ErrorEnvelope | null = null;
        try {
          env = (await res.json()) as ErrorEnvelope;
        } catch {
          /* corpo vazio ou não JSON */
        }
        throw new ApiError(res.status, env?.error?.code ?? "internal", env?.error?.message ?? `Erro ${res.status} do daemon.`);
      }
      const tipo = (res.headers.get("X-Artifact-Type") ?? "") as ConteudoArtifact["tipo"];
      const mime = res.headers.get("Content-Type") ?? "";
      const omitidos = Number(res.headers.get("X-Artifact-Assets-Omitidos") ?? "0") || 0;
      if (tipo === "image") {
        const bytes = new Uint8Array(await res.arrayBuffer());
        let bin = "";
        for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
        return { tipo, mime: mime.split(";")[0], texto: "", dataUrl: `data:${mime.split(";")[0]};base64,${btoa(bin)}`, omitidos };
      }
      if (tipo !== "html" && tipo !== "md" && tipo !== "svg") throw new ApiError(res.status, "internal", "O daemon devolveu uma prévia de tipo desconhecido.");
      return { tipo, mime, texto: await res.text(), omitidos };
    } finally {
      clearTimeout(timer);
    }
  }

  getConversation(id: string, opts: { before?: string | null; limit?: number } = {}): Promise<ChatHistory> {
    const q = new URLSearchParams();
    if (opts.before) q.set("before", opts.before);
    if (opts.limit) q.set("limit", String(opts.limit));
    const qs = q.toString();
    return this.req("GET", `/v1/sessions/${encodeURIComponent(id)}/conversation${qs ? `?${qs}` : ""}`);
  }

  /** Plano 199: a cadeia de sessões que esta continua (mais antiga primeiro). Só leitura; vazia quando não continua nenhuma. */
  async getAnteriores(id: string): Promise<SessionAnterior[]> {
    const r = await this.req<SessionAnteriores>("GET", `/v1/sessions/${encodeURIComponent(id)}/anteriores`);
    return r.items ?? [];
  }

  /** Plano 27: grava os BYTES do arquivo numa pasta estável do Podium e devolve o caminho da cópia (o do drop pode sumir). */
  anexar(id: string, arquivo: File): Promise<AnexoSalvo> {
    return this.req("POST", `/v1/sessions/${encodeURIComponent(id)}/anexos?name=${encodeURIComponent(arquivo.name)}`, arquivo, {}, ANEXO_TIMEOUT_MS);
  }

  /** Plano 26 (contrato do plano 25): conectores (MCP) da sessão, todos desligados por padrão. */
  getConectores(id: string): Promise<ConectorSessao[]> {
    return this.req("GET", `/v1/sessions/${encodeURIComponent(id)}/connectors`);
  }

  /** Liga ou desliga um conector; `aplica_em: "proximo_turno"` quando a sessão está respondendo. */
  setConector(id: string, connId: string, ligado: boolean): Promise<LigarConectorResponse> {
    const body: LigarConectorRequest = { ligado };
    return this.req("PUT", `/v1/sessions/${encodeURIComponent(id)}/connectors/${encodeURIComponent(connId)}`, body);
  }

  /**
   * Cadastra um servidor MCP novo na configuração do Claude Code da conta da sessão (e, com `ligar`, já liga nela). Demora: ligar
   * espera a descoberta nova (`claude mcp list`, ~14 s).
   */
  adicionarConector(id: string, body: ConectorNovoRequest): Promise<ConectorNovoResponse> {
    return this.req("POST", `/v1/sessions/${encodeURIComponent(id)}/connectors`, body, {}, CONECTOR_NOVO_TIMEOUT_MS);
  }

  /** Tira o servidor da configuração do Claude Code (vale para todas as sessões da conta); só origem `usuario` ou `projeto`. */
  removerConector(id: string, connId: string): Promise<void> {
    return this.req("DELETE", `/v1/sessions/${encodeURIComponent(id)}/connectors/${encodeURIComponent(connId)}`, undefined, {}, CONECTOR_NOVO_TIMEOUT_MS);
  }

  /** Conector em `precisa_login`: devolve a `url` de login (abrir no navegador) ou só a `instrucao`. */
  autenticarConector(id: string, connId: string): Promise<AutenticarConectorResponse> {
    return this.req("POST", `/v1/sessions/${encodeURIComponent(id)}/connectors/${encodeURIComponent(connId)}/autenticar`, {});
  }

  /**
   * Plano 43: ícone do conector como data URL (o daemon já validou tipo e tamanho), ou null quando o conector não tem ícone (404).
   * Erro de rede ou do daemon lança: quem chama mostra a inicial e tenta de novo depois.
   */
  async iconeConector(sessionId: string, connId: string): Promise<string | null> {
    const ctrl = new AbortController();
    const timer = setTimeout(() => ctrl.abort(), REQUEST_TIMEOUT_MS);
    try {
      let res: Response;
      try {
        res = await this.fetchImpl(`${normalizeAddr(this.cfg.addr)}/v1/sessions/${encodeURIComponent(sessionId)}/connectors/${encodeURIComponent(connId)}/icon`, {
          headers: { Authorization: `Bearer ${this.cfg.token}` },
          signal: ctrl.signal,
        });
      } catch {
        if (ctrl.signal.aborted) throw timeoutError();
        throw new ApiError(0, "network", "Não consegui falar com o daemon.");
      }
      if (res.status === 404) return null;
      if (!res.ok) throw new ApiError(res.status, "internal", `Erro ${res.status} do daemon.`);
      const mime = (res.headers.get("Content-Type") ?? "").split(";")[0].trim().toLowerCase();
      if (!MIMES_ICONE.has(mime)) return null;
      const bytes = new Uint8Array(await res.arrayBuffer());
      let bin = "";
      for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
      return `data:${mime};base64,${btoa(bin)}`;
    } finally {
      clearTimeout(timer);
    }
  }

  /** Skills do usuário, do projeto da sessão e de plugins. */
  getSkills(id: string): Promise<SkillItem[]> {
    return this.req("GET", `/v1/skills?session=${encodeURIComponent(id)}`);
  }

  /** `idempotencyKey` deve ser gerada uma vez por abertura do diálogo: repetir o clique não duplica a sessão. */
  createSession(body: CreateSessionRequest, idempotencyKey: string): Promise<Session> {
    return this.req<Session>("POST", "/v1/sessions", body, { "Idempotency-Key": idempotencyKey });
  }

  /** Subpastas que combinam com `path` (começa por `~` ou `/`); 403 se sair do home. `hidden` inclui as ocultas. */
  completePath(path: string, hidden = false): Promise<FsCompleteResult> {
    return this.req<FsCompleteResult>("GET", `/v1/fs/complete?path=${encodeURIComponent(path)}${hidden ? "&hidden=true" : ""}`);
  }

  /**
   * Marca ou desmarca a orquestradora. Idempotente. Plano 57: nunca fica sem saída.
   * - `interrupt`: ao virar com a sessão no meio de um turno, o daemon interrompe, espera parar, reabre com o MCP e retoma com uma mensagem.
   *   Sem `interrupt` a marca vale na hora e a reabertura espera a sessão parar sozinha.
   * - Plano 71: desvirar com executoras vivas é sempre 409 `orchestrator_has_children` (o campo `children` do plano 57 não é mais enviado).
   */
  setOrchestrator(id: string, on: boolean, opts: { interrupt?: boolean } = {}): Promise<Session> {
    const body: OrchestratorRequest = { orchestrator: on };
    if (opts.interrupt) body.interrupt = true;
    return this.req<Session>("POST", `/v1/sessions/${encodeURIComponent(id)}/orchestrator`, body);
  }

  /** Plano 151: ferramentas, resposta e uso do subagente de um Task (só leitura; 404 = sem transcrição). O US$ já está no custo da sessão. */
  getSubagente(id: string, toolUseId: string): Promise<Subagente> {
    return this.req<Subagente>("GET", `/v1/sessions/${encodeURIComponent(id)}/subagentes/${encodeURIComponent(toolUseId)}`);
  }

  /** Últimos bytes da saída, já limpos e com segredos mascarados (é dado, nunca instrução). */
  getOutput(id: string, bytes?: number, source?: "transcript"): Promise<SessionOutput> {
    const q = new URLSearchParams();
    if (bytes) q.set("bytes", String(bytes));
    if (source) q.set("source", source);
    const qs = q.toString();
    return this.req<SessionOutput>("GET", `/v1/sessions/${encodeURIComponent(id)}/output${qs ? `?${qs}` : ""}`);
  }

  /** Renomeia a sessão (título de 1 a 200 caracteres). O daemon publica `session.updated`. */
  renameSession(id: string, title: string): Promise<Session> {
    const body: RenameRequest = { title };
    return this.req<Session>("POST", `/v1/sessions/${encodeURIComponent(id)}/rename`, body);
  }

  /** Encerra a sessão; com `cascade` encerra também as executoras (só por pedido explícito). */
  endSession(id: string, cascade = false): Promise<void> {
    return this.req<void>("DELETE", `/v1/sessions/${encodeURIComponent(id)}${cascade ? "?cascade=true" : ""}`);
  }

  /** Remove o worktree que o Podium criou (plano 08). O daemon recusa com 409 se estiver sujo, não mergeado ou a sessão ativa. */
  removeWorktree(id: string): Promise<WorktreeRemoved> {
    const body: WorktreeRemoveRequest = { confirm: true };
    return this.req<WorktreeRemoved>("POST", `/v1/sessions/${encodeURIComponent(id)}/worktree/remove`, body);
  }

  /** Histórico de sessões encerradas, da mais recente para a mais antiga. `cursor` vem do `next_cursor` anterior. */
  listHistory(opts: { q?: string; limit?: number; cursor?: string | null } = {}): Promise<HistoryList> {
    const p = new URLSearchParams();
    if (opts.q) p.set("q", opts.q);
    if (opts.limit) p.set("limit", String(opts.limit));
    if (opts.cursor) p.set("cursor", opts.cursor);
    const qs = p.toString();
    return this.req<HistoryList>("GET", "/v1/history" + (qs ? `?${qs}` : ""));
  }

  /** Busca global (título, primeiro pedido e resumo). O texto vai como parâmetro; o daemon o trata como dado. */
  async search(q: string, limit = 20, scope?: "conteudo"): Promise<SearchList["items"]> {
    const p = new URLSearchParams({ q, limit: String(limit) });
    if (scope) p.set("scope", scope); // plano 147: texto das conversas (o padrão busca título, pedido e resumo)
    return (await this.req<SearchList>("GET", `/v1/search?${p.toString()}`)).items;
  }

  /** Gera o resumo para revisão. Não cria sessão. 409 `session_busy` se a sessão está em turno. */
  renewPreview(id: string): Promise<PreviewResponse> {
    return this.req<PreviewResponse>("POST", `/v1/sessions/${encodeURIComponent(id)}/renew/preview`);
  }

  /** Abre a sessão nova com o texto aprovado. Uma chave por abertura do diálogo: repetir o clique não abre duas. */
  renew(id: string, body: RenewRequest, idempotencyKey: string): Promise<Session> {
    return this.req<Session>("POST", `/v1/sessions/${encodeURIComponent(id)}/renew`, body, { "Idempotency-Key": idempotencyKey });
  }

  /** "Reabrir completo": retoma a conversa inteira (`--resume`) de uma sessão encerrada. */
  resumeSession(id: string, account?: string): Promise<Session> {
    const body: ResumeRequest | undefined = account ? { account } : undefined;
    return this.req<Session>("POST", `/v1/sessions/${encodeURIComponent(id)}/resume`, body);
  }

  /** Plano 153: pergunta lateral (cópia efêmera da conversa, fora do contexto da sessão). `estimar: true` só devolve a estimativa. Codex: 400; acima do teto: 422. */
  perguntaLateral(id: string, body: PerguntaLateralRequest): Promise<PerguntaLateralResponse> {
    return this.req<PerguntaLateralResponse>("POST", `/v1/sessions/${encodeURIComponent(id)}/ask`, body, {}, 150_000);
  }

  /** Plano 41: sessão NOVA com a conversa da origem (`--fork-session`); a origem não é tocada. Codex: 400. */
  forkSession(id: string, body?: Partial<ForkRequest>): Promise<Session> {
    return this.req<Session>("POST", `/v1/sessions/${encodeURIComponent(id)}/fork`, body && Object.keys(body).length ? body : undefined);
  }

  /**
   * Plano 52: troca de conta com a sessão viva, orquestrada no daemon (interrompe, espera parar, encerra, retoma e avisa a
   * sessão). 202 com a sessão já com `moving_to`; o fim vem por evento (`session.updated` ou `session.move_failed`).
   */
  moveSession(id: string, body: MoveRequest): Promise<Session> {
    return this.req<Session>("POST", `/v1/sessions/${encodeURIComponent(id)}/move`, body);
  }

  /** Linha do tempo da orquestradora (404 se a sessão não é uma). */
  getTimeline(id: string, opts: { limit?: number; cursor?: string | null } = {}): Promise<TimelineList> {
    const p = new URLSearchParams();
    if (opts.limit) p.set("limit", String(opts.limit));
    if (opts.cursor) p.set("cursor", opts.cursor);
    const qs = p.toString();
    return this.req<TimelineList>("GET", `/v1/sessions/${encodeURIComponent(id)}/timeline${qs ? `?${qs}` : ""}`);
  }

  async listAccounts() {
    return (await this.req<AccountList>("GET", "/v1/accounts", undefined, {}, ACCOUNTS_TIMEOUT_MS)).items;
  }

  /** Plano 53: cadastra uma conta (vale na hora, sem reiniciar o daemon). 400 = dado inválido, 409 = nome/pasta repetidos. */
  createAccount(body: CreateAccountRequest): Promise<Account> {
    return this.req<Account>("POST", "/v1/accounts", body);
  }

  /** Renomeia (o id não muda). 409 se outra conta já tem o nome. */
  renameAccount(id: string, name: string): Promise<Account> {
    const body: RenameAccountRequest = { name };
    return this.req<Account>("PATCH", `/v1/accounts/${encodeURIComponent(id)}`, body);
  }

  /** Plano 108: marca/desmarca "não usar em automação" (a conta deixa de receber sozinha sessões sem cota). Não renomeia. */
  setNoAutomation(id: string, naoUsar: boolean): Promise<Account> {
    const body: RenameAccountRequest = { no_automation: naoUsar };
    return this.req<Account>("PATCH", `/v1/accounts/${encodeURIComponent(id)}`, body);
  }

  /** Remove do registro (a pasta de login fica). 409 se a conta tem sessão viva. */
  async deleteAccount(id: string): Promise<void> {
    await this.req<void>("DELETE", `/v1/accounts/${encodeURIComponent(id)}`);
  }

  /** Plano 72: o daemon roda o login oficial do agente (`claude auth login` / `codex login`), que abre o navegador deste Mac. */
  startAccountLogin(id: string): Promise<AccountLoginFlow> {
    return this.req<AccountLoginFlow>("POST", `/v1/accounts/${encodeURIComponent(id)}/login`);
  }

  getAccountLogin(id: string): Promise<AccountLoginFlow> {
    return this.req<AccountLoginFlow>("GET", `/v1/accounts/${encodeURIComponent(id)}/login`);
  }

  /** Entrega ao `claude auth login` o código mostrado no navegador no fim do login. */
  sendAccountLoginCode(id: string, code: string): Promise<AccountLoginFlow> {
    const body: AccountLoginCodeRequest = { code };
    return this.req<AccountLoginFlow>("POST", `/v1/accounts/${encodeURIComponent(id)}/login/code`, body);
  }

  cancelAccountLogin(id: string): Promise<AccountLoginFlow> {
    return this.req<AccountLoginFlow>("DELETE", `/v1/accounts/${encodeURIComponent(id)}/login`);
  }

  /** Pastas padrão de agente detectadas neste Mac. Só leitura: nada é cadastrado sozinho. */
  async listAccountSuggestions(): Promise<AccountSuggestion[]> {
    return (await this.req<AccountSuggestionList>("GET", "/v1/accounts/sugestoes", undefined, {}, ACCOUNTS_TIMEOUT_MS)).items;
  }

  /**
   * Plano 56: diagnóstico do Mac. `keychain` testa a leitura do Keychain (o macOS pode perguntar: só por botão, nunca em
   * releitura automática); `pasta` testa o acesso a uma pasta. Daemon anterior ao plano: 404 (o chamador trata como "indisponível").
   */
  getSetup(opts: { keychain?: boolean; pasta?: string } = {}): Promise<SetupReport> {
    const q = new URLSearchParams();
    if (opts.keychain) q.set("keychain", "1");
    if (opts.pasta) q.set("pasta", opts.pasta);
    const qs = q.toString();
    return this.req<SetupReport>("GET", `/v1/setup${qs ? "?" + qs : ""}`, undefined, {}, SETUP_TIMEOUT_MS);
  }

  /** Plano 93: versão, reinício pendente (binário novo instalado) e se há sessão em turno. */
  getStatusDaemon(): Promise<DaemonStatus> {
    return this.req<DaemonStatus>("GET", "/v1/status");
  }

  /** Plano 91.1: preferência de cada ação automática do daemon (plano 75: `reiniciar_ocioso` aceita também `dreno`). */
  getAutomacoes(): Promise<Automations> {
    return this.req<Automations>("GET", "/v1/automations");
  }

  setAutomacao(tipo: string, valor: AutomationPref): Promise<Automations> {
    return this.req<Automations>("PUT", "/v1/automations", { preferencias: { [tipo]: valor } });
  }

  /** Plano 93: [Reiniciar agora]. 409 = não há versão nova ou há sessão em turno; o daemon sai em ~1,5 s e o launchd o sobe. */
  reiniciarDaemon(): Promise<DaemonRestart> {
    return this.req<DaemonRestart>("POST", "/v1/daemon/restart");
  }

  /** Plano 158: o que aconteceu desde a marca de visto deste dispositivo (só leitura, sem modelo). */
  feed(): Promise<Feed> {
    return this.req<Feed>("GET", "/v1/feed");
  }

  /** Plano 158: marca o feed como visto até `ate` (o `agora` do GET, para não perder o que chegou depois). */
  marcarFeedVisto(ate?: string): Promise<FeedVisto> {
    return this.req<FeedVisto>("POST", "/v1/feed/visto", ate ? { ate } : {});
  }

  /** Só os pedidos pendentes (o padrão do daemon). */
  async listQueue(status = "pendente"): Promise<QueueItem[]> {
    return (await this.req<QueueList>("GET", `/v1/queue?status=${encodeURIComponent(status)}`)).items;
  }

  /** A decisão é sempre do dono; repetir a mesma decisão é idempotente e outra decisão dá 409. */
  /** Segredos no Podium: grava a credencial digitada no cartão. O corpo leva o valor; a resposta, só caminho e nomes. */
  salvarCredencial(req: SalvarCredencialRequest): Promise<SalvarCredencialResponse> {
    return this.req<SalvarCredencialResponse>("POST", "/v1/credenciais", req);
  }

  decideQueue(id: string, decision: Decision, extra: Omit<DecideRequest, "decision"> = {}): Promise<QueueItem> {
    const body: DecideRequest = { decision, ...extra };
    return this.req<QueueItem>("POST", `/v1/queue/${encodeURIComponent(id)}/decide`, body);
  }

  /** Plano 180: prévia do app do worktree da sessão (indisponivel | parada | rodando). */
  getPreviaApp(sessionId: string): Promise<PreviaApp> {
    return this.req<PreviaApp>("GET", `/v1/sessions/${encodeURIComponent(sessionId)}/preview`);
  }

  /** Sobe o app (`[run]` do worktree.toml). O daemon espera a porta abrir (até 60 s), por isso o prazo é maior que o padrão. */
  subirPreviaApp(sessionId: string): Promise<PreviaApp> {
    return this.req<PreviaApp>("POST", `/v1/sessions/${encodeURIComponent(sessionId)}/preview`, undefined, {}, 75_000);
  }

  pararPreviaApp(sessionId: string): Promise<PreviaApp> {
    return this.req<PreviaApp>("DELETE", `/v1/sessions/${encodeURIComponent(sessionId)}/preview`);
  }

  /** Plano 217: estado do repouso automático (o caffeinate que segura o Mac com sessão trabalhando). */
  getRepouso(): Promise<AwakeRepouso> {
    return this.req<AwakeRepouso>("GET", "/v1/awake/repouso");
  }

  // ---- Configurações v2 (plano 210 → tela do plano 217) ----
  getConfigCatalogo(): Promise<ConfigCatalogo> {
    return this.req<ConfigCatalogo>("GET", "/v1/config/catalogo");
  }
  getConfig(projeto?: string): Promise<ConfigValores> {
    return this.req<ConfigValores>("GET", "/v1/config" + (projeto ? `?projeto=${encodeURIComponent(projeto)}` : ""));
  }
  /** `valores[chave] = null` volta ao padrão. 400 → ApiError.corpo.erros; 409 versao_desatualizada → ApiError.corpo.valores. */
  patchConfig(req: ConfigPatchRequest): Promise<ConfigPatchResponse> {
    return this.req<ConfigPatchResponse>("PATCH", "/v1/config", req);
  }
  simularConfig(req: ConfigPatchRequest): Promise<ConfigSimulacao> {
    return this.req<ConfigSimulacao>("POST", "/v1/config/simular", req);
  }
  getConfigHistorico(limite = 50): Promise<ConfigHistorico> {
    return this.req<ConfigHistorico>("GET", `/v1/config/historico?limite=${limite}`);
  }
  desfazerConfig(lote: string): Promise<ConfigPatchResponse> {
    return this.req<ConfigPatchResponse>("POST", `/v1/config/historico/${encodeURIComponent(lote)}/desfazer`);
  }
  exportarConfig(caminhos: boolean): Promise<ConfigArquivo> {
    return this.req<ConfigArquivo>("GET", `/v1/config/export?caminhos=${caminhos ? 1 : 0}`);
  }
  importarConfig(arquivo: ConfigArquivo, modo: "simular" | "aplicar"): Promise<ConfigImportResultado> {
    return this.req<ConfigImportResultado>("POST", `/v1/config/import?modo=${modo}`, arquivo);
  }

  /** Chave "Tela acesa" (plano 32): o estado real do caffeinate -d do daemon. */
  getTelaAcesa(): Promise<AwakeDisplay> {
    return this.req<AwakeDisplay>("GET", "/v1/awake/display");
  }

  /** Liga ou desliga; ligar de novo é idempotente. O desejo fica salvo no daemon. */
  setTelaAcesa(ligado: boolean): Promise<AwakeDisplay> {
    return this.req<AwakeDisplay>("PUT", "/v1/awake/display", { ligado });
  }

  /** Chave global "Retomada automática" (plano 42): desejo do dono, salvo no daemon (padrão ligada). */
  getRetomadaAuto(): Promise<AutoResume> {
    return this.req<AutoResume>("GET", "/v1/auto-resume");
  }

  setRetomadaAuto(ligado: boolean): Promise<AutoResume> {
    return this.req<AutoResume>("PUT", "/v1/auto-resume", { ligado });
  }

  /** Ajuste "Orquestração automática" (plano 58): ligada (padrão), perguntar ou desligada; vale para sessões abertas depois da mudança. */
  getOrquestracaoAuto(): Promise<OrchestrationAuto> {
    return this.req<OrchestrationAuto>("GET", "/v1/auto-orchestration");
  }

  setOrquestracaoAuto(modo: OrquestracaoAutoModo): Promise<OrchestrationAuto> {
    return this.req<OrchestrationAuto>("PUT", "/v1/auto-orchestration", { modo });
  }

  // ---- Agentes (plano 65/68) ----
  async listarFuncionarios(): Promise<Funcionario[]> {
    return (await this.req<FuncionarioLista>("GET", "/v1/funcionarios")).funcionarios ?? [];
  }
  resumoFuncionarios(): Promise<FuncionariosResumo> {
    return this.req<FuncionariosResumo>("GET", "/v1/funcionarios/resumo");
  }
  /** Um agente só (evento de um agente refaz o cartão dele, não a lista). */
  funcionario(id: string): Promise<Funcionario> {
    return this.req<Funcionario>("GET", `/v1/funcionarios/${encodeURIComponent(id)}`);
  }
  /** Métricas do painel (plano 140). 404 = daemon sem a rota: devolve null e o cartão sai sem sparkline. Outro erro continua erro. */
  async metricasFuncionarios(dias = 14): Promise<MetricasFuncionarios | null> {
    try {
      return await this.req<MetricasFuncionarios>("GET", `/v1/funcionarios/metricas?dias=${dias}`);
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) return null;
      throw e;
    }
  }
  /** Cria em rascunho (plano 132); o tipo só vale aqui. `avatar`/`cor` são do contrato 131 (o daemon antigo ignora ou recusa). */
  criarFuncionario(corpo: FuncionarioEntrada & { avatar?: string; cor?: string }): Promise<Funcionario> {
    return this.req<Funcionario>("POST", "/v1/funcionarios", corpo);
  }
  editarFuncionario(id: string, corpo: FuncionarioEntrada & { avatar?: string; cor?: string }): Promise<Funcionario> {
    return this.req<Funcionario>("PATCH", `/v1/funcionarios/${encodeURIComponent(id)}`, corpo);
  }
  estadoFuncionario(id: string, estado: "ativo" | "pausado" | "aposentado"): Promise<Funcionario> {
    return this.req<Funcionario>("POST", `/v1/funcionarios/${encodeURIComponent(id)}/estado`, { estado });
  }
  /** A mesma `idempotencyKey` devolve a mesma execução (clique repetido não duplica). 409 `rodando` traz `desde` no ApiError. */
  executarFuncionario(id: string, idempotencyKey: string, teste = false): Promise<FuncionarioExecucao> {
    return this.req<FuncionarioExecucao>("POST", `/v1/funcionarios/${encodeURIComponent(id)}/executar`, teste ? { teste: true } : {}, { "Idempotency-Key": idempotencyKey });
  }
  execucoesFuncionario(id: string, antes?: string, limite = 20): Promise<FuncionarioExecucoes> {
    const q = new URLSearchParams({ limite: String(limite) });
    if (antes) q.set("antes", antes);
    return this.req<FuncionarioExecucoes>("GET", `/v1/funcionarios/${encodeURIComponent(id)}/execucoes?${q}`);
  }
  /** Plano 155 (contrato do 142): inbox de agentes e decisão de pedido de aprovação. */
  inboxAgentes(): Promise<FuncionarioInbox> {
    return this.req<FuncionarioInbox>("GET", "/v1/funcionarios/inbox");
  }
  decidirAprovacao(id: string, decisao: "aprovar" | "recusar"): Promise<FuncionarioDecisao> {
    return this.req<FuncionarioDecisao>("POST", `/v1/funcionarios/aprovacoes/${encodeURIComponent(id)}/decidir`, { decisao });
  }
  execucaoFuncionario(eid: string): Promise<FuncionarioExecucao> {
    return this.req<FuncionarioExecucao>("GET", `/v1/funcionarios/execucoes/${encodeURIComponent(eid)}`);
  }
  passosExecucaoFuncionario(eid: string): Promise<FuncionarioPassos> {
    return this.req<FuncionarioPassos>("GET", `/v1/funcionarios/execucoes/${encodeURIComponent(eid)}/passos`);
  }
  esquecerEstadoFuncionario(id: string): Promise<void> {
    return this.req<void>("DELETE", `/v1/funcionarios/${encodeURIComponent(id)}/estado-memoria`);
  }
  cadernoFuncionario(id: string): Promise<FuncionarioCaderno> {
    return this.req<FuncionarioCaderno>("GET", `/v1/funcionarios/${encodeURIComponent(id)}/caderno`);
  }
  notasFuncionario(id: string, notas: string): Promise<void> {
    return this.req<void>("PUT", `/v1/funcionarios/${encodeURIComponent(id)}/notas`, { notas });
  }
  /** 501 `indisponivel` até o plano 69. */
  conversarFuncionario(eid: string): Promise<FuncionarioConversa> {
    return this.req<FuncionarioConversa>("POST", `/v1/funcionarios/execucoes/${encodeURIComponent(eid)}/conversa`, {});
  }

  /** Plano 59B: esforços do ciclo (planejar → aprovar → cortar orçamento → executar), do mais recente. */
  async listEfforts(): Promise<Esforco[]> {
    return (await this.req<EsforcoLista>("GET", "/v1/efforts")).efforts ?? [];
  }

  getEffort(id: string): Promise<Esforco> {
    return this.req<Esforco>("GET", `/v1/efforts/${encodeURIComponent(id)}`);
  }

  /** Plano 73: segura (ou solta) o PR do plano: PR segurado fica fora dos lotes da integradora até soltar. */
  segurarPlano(id: string, plano: number, held: boolean): Promise<Esforco> {
    return this.req<Esforco>("POST", `/v1/efforts/${encodeURIComponent(id)}/plans/${plano}/hold`, { held });
  }

  /** Plano 94: caixa de pedidos do dono à orquestradora do esforço, com o estado de cada um (pendente | entregue). */
  async listarPedidos(id: string): Promise<EsforcoPedido[]> {
    return (await this.req<EsforcoPedidoLista>("GET", `/v1/efforts/${encodeURIComponent(id)}/requests`)).requests ?? [];
  }

  /** Deixa um pedido na caixa: a orquestradora o recebe na próxima linha [Podium], mesmo se estiver parada ou trocando de sessão. `client_id` evita duplicar num reenvio. */
  deixarPedido(id: string, corpo: EsforcoPedidoRequest): Promise<EsforcoPedido> {
    return this.req<EsforcoPedido>("POST", `/v1/efforts/${encodeURIComponent(id)}/requests`, corpo);
  }

  /** Só o dono decide (aprovar, pedir ajuste ou recusar). `version` é a do cartão visto: versão velha = 409 stale_version. */
  decideEffort(id: string, acao: "approve" | "adjust" | "reject", corpo: EsforcoDecisao): Promise<Esforco> {
    return this.req<Esforco>("POST", `/v1/efforts/${encodeURIComponent(id)}/${acao}`, corpo);
  }

  /** Plano 84: avisos das executoras da orquestradora `id` a partir de `apos`, sem consumir o cursor dela (peek). Só o dono (token mestre) lê assim. */
  avisosDeFilhas(id: string, apos: number): Promise<AvisosDeFilhas> {
    return this.req<AvisosDeFilhas>("GET", `/v1/sessions/${encodeURIComponent(id)}/child-events?peek=1&after=${apos}&limit=200`);
  }

  /** Plano 59A: catálogo de modelos (única lista do produto; vem da tabela de preços do daemon). */
  getModelos(): Promise<ModelList> {
    return this.req<ModelList>("GET", "/v1/models");
  }

  /** Plano 59A: ajustes globais de consumo (tolerância do orçamento e teto de contexto). */
  getConsumo(): Promise<ConsumoAjustes> {
    return this.req<ConsumoAjustes>("GET", "/v1/consumo");
  }

  setConsumo(req: ConsumoAjustesRequest): Promise<ConsumoAjustes> {
    return this.req<ConsumoAjustes>("PUT", "/v1/consumo", req);
  }

  /** Plano 59A: orçamento da sessão (state "sem_orcamento" quando não tem). */
  getOrcamento(id: string): Promise<SessionBudget> {
    return this.req<SessionBudget>("GET", `/v1/sessions/${encodeURIComponent(id)}/budget`);
  }

  setOrcamento(id: string, budget_usd: number): Promise<SessionBudget> {
    const corpo: BudgetRequest = { budget_usd };
    return this.req<SessionBudget>("PUT", `/v1/sessions/${encodeURIComponent(id)}/budget`, corpo);
  }

  tirarOrcamento(id: string): Promise<SessionBudget> {
    return this.req<SessionBudget>("DELETE", `/v1/sessions/${encodeURIComponent(id)}/budget`);
  }

  /** Plano 59A: rotação por contexto (estado, arquivo de estado e prompt de retomada). */
  getRotacao(id: string): Promise<RotationInfo> {
    return this.req<RotationInfo>("GET", `/v1/sessions/${encodeURIComponent(id)}/rotation`);
  }

  /** Plano 22: avisa o daemon (só o fato, nunca o texto) que o dono tem ou deixou de ter texto não enviado no campo da sessão. Com texto a troca por contexto espera. */
  setRascunho(id: string, temTexto: boolean): Promise<{ accepted: boolean }> {
    return this.req<{ accepted: boolean }>("PUT", `/v1/sessions/${encodeURIComponent(id)}/draft`, { has_text: temTexto });
  }

  /** Plano 09 (só o app do Mac): cria o dispositivo e o código de pareamento (uso único, 5 min). O código só vem aqui. */
  createDevice(name: string): Promise<DevicePairing> {
    const body: CreateDeviceRequest = { name };
    return this.req<DevicePairing>("POST", "/v1/devices", body);
  }

  async listDevices() {
    return (await this.req<DeviceList>("GET", "/v1/devices")).items;
  }

  /** Revoga na hora (derruba as conexões do aparelho). Idempotente. */
  revokeDevice(id: string): Promise<void> {
    return this.req<void>("DELETE", `/v1/devices/${encodeURIComponent(id)}`);
  }

  vapidKey(): Promise<VapidKey> {
    return this.req<VapidKey>("GET", "/v1/push/vapid-key");
  }

  pushSubscribe(body: PushSubscribeRequest): Promise<void> {
    return this.req<void>("POST", "/v1/push/subscribe", body);
  }

  pushUnsubscribe(endpoint: string): Promise<void> {
    return this.req<void>("DELETE", "/v1/push/subscribe", { endpoint });
  }

  /** `account` (plano 66): id da conta, ou "_sem_conta"; vazio = todas. */
  getCostSummary(days: number, account?: string): Promise<CostSummary> {
    return this.req<CostSummary>("GET", `/v1/cost/summary?days=${days}${account ? `&account=${encodeURIComponent(account)}` : ""}`);
  }

  getSessionCost(id: string): Promise<SessionCost> {
    return this.req<SessionCost>("GET", `/v1/cost/sessions/${encodeURIComponent(id)}`);
  }
}

/**
 * Troca o código de pareamento pelo token do dispositivo (plano 09). É a única chamada sem token além de /healthz:
 * o código vai no corpo (nunca na URL) e vale uma vez. 410 = inválido, usado ou vencido; 429 = tentativas demais.
 */
export async function parear(addr: string, code: string, fetchImpl: FetchLike = (...a) => fetch(...a)): Promise<PairResult> {
  let res: Response;
  try {
    res = await fetchImpl(normalizeAddr(addr) + "/v1/pair", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ code }),
      cache: "no-store",
    });
  } catch {
    throw new ApiError(0, "network", "Não consegui falar com o Podium no Mac.");
  }
  let json: unknown = null;
  try {
    json = await res.json();
  } catch {
    /* corpo vazio */
  }
  if (!res.ok) {
    const env = json as ErrorEnvelope | null;
    throw new ApiError(res.status, env?.error?.code ?? "internal", env?.error?.message ?? `Erro ${res.status} do daemon.`);
  }
  return json as PairResult;
}
