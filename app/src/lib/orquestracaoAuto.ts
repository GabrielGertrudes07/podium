// Plano 58: o ajuste "Orquestração automática" e o selo de motivo, vistos pelo app (sem React, testável).
import type { OrquestracaoAutoModo, Session } from "@contrato/types";

export interface ModoOrquestracao {
  id: OrquestracaoAutoModo;
  rotulo: string;
  descricao: string;
}

export const MODOS_ORQUESTRACAO: readonly ModoOrquestracao[] = [
  { id: "ligada", rotulo: "Ligada", descricao: "A sessão decide sozinha e vira orquestradora quando o pedido pede várias frentes. Ela avisa no chat." },
  { id: "perguntar", rotulo: "Perguntar antes", descricao: "A sessão te pergunta (fila \"Precisa de você\") antes de virar orquestradora." },
  { id: "desligada", rotulo: "Desligada", descricao: "Só vira orquestradora a sessão que você marcar. Nenhuma sessão nova carrega o MCP sem isso." },
];

export function rotuloModo(m: OrquestracaoAutoModo): string {
  return MODOS_ORQUESTRACAO.find((x) => x.id === m)?.rotulo ?? m;
}

/** Aviso fixo: o ajuste vale só para sessões abertas depois da mudança (o MCP e a instrução entram na abertura do agente). */
export const AVISO_SO_NOVAS = "Vale para as sessões que você abrir daqui em diante; as já abertas continuam como estão.";

/** Motivo de a sessão ter virado orquestradora sozinha ("" = o dono a marcou, ou não é orquestradora). */
export function motivoOrquestradora(s: Pick<Session, "orchestrator" | "orchestrator_reason">): string {
  return s.orchestrator ? (s.orchestrator_reason ?? "").trim() : "";
}

/** Texto do selo "Orquestrando: <motivo>" ("" = sem selo). */
export function seloOrquestrando(s: Pick<Session, "orchestrator" | "orchestrator_reason">): string {
  const m = motivoOrquestradora(s);
  return m ? `Orquestrando: ${m}` : "";
}
