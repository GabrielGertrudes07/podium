// Teto diário de gasto: só aviso visual, nunca bloqueia nada (decisão do dono, plano 11).
// O valor vem de configuração local do cliente; não há endpoint.

const KEY = "podium.cap_usd";

export type BudgetLevel = "sem_teto" | "ok" | "atencao" | "estourado";

/** `cap` ausente ou ≤ 0 = sem teto = sem aviso. 80% ou mais = atenção; 100% ou mais = estourado. */
export function budgetLevel(spentUsd: number, cap: number | null): BudgetLevel {
  if (cap === null || !(cap > 0)) return "sem_teto";
  const pct = spentUsd / cap;
  if (pct >= 1) return "estourado";
  if (pct >= 0.8) return "atencao";
  return "ok";
}

export function budgetPct(spentUsd: number, cap: number | null): number {
  return cap !== null && cap > 0 ? (spentUsd / cap) * 100 : 0;
}

/** Nunca configurado = sem teto (plano 56: o US$ 600 era uma escolha do dono, não de quem instala); texto vazio = "sem teto". */
export function readCap(storage: Pick<Storage, "getItem"> = localStorage): number | null {
  const v = storage.getItem(KEY);
  if (v === null) return null;
  const n = Number(v.replace(",", "."));
  return v.trim() !== "" && Number.isFinite(n) && n > 0 ? n : null;
}

/** Texto do campo do teto: vazio = sem teto (válido); número > 0 = teto; qualquer outra coisa = inválido. */
export function parseCap(text: string): { ok: true; value: number | null } | { ok: false } {
  const t = text.trim();
  if (t === "") return { ok: true, value: null };
  const n = Number(t.replace(",", "."));
  return Number.isFinite(n) && n > 0 ? { ok: true, value: n } : { ok: false };
}

export function saveCap(text: string, storage: Pick<Storage, "setItem"> = localStorage): number | null {
  const n = Number(text.trim().replace(",", "."));
  const ok = text.trim() !== "" && Number.isFinite(n) && n > 0;
  storage.setItem(KEY, ok ? String(n) : "");
  return ok ? n : null;
}

// ---- período do Dashboard: atalhos + qualquer número de 1 a 90 dias (o daemon só aceita ?days=N), lembrado entre aberturas
export const DAY_OPTIONS = [1, 7, 30, 90] as const;
export type DayOption = number;
export const DIAS_MIN = 1;
export const DIAS_MAX = 90;
const DAYS_KEY = "podium.cost_days";

/** Dias válidos (inteiro de 1 a 90) ou null. */
export function parseDias(text: string): number | null {
  const t = text.trim();
  if (!/^\d+$/.test(t)) return null;
  const n = Number(t);
  return n >= DIAS_MIN && n <= DIAS_MAX ? n : null;
}

/** "Este mês": do dia 1 até hoje, no fuso de São Paulo (o mesmo dia local do daemon). */
export function diasDoMes(agora: Date = new Date()): number {
  const dia = new Intl.DateTimeFormat("pt-BR", { timeZone: "America/Sao_Paulo", day: "numeric" }).format(agora);
  return Math.min(DIAS_MAX, Math.max(DIAS_MIN, Number(dia)));
}

export function rotuloDias(n: number): string {
  return n === 1 ? "Hoje" : `${n} dias`;
}

export function readDays(storage: Pick<Storage, "getItem"> = localStorage): DayOption {
  return parseDias(storage.getItem(DAYS_KEY) ?? "") ?? 30;
}
export function saveDays(n: DayOption, storage: Pick<Storage, "setItem"> = localStorage) {
  storage.setItem(DAYS_KEY, String(n));
}
