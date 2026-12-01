// Regras puras do layout de celular (plano 09). Sem React, testáveis.
import type { Session, SessionStatus } from "@contrato/types";
import type { SessionMap } from "./sessions";

const PESO: Record<SessionStatus, number> = { precisa_voce: 0, ativa: 1, parada: 2, encerrada: 3 };

/** "Precisa de você" primeiro, depois ativas, paradas e encerradas; dentro de cada grupo a mais recente primeiro. */
export function ordenaParaCelular(map: SessionMap): Session[] {
  return Object.values(map).sort((a, b) => PESO[a.status] - PESO[b.status] || (a.updated_at < b.updated_at ? 1 : a.updated_at > b.updated_at ? -1 : a.id < b.id ? -1 : 1));
}

export const RISCO_TOQUE_MINIMO = 44;

/** Chave de rolagem do chat: só segue o fim se o dono já estava perto dele. */
export function pertoDoFim(el: { scrollHeight: number; scrollTop: number; clientHeight: number }, folga = 80): boolean {
  return el.scrollHeight - el.scrollTop - el.clientHeight <= folga;
}
