// Espaço (plano 36): pula para a próxima sessão que precisa do dono. Ordem: precisa_voce primeiro, depois parada não lida;
// dentro de cada grupo, quem espera há mais tempo vem antes; cíclico a partir da sessão atual.
import type { Session } from "@contrato/types";

/** Sessão -> marcador da última vez que o dono a viu parada. */
export type Lidas = Record<string, string>;

const KEY = "podium.lidas";

/** Instante em que a sessão entrou no estado atual (parou ou passou a esperar); `updated_at` se o daemon não informa. */
export function marcador(s: Pick<Session, "stopped_at" | "updated_at">): string {
  return s.stopped_at || s.updated_at;
}

const t = (iso: string) => Date.parse(iso) || 0;

/** Parada que o dono ainda não viu desde que parou. Voltar a parar de novo a torna não lida outra vez. */
export function naoLida(s: Session, lidas: Lidas): boolean {
  if (s.status !== "parada" || s.stopped_reason === "background") return false; // esperando segundo plano é trabalho (plano 62)
  const visto = lidas[s.id];
  return visto === undefined || t(marcador(s)) > t(visto);
}

/** Plano 43: devolve a sessão à fila (marcador mais antigo que qualquer parada: `naoLida` vira verdadeiro até o dono vê-la de novo). */
export function marcarNaoLida(l: Lidas, id: string) {
  l[id] = "";
}

const ehExecutora = (s: Session) => s.parent_id !== null && !s.orphan;

/** Quem precisa do dono: a que espera (inclusive executora) e a parada não lida (executora parada não: a orquestradora confere). */
function precisa(s: Session, lidas: Lidas): 0 | 1 | null {
  if (s.status === "precisa_voce") return 0;
  if (!ehExecutora(s) && naoLida(s, lidas)) return 1;
  return null;
}

export function filaQuePrecisa(sessoes: Session[], lidas: Lidas): Session[] {
  return sessoes
    .map((s) => ({ s, g: precisa(s, lidas) }))
    .filter((x): x is { s: Session; g: 0 | 1 } => x.g !== null)
    .sort((x, y) => x.g - y.g || t(marcador(x.s)) - t(marcador(y.s)) || x.s.id.localeCompare(y.s.id))
    .map((x) => x.s);
}

/** A próxima depois de `atualId` (dá a volta); sem atual na fila, a primeira; `null` se ninguém precisa. */
export function proximaQuePrecisa(sessoes: Session[], atualId: string | null, lidas: Lidas): Session | null {
  const fila = filaQuePrecisa(sessoes, lidas);
  if (fila.length === 0) return null;
  const i = fila.findIndex((s) => s.id === atualId);
  return fila[(i + 1) % fila.length] ?? null;
}

/** `null` na primeira abertura deste cliente (nunca gravou): quem chama usa o que já está parado como base lida. */
export function lerLidas(): Lidas | null {
  try {
    const raw = localStorage.getItem(KEY);
    if (!raw) return null;
    const v = JSON.parse(raw) as unknown;
    return v && typeof v === "object" ? (v as Lidas) : null;
  } catch {
    return null;
  }
}

export function gravarLidas(l: Lidas) {
  try {
    localStorage.setItem(KEY, JSON.stringify(l));
  } catch {
    /* sem storage: a lista de não lidas só vale até fechar o app */
  }
}
