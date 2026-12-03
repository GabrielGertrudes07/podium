// Textos e números do Dashboard de custo (plano 270), sem React (testável).

/** "1 dia" / "30 dias": a única forma de escrever uma quantidade de dias no Dashboard (nunca "1 dias"). */
export function diasTexto(n: number): string {
  return n === 1 ? "1 dia" : `${n} dias`;
}

/** Fim de frase para o período: "hoje" (1 dia) ou "nos últimos 30 dias". */
export function periodoFrase(n: number): string {
  return n === 1 ? "hoje" : `nos últimos ${n} dias`;
}

const USD_EIXO = new Intl.NumberFormat("pt-BR", { minimumFractionDigits: 0, maximumFractionDigits: 2 });

/** Rótulo curto do eixo Y em US$: "US$ 40", "US$ 2,5", "US$ 0,25" (o tooltip traz o valor com centavos). */
export function usdEixo(v: number): string {
  return `US$ ${USD_EIXO.format(v)}`;
}

const DIA_SP = new Intl.DateTimeFormat("en-CA", { timeZone: "America/Sao_Paulo", year: "numeric", month: "2-digit", day: "2-digit" });

/** Data de hoje no fuso de São Paulo, "AAAA-MM-DD" (o mesmo dia local que o daemon usa em `by_day`). */
export function hojeEmSaoPaulo(agora: Date = new Date()): string {
  return DIA_SP.format(agora);
}

/** Percentual inteiro de `parte` em `total` (0 quando não há total). */
export function pctDe(parte: number, total: number): number {
  return total > 0 ? Math.round((parte / total) * 100) : 0;
}

/**
 * Tom do número do cartão: a cor só tem significado (plano 270). "neutro" é o padrão; "atencao" (wait-text) e
 * "alerta" (err) sempre vêm com texto e ícone junto, nunca só a cor.
 */
export type Tom = "neutro" | "atencao" | "alerta";

/** Contexto regravado (cache frio) a partir de 10% do gasto do período merece atenção. */
export const LIMIAR_REGRAVADO_PCT = 10;

/** O que o cartão "ao longo do tempo" mostra em 2 dias ou mais: gasto em US$ (padrão) ou tokens. Lembrado entre aberturas. */
export type Unidade = "usd" | "tokens";
export const UNIDADES: { id: Unidade; rotulo: string }[] = [
  { id: "usd", rotulo: "US$" },
  { id: "tokens", rotulo: "Tokens" },
];
const UNIDADE_KEY = "podium.dash_unidade";
export function readUnidade(storage: Pick<Storage, "getItem"> = localStorage): Unidade {
  try {
    return storage.getItem(UNIDADE_KEY) === "tokens" ? "tokens" : "usd";
  } catch {
    return "usd";
  }
}
export function saveUnidade(u: Unidade, storage: Pick<Storage, "setItem"> = localStorage) {
  try {
    storage.setItem(UNIDADE_KEY, u);
  } catch {
    /* sem armazenamento: a escolha só não é lembrada */
  }
}
