// Helpers puros sobre as contas (sem React, testáveis). Regras do plano 03: o dono escolhe a conta; nada é sugerido.
import type { Account, Agent, Provider, QuotaWindow } from "@contrato/types";

/** Provedor que cada agente usa (docs/API.md: claude ↔ anthropic, codex ↔ openai). */
export const PROVEDOR_DO_AGENTE: Record<Agent, Provider> = { claude: "anthropic", codex: "openai" };

export const AGENTE_ROTULO: Record<Agent, string> = { claude: "Claude Code", codex: "Codex" };

export const PROVEDOR_ROTULO: Record<Provider, string> = { anthropic: "Anthropic", openai: "OpenAI" };

/**
 * Sem horário: null (plano 80: janela sem reinício) ou data anterior a 2000 (daemon antigo usava 1970-01-01 para "sem leitura").
 * updated_at ainda usa a convenção de 1970 para "nunca houve leitura".
 */
export function semData(iso: string | null | undefined): boolean {
  if (iso == null) return true;
  const t = Date.parse(iso);
  return Number.isNaN(t) || t < Date.UTC(2000, 0, 1);
}

/**
 * Plano 80: a conta TEM leitura, mas esta janela não tem horário de reinício (o provedor informa assim a janela de 5 h sem uso).
 * A tela diz "sem janela ativa" em vez de "sem dado" (que é para conta sem leitura nenhuma).
 */
export function semJanelaAtiva(a: Account, w: QuotaWindow): boolean {
  return w.resets_at == null && !semData(a.updated_at);
}

/** Conta sem nenhuma leitura de cota (ex.: OpenAI): não há barra para mostrar. */
export function semLeituraDeCota(a: Account): boolean {
  return semData(a.updated_at) && semData(a.window_5h.resets_at) && semData(a.window_7d.resets_at);
}

export function minutosDesde(iso: string, agora: Date): number {
  return Math.max(0, Math.round((agora.getTime() - Date.parse(iso)) / 60_000));
}

/** "há 3 min", "há 2 h". */
export function haQuanto(min: number): string {
  if (min < 1) return "agora há pouco";
  if (min < 60) return `há ${min} min`;
  const h = Math.floor(min / 60);
  return h < 24 ? `há ${h} h` : `há ${Math.floor(h / 24)} d`;
}

/** Reset na hora de São Paulo (a tela nunca mostra UTC). Vazio se não há dado. */
export function resetEmSP(iso: string | null | undefined): string {
  if (iso == null || semData(iso)) return "";
  return new Intl.DateTimeFormat("pt-BR", {
    timeZone: "America/Sao_Paulo",
    weekday: "short",
    day: "2-digit",
    month: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  }).format(new Date(iso));
}

/** Só a hora (HH:MM) do reset, em São Paulo. Vazio se não há dado. */
export function resetHoraSP(iso: string | null | undefined): string {
  if (iso == null || semData(iso)) return "";
  return new Intl.DateTimeFormat("pt-BR", { timeZone: "America/Sao_Paulo", hour: "2-digit", minute: "2-digit" }).format(new Date(iso));
}

/** Motivo de a conta não servir ao agente escolhido; "" se serve. */
export function motivoIncompativel(a: Account, agent: Agent): string {
  if (a.provider === PROVEDOR_DO_AGENTE[agent]) return "";
  return `${AGENTE_ROTULO[agent]} usa conta ${PROVEDOR_ROTULO[PROVEDOR_DO_AGENTE[agent]]}; esta é ${PROVEDOR_ROTULO[a.provider]}.`;
}

export function clampPct(n: number): number {
  return Math.min(100, Math.max(0, Math.round(n)));
}

export type FaixaUso = "normal" | "atencao" | "critico";

/** Faixa de uso de uma janela de cota: ≥ 95% crítico, ≥ 85% atenção (a tela sempre escreve o texto junto da cor). */
export function faixaUso(pct: number): FaixaUso {
  if (pct >= 95) return "critico";
  if (pct >= 85) return "atencao";
  return "normal";
}

/** Nome curto da conta para o cartão da sessão: sem o domínio do e-mail ("ana-silva@example.com" → "ana-silva"). */
export function contaCurta(conta: string | null | undefined): string {
  return (conta ?? "").split("@")[0].trim();
}

/** Plano 72: o que a tela diz sobre a cota sem leitura nova, com a ação certa. pedeLogin = o botão "Fazer login" vira o principal. */
export interface MotivoDaCota {
  texto: string;
  pedeLogin: boolean;
}

/** Texto da cota por motivo (quota_reason). null = cota boa, nada a dizer. Daemon antigo (sem quota_reason) cai nos textos de antes. */
export function motivoDaCota(a: Account, agora: Date): MotivoDaCota | null {
  const temDado = !semData(a.updated_at);
  const deQuando = temDado ? ` Mostrando o dado de ${haQuanto(minutosDesde(a.updated_at, agora))}.` : "";
  // Sem login, o motivo do daemon (no_reading do Codex) importa menos que a ação: entrar na conta.
  const reason = a.login === "logged_out" && a.quota_reason === "no_reading" ? "no_login" : a.quota_reason;
  switch (reason) {
    case "renewing_login":
      return { texto: "O login venceu porque a conta ficou parada; o Podium está renovando sozinho. Leva alguns segundos.", pedeLogin: false };
    case "login_expired":
      return { texto: "O login desta conta expirou e não deu para renovar sozinho. Use «Fazer login» para entrar de novo.", pedeLogin: true };
    case "login_invalid":
      return { texto: "O provedor recusou o login desta conta. Use «Fazer login» para entrar de novo.", pedeLogin: true };
    case "no_login":
      return { texto: "Esta conta ainda não tem login. Use «Fazer login» para entrar.", pedeLogin: true };
    case "login_incomplete":
      return { texto: "O login desta conta está incompleto: o Keychain tem o item da conta, mas sem a credencial de acesso. Use «Fazer login» para entrar de novo.", pedeLogin: true };
    case "rate_limited":
      return { texto: `O provedor pediu um intervalo nas consultas de uso; tento de novo em alguns minutos.${deQuando}`, pedeLogin: false };
    case "unavailable":
      return { texto: `O provedor não respondeu agora; tento de novo em alguns minutos.${deQuando}`, pedeLogin: false };
    case "no_reading":
      return a.provider === "openai"
        ? { texto: "O Codex ainda não registrou o uso desta conta. Ele aparece depois da primeira resposta numa sessão com ela.", pedeLogin: false }
        : { texto: "Ainda sem leitura do uso desta conta; aparece em instantes.", pedeLogin: false };
    case "stale":
      return { texto: `A última leitura do Codex é de uma janela que já virou; atualiza na próxima sessão com esta conta.${deQuando}`, pedeLogin: false };
  }
  // Daemon anterior ao plano 72 (sem motivo): os textos de antes; sem leitura nenhuma, quem mostra é a tela ("Sem dado de cota").
  if (a.quota_status !== "degradada" || !temDado) return null;
  return { texto: `Dado em cache de ${haQuanto(minutosDesde(a.updated_at, agora))}: o provedor não respondeu agora.`, pedeLogin: false };
}
