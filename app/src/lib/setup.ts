// Primeiros passos (plano 56): regras puras sobre o diagnóstico do daemon (GET /v1/setup) e sobre as escolhas da pessoa.
// O daemon diz o estado de cada item; aqui se decide o que bloqueia o app e quando um opcional ligado está de fato pronto.
import type { SetupItem, SetupReport } from "@contrato/types";

export type Etapa = "agente" | "contas" | "opcionais";

/** O que a pessoa pode ligar. As escolhas ficam no app (localStorage), nunca no daemon (sem migration). */
export type OpcionalId = "cota" | "prs" | "codex" | "celular" | "tela" | "repouso" | "pastas" | "teto";

/** Como se sabe que o opcional ligado está pronto. */
export type Verificacao =
  | { tipo: "itens"; ids: string[]; prefixo?: boolean } // todos os itens do diagnóstico em ok (prefixo: todos que começam com o id)
  | { tipo: "manual" } // sem como o daemon medir: a pessoa confirma que fez
  | { tipo: "estado" }; // pronto assim que ligado (o próprio interruptor é o estado real: Tela acesa, teto)

export interface Opcional {
  id: OpcionalId;
  titulo: string;
  descricao: string;
  /** O que a funcionalidade exige, dito em uma frase. */
  requisito: string;
  verificacao: Verificacao;
}

export const OPCIONAIS: Opcional[] = [
  {
    id: "cota",
    titulo: "Cota de 5 h e 7 d",
    descricao: "Barras de uso de cada conta Claude.",
    requisito: "O Podium lê o login da conta no Keychain do macOS; o macOS pergunta uma vez. Escolha “Sempre Permitir”.",
    verificacao: { tipo: "itens", ids: ["keychain:"], prefixo: true },
  },
  {
    id: "prs",
    titulo: "PRs e estado do git",
    descricao: "Selo de PR e checks em cada sessão.",
    requisito: "git, GitHub CLI (gh) e `gh auth login`.",
    verificacao: { tipo: "itens", ids: ["git", "gh", "gh_login"] },
  },
  {
    id: "codex",
    titulo: "Codex",
    descricao: "Abrir sessões com o agente da OpenAI.",
    requisito: "O Codex instalado neste Mac e uma conta Codex logada.",
    verificacao: { tipo: "itens", ids: ["codex"] },
  },
  {
    id: "celular",
    titulo: "Celular",
    descricao: "Acompanhar e aprovar pelo celular.",
    requisito: "Tailscale no Mac e no celular e `tailscale serve` apontando para o daemon (docs/REMOTO.md); o pareamento é feito em Dispositivos.",
    verificacao: { tipo: "manual" },
  },
  {
    id: "tela",
    titulo: "Tela acesa",
    descricao: "Impede a tela do Mac de apagar enquanto os agentes trabalham (chave no cabeçalho). Ligue quando for ficar um tempo sem mexer no computador; desligue depois para poupar bateria.",
    requisito: "Nenhuma permissão: o daemon usa o caffeinate do macOS.",
    verificacao: { tipo: "estado" },
  },
  {
    id: "repouso",
    titulo: "Manter o Mac acordado no trabalho",
    descricao: "Mantém o computador acordado enquanto um agente trabalha, para o turno não parar no meio. Já vem ligado; desligue em Configurações > Sistema se preferir que o Mac durma no tempo normal.",
    requisito: "Nenhuma permissão: o daemon usa o caffeinate do macOS enquanto houver sessão trabalhando.",
    verificacao: { tipo: "estado" },
  },
  {
    id: "pastas",
    titulo: "Pastas protegidas",
    descricao: "Abrir sessões em Documentos, Mesa, Downloads ou iCloud Drive.",
    requisito: "Acesso Total ao Disco para o podiumd (recompilar o daemon pede de novo). O mais simples é guardar projetos fora dessas pastas.",
    verificacao: { tipo: "itens", ids: ["pasta"] },
  },
  {
    id: "teto",
    titulo: "Teto de gasto diário",
    descricao: "Avisa quando o gasto do dia chega perto do valor escolhido. Só avisa: nunca bloqueia.",
    requisito: "Um valor em US$ por dia. Sem teto por padrão.",
    verificacao: { tipo: "estado" },
  },
];

export type EstadoOpcional = "desligado" | "pronto" | "pendente" | "negado";

export interface Prefs {
  ligados: Partial<Record<OpcionalId, boolean>>;
  /** Opcionais de verificação manual já confirmados pela pessoa. */
  confirmados: Partial<Record<OpcionalId, boolean>>;
  /** Pasta usada no teste de "Pastas protegidas". */
  pasta: string;
}

export const PREFS_VAZIAS: Prefs = { ligados: {}, confirmados: {}, pasta: "" };
const KEY = "podium.primeiros_passos";

export function lerPrefs(storage: Pick<Storage, "getItem"> = localStorage): Prefs {
  try {
    const raw = storage.getItem(KEY);
    if (!raw) return PREFS_VAZIAS;
    const j = JSON.parse(raw) as Partial<Prefs>;
    return {
      ligados: j.ligados && typeof j.ligados === "object" ? j.ligados : {},
      confirmados: j.confirmados && typeof j.confirmados === "object" ? j.confirmados : {},
      pasta: typeof j.pasta === "string" ? j.pasta : "",
    };
  } catch {
    return PREFS_VAZIAS; // sem armazenamento ou JSON quebrado: começa limpo
  }
}

export function salvarPrefs(p: Prefs, storage: Pick<Storage, "setItem"> = localStorage): void {
  try {
    storage.setItem(KEY, JSON.stringify(p));
  } catch {
    /* sem armazenamento: vale só nesta abertura */
  }
}

/** Itens essenciais que ainda não estão ok: enquanto houver algum, a tela Primeiros passos não deixa passar. */
export function essenciaisPendentes(r: SetupReport): SetupItem[] {
  return r.items.filter((i) => i.essencial && i.estado !== "ok");
}

/** Qual etapa mostra cada item. */
export function etapaDoItem(id: string): Etapa {
  if (id === "agente" || id === "claude" || id === "codex") return "agente";
  if (id === "conta") return "contas";
  return "opcionais";
}

export interface ContextoOpcional {
  cap: number | null;
}

/**
 * Estado de um opcional. Desligado nunca exige nada. Ligado só vira "pronto" com a verificação feita: itens do diagnóstico
 * em ok, confirmação manual ou o estado real (Tela acesa ligada, teto salvo). Um item negado pelo macOS vira "negado".
 */
export function estadoDoOpcional(op: Opcional, ligado: boolean, r: SetupReport | null, prefs: Prefs, ctx: ContextoOpcional): EstadoOpcional {
  if (!ligado) return "desligado";
  const v = op.verificacao;
  if (v.tipo === "manual") return prefs.confirmados[op.id] ? "pronto" : "pendente";
  if (v.tipo === "estado") return op.id === "teto" && ctx.cap === null ? "pendente" : "pronto";
  if (!r) return "pendente";
  const itens = v.prefixo ? r.items.filter((i) => v.ids.some((p) => i.id.startsWith(p))) : v.ids.map((id) => r.items.find((i) => i.id === id));
  if (itens.length === 0 || itens.some((i) => !i)) return "pendente"; // ex.: cota sem nenhuma conta Claude
  const lista = itens as SetupItem[];
  if (lista.some((i) => i.estado === "negado")) return "negado";
  return lista.every((i) => i.estado === "ok") ? "pronto" : "pendente";
}

/** Os itens do diagnóstico que um opcional olha (para mostrar a mensagem de cada um). */
export function itensDoOpcional(op: Opcional, r: SetupReport | null): SetupItem[] {
  const v = op.verificacao;
  if (v.tipo !== "itens" || !r) return [];
  return r.items.filter((i) => (v.prefixo ? v.ids.some((p) => i.id.startsWith(p)) : v.ids.includes(i.id)));
}

/** Concluir fica travado enquanto um opcional ligado não estiver pronto: ou se verifica, ou se desliga (pular só o opcional). */
export function opcionaisPendentes(ligados: (op: Opcional) => boolean, r: SetupReport | null, prefs: Prefs, ctx: ContextoOpcional): Opcional[] {
  return OPCIONAIS.filter((op) => ligados(op) && estadoDoOpcional(op, true, r, prefs, ctx) !== "pronto");
}

/** Erro de lançamento da Nova sessão → etapa certa dos Primeiros passos (null = o erro não é de ambiente). */
export function etapaDoErroDeLancamento(err: { status?: number; code?: string }): Etapa | null {
  if (err.code === "agent_not_found") return "agente";
  return null;
}

/**
 * Junta uma leitura nova com a anterior: o teste do Keychain e o da pasta só rodam por botão (o macOS pode perguntar), então uma
 * releitura automática, que traz "desconhecido", não apaga o resultado que a pessoa já obteve.
 */
export function mesclarRelatorio(novo: SetupReport, anterior: SetupReport | null): SetupReport {
  if (!anterior) return novo;
  const antes = new Map(anterior.items.map((i) => [i.id, i]));
  return {
    ...novo,
    items: novo.items.map((i) => {
      const a = antes.get(i.id);
      const testadoPorBotao = i.id.startsWith("keychain:") || i.id === "pasta";
      return testadoPorBotao && i.estado === "desconhecido" && a && a.estado !== "desconhecido" ? a : i;
    }),
  };
}
