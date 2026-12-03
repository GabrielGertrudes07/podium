import type { Funcionario, FuncionarioExecucao, FuncionarioGatilho } from "@contrato/types";

/** Gatilho da execução em palavras (o daemon manda o código). */
export const ROTULO_GATILHO: Record<FuncionarioGatilho, string> = { agenda: "Agenda", manual: "Manual", teste: "Teste", recuperacao: "Recuperação" };

/** Script roda um comando seu: não usa IA nem gasta cota (daemon: `usaClaude` só para analista e leitor). */
export function usaIA(f: Funcionario): boolean {
  return f.tipo !== "script";
}

/** Troca a pasta pessoal (/Users/nome ou /home/nome) por ~, em qualquer ponto do texto (comando com caminhos no meio). */
export function encurtarCaminho(t: string | undefined): string {
  return (t ?? "").replace(/(^|[\s'"=:])\/(?:Users|home)\/[^/\s'"]+(?=\/|$|[\s'"])/g, "$1~");
}

/** Duração de uma execução terminada: "38 s", "4 min", "1 h 05 min". Vazio se ainda não terminou. */
export function duracaoExec(e: Pick<FuncionarioExecucao, "iniciou_em" | "terminou_em">): string {
  if (!e.iniciou_em || !e.terminou_em) return "";
  return duracaoTexto((new Date(e.terminou_em).getTime() - new Date(e.iniciou_em).getTime()) / 1000);
}

/** Segundos em texto curto: "38 s", "4 min", "1 h 05 min". */
export function duracaoTexto(s: number): string {
  if (!Number.isFinite(s) || s < 0) return "";
  if (s < 60) return `${Math.max(1, Math.round(s))} s`;
  const min = Math.round(s / 60);
  if (min < 60) return `${min} min`;
  return `${Math.floor(min / 60)} h ${String(min % 60).padStart(2, "0")} min`;
}

/**
 * Alerta de gasto sem limite. Só para quem usa IA (script não gasta cota). Sem teto por execução, uma execução sozinha não tem
 * limite; sem teto do mês nem do dia, o mês não tem limite. `null` = está coberto.
 */
export function alertaTeto(f: Funcionario): { titulo: string; texto: string } | null {
  if (!usaIA(f) || f.estado === "aposentado") return null;
  if (f.teto_execucao_usd <= 0) return { titulo: "Sem teto por execução.", texto: "Este agente usa IA e uma execução sozinha pode gastar sem limite." };
  if (f.teto_mes_usd <= 0 && f.teto_dia_usd <= 0) return { titulo: "Sem teto do mês.", texto: "Este agente usa IA e o gasto dele no mês não tem limite." };
  return null;
}

/** Texto corrido de um markdown, para a prévia (sem títulos, marcadores, ênfase nem links); linhas viram " · ". */
export function previaTexto(md: string, max = 280): string {
  const t = md
    .replace(/```[\s\S]*?```/g, "\n")
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/^\s{0,3}(#{1,6}|[-*+]|\d+\.|>)\s+/gm, "")
    .replace(/[*_`~]/g, "")
    .split("\n")
    .map((l) => l.replace(/\s+/g, " ").trim())
    .filter(Boolean)
    .join(" · ");
  return t.length > max ? t.slice(0, max - 1).trimEnd() + "…" : t;
}
