// Gráfico de linha de tokens do Dashboard (plano 39): o que cada filtro mostra, sem React (testável).
// Os números vêm prontos do daemon (`tokens_series`); aqui só se escolhe, agrupa e formata.
import type { CostTokenPoint, CostTokenSeries } from "@contrato/types";
import { corDaConta, nomeDaConta } from "./contaCusto";

export type ModoTokens = "tipo" | "conta" | "modelo";
export const MODOS_TOKENS: { id: ModoTokens; rotulo: string }[] = [
  { id: "tipo", rotulo: "Por tipo" },
  { id: "conta", rotulo: "Por conta" },
  { id: "modelo", rotulo: "Por modelo" },
];

const KEY = "podium.tokens_modo";
export function readModoTokens(storage: Pick<Storage, "getItem"> = localStorage): ModoTokens {
  try {
    const v = storage.getItem(KEY);
    return v === "conta" || v === "modelo" ? v : "tipo";
  } catch {
    return "tipo";
  }
}
export function saveModoTokens(m: ModoTokens, storage: Pick<Storage, "setItem"> = localStorage) {
  try {
    storage.setItem(KEY, m);
  } catch {
    /* sem armazenamento: o filtro só não é lembrado */
  }
}

export interface LinhaTokens {
  key: string;
  nome: string;
  cor: string;
  /** Um valor por ponto da série (zero onde não houve uso). */
  valores: number[];
  total: number;
  /** Traço tracejado: "Outros" (várias séries somadas), para a cor não ser a única pista. */
  tracejada?: boolean;
}

/** Máximo de linhas por filtro; o resto de conta/modelo vira "Outros" (mais de 6 linhas não se leem). */
export const MAX_LINHAS = 6;

/** Tipos, na ordem do filtro. Cores dos tokens do tema (AA nos dois temas, ver DESIGN.md). */
const TIPOS: { key: keyof CostTokenPoint["by_type"]; nome: string; cor: string }[] = [
  { key: "input", nome: "Novo (entrada)", cor: "hsl(var(--done))" },
  { key: "cache_read", nome: "Cache lido", cor: "hsl(var(--run))" },
  { key: "cache_write", nome: "Cache escrito", cor: "hsl(var(--wait))" },
  { key: "output", nome: "Saída", cor: "hsl(var(--primary))" },
];

/** "claude-opus-5-5" → "Opus"; "claude-haiku-5-5" → "Haiku"; modelo desconhecido fica com o próprio id. */
export function familiaDoModelo(id: string): string {
  const m = /opus|sonnet|haiku/i.exec(id);
  if (m) return m[0][0]!.toUpperCase() + m[0].slice(1).toLowerCase();
  return id;
}

const CORES_MODELO = ["--primary", "--run", "--wait", "--done", "--err"] as const;

function soma(p: CostTokenPoint): number {
  const t = p.by_type;
  return t.input + t.cache_read + t.cache_write + t.output;
}

/** Junta por chave (conta ou família), do que mais usou ao que menos usou; passando de MAX_LINHAS o resto vira "Outros". */
function agrupar(pontos: CostTokenPoint[], valor: (p: CostTokenPoint) => Record<string, number>, nomeDe: (k: string) => string, corDe: (k: string, ordem: string[]) => string): LinhaTokens[] {
  const porChave = new Map<string, number[]>();
  pontos.forEach((p, i) => {
    for (const [k, v] of Object.entries(valor(p))) {
      let arr = porChave.get(k);
      if (!arr) porChave.set(k, (arr = new Array<number>(pontos.length).fill(0)));
      arr[i]! += v;
    }
  });
  const linhas = [...porChave.entries()]
    .map(([key, valores]) => ({ key, valores, total: valores.reduce((a, b) => a + b, 0) }))
    .filter((l) => l.total > 0)
    .sort((a, b) => b.total - a.total || a.key.localeCompare(b.key));
  const ordem = linhas.map((l) => l.key);
  const out: LinhaTokens[] = linhas.slice(0, MAX_LINHAS).map((l) => ({ ...l, nome: nomeDe(l.key), cor: corDe(l.key, ordem) }));
  const resto = linhas.slice(MAX_LINHAS);
  if (resto.length > 0) {
    const valores = pontos.map((_, i) => resto.reduce((a, l) => a + l.valores[i]!, 0));
    out.push({ key: "_outros", nome: `Outros (${resto.length})`, cor: "hsl(var(--idle))", valores, total: valores.reduce((a, b) => a + b, 0), tracejada: true });
  }
  return out;
}

/** As linhas do gráfico para o filtro escolhido. `contas` traduz o id da conta em nome. Sem uso no período: lista vazia. */
export function linhasDe(modo: ModoTokens, serie: CostTokenSeries, contas: { id: string; name: string }[]): LinhaTokens[] {
  const pontos = serie.points;
  if (modo === "tipo") {
    const linhas = TIPOS.map((t) => {
      const valores = pontos.map((p) => p.by_type[t.key]);
      return { key: t.key, nome: t.nome, cor: t.cor, valores, total: valores.reduce((a, b) => a + b, 0) };
    });
    return linhas.some((l) => l.total > 0) ? linhas : [];
  }
  if (modo === "conta") {
    return agrupar(
      pontos,
      (p) => p.by_account,
      (k) => nomeDaConta(k, contas),
      corDaConta,
    );
  }
  // modelo: ids de modelo juntos por família (Opus, Sonnet, Haiku…)
  return agrupar(
    pontos,
    (p) => {
      const f: Record<string, number> = {};
      for (const [id, v] of Object.entries(p.by_model)) f[familiaDoModelo(id)] = (f[familiaDoModelo(id)] ?? 0) + v;
      return f;
    },
    (k) => k,
    (k, ordem) => `hsl(var(${CORES_MODELO[Math.max(0, ordem.indexOf(k)) % CORES_MODELO.length]}))`,
  );
}

export function totalDaSerie(serie: CostTokenSeries): number {
  return serie.points.reduce((a, p) => a + soma(p), 0);
}

/** Maior valor "redondo" (1, 2, 2,5, 5 × 10ⁿ) que cobre `max`: o teto do eixo Y. */
export function tetoDoEixo(max: number): number {
  if (!(max > 0)) return 1;
  const e = 10 ** Math.floor(Math.log10(max));
  for (const m of [1, 2, 2.5, 5, 10]) if (m * e >= max) return m * e;
  return 10 * e;
}

const DATA_RE = /^(\d{4})-(\d{2})-(\d{2})(?:T(\d{2}))?$/;
function partes(t: string): { a: number; m: number; d: number; h: number | null } | null {
  const r = DATA_RE.exec(t);
  return r ? { a: Number(r[1]), m: Number(r[2]), d: Number(r[3]), h: r[4] === undefined ? null : Number(r[4]) } : null;
}

/** Rótulo curto do eixo X: "28/11" (dia) ou "14h" (hora). */
export function rotuloEixo(t: string): string {
  const p = partes(t);
  if (!p) return t;
  return p.h === null ? `${String(p.d).padStart(2, "0")}/${String(p.m).padStart(2, "0")}` : `${String(p.h).padStart(2, "0")}h`;
}

const DIA_SEMANA = new Intl.DateTimeFormat("pt-BR", { weekday: "short", timeZone: "UTC" });

/**
 * Data do tooltip, já no fuso de São Paulo (o daemon manda o dia/hora local): "sáb., 28/11/2026" ou
 * "28/11/2026 · 14h–15h". O dia da semana sai de um Date em UTC ao meio-dia (sem deslocar por fuso).
 */
export function dataDoPonto(t: string): string {
  const p = partes(t);
  if (!p) return t;
  const data = `${String(p.d).padStart(2, "0")}/${String(p.m).padStart(2, "0")}/${p.a}`;
  if (p.h !== null) return `${data} · ${String(p.h).padStart(2, "0")}h–${String((p.h + 1) % 24).padStart(2, "0")}h`;
  return `${DIA_SEMANA.format(new Date(Date.UTC(p.a, p.m - 1, p.d, 12)))} ${data}`;
}
