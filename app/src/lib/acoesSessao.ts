// Plano 38: abrir o PR, abrir a pasta no editor e mover a sessão de conta. Regras puras (sem React, sem rede):
// o que cada ação aceita, o que recusa e o texto da recusa.
import type { Account, PodiumEvent, Session } from "@contrato/types";
import { contaCurta, motivoIncompativel, PROVEDOR_DO_AGENTE } from "@/lib/accounts";

const PR_PATH = /^\/[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+\/pull\/[0-9]+\/?$/;

/** URL de PR do GitHub normalizada (https://github.com/<dono>/<repo>/pull/<n>), ou "" se não for exatamente isso. A casca Electron confere de novo. */
export function urlDePR(url: string | null | undefined): string {
  if (!url || url.length > 300) return "";
  let u: URL;
  try {
    u = new URL(url);
  } catch {
    return "";
  }
  if (u.protocol !== "https:" || u.hostname !== "github.com" || u.port !== "" || u.username || u.password) return "";
  if (!PR_PATH.test(u.pathname)) return "";
  return `https://github.com${u.pathname.replace(/\/$/, "")}`;
}

/** Texto de recusa quando a sessão não tem PR para abrir; "" se tem. */
export function motivoSemPR(s: Pick<Session, "title" | "git">): string {
  const pr = s.git?.pr;
  if (!pr) return `“${s.title}” não tem PR aberto.`;
  if (!urlDePR(pr.url)) return `O PR #${pr.number} tem um endereço que não é de github.com; não abri.`;
  return "";
}

/** Plano 41: só o Claude tem fork (o Codex não tem como duplicar a conversa); "" se a sessão aceita. */
export function motivoNaoForkar(s: Pick<Session, "title" | "agent">): string {
  return s.agent === "claude" ? "" : `“${s.title}” é do Codex: o Codex não tem fork (duplicar a conversa só existe no Claude).`;
}

/** Pasta para o editor: o worktree da sessão, se houver; senão a pasta dela. `""` se não souber. */
export function pastaParaEditor(s: Pick<Session, "folder" | "git">): string {
  return s.git?.worktree?.path || s.folder || "";
}

export const EDITORES = [
  { id: "code", rotulo: "Visual Studio Code" },
  { id: "cursor", rotulo: "Cursor" },
  { id: "windsurf", rotulo: "Windsurf" },
  { id: "zed", rotulo: "Zed" },
  { id: "subl", rotulo: "Sublime Text" },
  { id: "antigravity", rotulo: "Antigravity" },
] as const;
export type EditorId = (typeof EDITORES)[number]["id"];
export const EDITOR_PADRAO: EditorId = "code";
const LS_EDITOR = "podium.editor";

export function lerEditor(): EditorId {
  try {
    const v = localStorage.getItem(LS_EDITOR);
    return EDITORES.some((e) => e.id === v) ? (v as EditorId) : EDITOR_PADRAO;
  } catch {
    return EDITOR_PADRAO;
  }
}

export function salvarEditor(id: EditorId): void {
  try {
    localStorage.setItem(LS_EDITOR, id);
  } catch {
    /* sem armazenamento: vale o padrão na próxima abertura */
  }
}

export function rotuloDoEditor(id: EditorId): string {
  return EDITORES.find((e) => e.id === id)?.rotulo ?? id;
}

/** Por que a sessão não pode mudar de conta agora; "" se pode. Trabalhando pode (plano 52): o daemon interrompe, troca e retoma. Com executoras vivas também pode (plano 57): elas seguem vivas. */
export function motivoNaoMover(s: Pick<Session, "title" | "status" | "moving_to">): string {
  if (s.status === "encerrada") return "";
  if (s.moving_to) return `“${s.title}” já está sendo movida para a conta ${contaCurta(s.moving_to) || s.moving_to}. Espere terminar.`;
  if (s.status === "precisa_voce") return `“${s.title}” espera uma resposta sua. Responda antes de mover de conta.`;
  return "";
}

export interface DestinoConta {
  conta: Account;
  /** "" = pode escolher; senão, o motivo escrito (conta atual, outro provedor). */
  motivo: string;
}

/** Contas como destino: todas aparecem, as que não servem ficam com o motivo (a conta atual e as de outro provedor). */
export function destinosDeConta(s: Pick<Session, "account" | "agent">, contas: Account[]): DestinoConta[] {
  return contas.map((conta) => {
    if (conta.id === s.account) return { conta, motivo: "É a conta atual da sessão." };
    return { conta, motivo: motivoIncompativel(conta, s.agent) };
  });
}

/**
 * O que o botão de confirmar faz: "Retomar" (encerrada), "Encerrar e retomar" (viva e parada, o app encerra e retoma)
 * ou "Interromper e mover" (trabalhando, plano 52: o daemon interrompe o turno, espera parar, troca de conta e manda a retomada).
 * Plano 57: parada com executoras vivas vai pelo daemon ("mover"): encerrar pela tela é recusado enquanto há executoras, e o daemon
 * move a mãe mantendo as filhas vivas.
 */
export type ModoDeMover = "retomar" | "encerrar-e-retomar" | "interromper-e-mover" | "mover";
export function modoDeMover(s: Pick<Session, "status"> & { parent_id?: string | null }, vivas = 0): ModoDeMover {
  if (s.status === "encerrada") return "retomar";
  if (s.status === "ativa") return "interromper-e-mover";
  // Plano 64: executora parada também vai pelo daemon: ele esconde da mãe o "encerrada" do meio da troca e não deixa a filha
  // encerrada se o resume falhar no meio de um encerra-e-retoma feito pela tela.
  return vivas > 0 || !!s.parent_id ? "mover" : "encerrar-e-retomar";
}

/** "movendo para <conta>…" enquanto o daemon troca a sessão de conta (card e cabeçalho); "" se não há mudança em curso. */
export function rotuloMovendo(s: Pick<Session, "moving_to">): string {
  if (!s.moving_to) return "";
  return `movendo para ${contaCurta(s.moving_to) || s.moving_to}…`;
}

/**
 * Acompanha o mover do daemon pelos eventos: guarda o destino enquanto `moving_to` vem preenchido; quando some e a conta
 * virou a de destino, devolve o aviso de sucesso; `session.move_failed` devolve o erro escrito pelo daemon.
 */
export function acompanharMover(visto: Record<string, string>, ev: PodiumEvent): { visto: Record<string, string>; aviso: string } {
  if (ev.type === "session.move_failed") {
    const { [ev.data.session_id]: _, ...resto } = visto;
    return { visto: resto, aviso: ev.data.error };
  }
  if (ev.type !== "session.updated") return { visto, aviso: "" };
  const s = ev.data;
  if (s.moving_to) return visto[s.id] === s.moving_to ? { visto, aviso: "" } : { visto: { ...visto, [s.id]: s.moving_to }, aviso: "" };
  const alvo = visto[s.id];
  if (!alvo) return { visto, aviso: "" };
  const { [s.id]: _, ...resto } = visto;
  return { visto: resto, aviso: s.account === alvo && s.status !== "encerrada" ? `“${s.title}” voltou na conta ${alvo}.` : "" };
}

/**
 * Depois de uma queda do SSE o `session.move_failed` pode ter se perdido: confere o mover que estava em curso contra as
 * sessões recarregadas. Terminou na conta de destino: avisa o sucesso; ainda em curso: segue acompanhando; terminou em
 * outra conta (falha perdida): diz que não deu para confirmar, em vez de ficar calado.
 */
export function conferirMoverAposReconexao(visto: Record<string, string>, sessoes: Session[]): { visto: Record<string, string>; aviso: string } {
  const avisos: string[] = [];
  const novo: Record<string, string> = {};
  for (const [id, alvo] of Object.entries(visto)) {
    const s = sessoes.find((x) => x.id === id);
    if (!s) continue; // sumiu da lista: nada a dizer
    if (s.moving_to) {
      novo[id] = s.moving_to;
      continue;
    }
    if (s.account === alvo && s.status !== "encerrada") avisos.push(`“${s.title}” voltou na conta ${alvo}.`);
    else avisos.push(`Perdi a conexão durante a troca de conta de “${s.title}” e não sei se deu certo: ela está na conta ${s.account}${s.status === "encerrada" ? " (encerrada: veja o Histórico)" : ""}. Confira e tente de novo se precisar.`);
  }
  return { visto: novo, aviso: avisos.join(" ") };
}

/** Conferência final antes de chamar o daemon (a tela pode estar velha): "" se pode seguir com este destino. */
export function motivoDoDestino(s: Pick<Session, "account" | "agent">, destino: Account | undefined): string {
  if (!destino) return "Escolha a conta de destino.";
  if (destino.id === s.account) return "É a conta atual da sessão: escolha outra.";
  if (destino.provider !== PROVEDOR_DO_AGENTE[s.agent]) return motivoIncompativel(destino, s.agent);
  return "";
}

/** Resultado de mover de conta para o aviso do app. `encerrouSemRetomar`: a sessão foi encerrada mas a retomada falhou (vai ao Histórico). */
export function textoFalhaAoMover(opts: { titulo: string; destino: string; encerrouSemRetomar: boolean; erro: string; cota: boolean }): string {
  const alvo = contaCurta(opts.destino) || opts.destino;
  const cota = opts.cota ? " A conta está sem cota agora; tente de novo quando renovar." : "";
  if (opts.encerrouSemRetomar)
    return `Encerrei “${opts.titulo}”, mas não consegui retomar na conta ${alvo}. ${opts.erro}${cota} Ela está no Histórico: retome de lá.`.replace(/\s+/g, " ").trim();
  return `Não consegui mover “${opts.titulo}” para a conta ${alvo}. ${opts.erro}${cota}`.replace(/\s+/g, " ").trim();
}
