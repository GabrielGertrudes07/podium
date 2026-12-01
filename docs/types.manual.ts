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
