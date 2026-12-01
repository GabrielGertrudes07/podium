// Formatação de dinheiro e tokens num só lugar (interface em português do Brasil).
// O app nunca recalcula custo: só apresenta o que a API devolve, arredondado aqui.

/** Arredonda para `casas` casas, meio para cima, sem o erro de ponto flutuante de toFixed (1,005 → 1,01). */
export function roundHalfUp(n: number, casas: number): number {
  if (!Number.isFinite(n)) return 0;
  const s = String(Math.abs(n));
  const r = s.includes("e")
    ? Math.round(Math.abs(n) * 10 ** casas) / 10 ** casas // notação científica (valores minúsculos ou enormes)
    : Number(Math.round(Number(s + "e" + casas)) + "e-" + casas);
  return n < 0 ? -r : r;
}

/** "1234567" → "1.234.567" (separador de milhar do pt-BR). */
function milhar(inteiro: string): string {
  return inteiro.replace(/\B(?=(\d{3})+(?!\d))/g, ".");
}

/** US$ 6.496,15 (duas casas, vírgula decimal, ponto de milhar). */
export function formatUsd(n: number): string {
  const r = roundHalfUp(n, 2);
  const [i, d] = Math.abs(r).toFixed(2).split(".");
  return (r < 0 ? "-" : "") + "US$ " + milhar(i!) + "," + d;
}

function semZeros(v: number, casas: number): string {
  const t = roundHalfUp(v, casas).toFixed(casas);
  return (t.includes(".") ? t.replace(/0+$/, "").replace(/\.$/, "") : t).replace(".", ",");
}

/** Tokens legíveis: 950 → "950", 12400 → "12,4 mil", 412000 → "412 mil", 1240000 → "1,24 mi". */
export function formatTokens(n: number): string {
  const v = Math.max(0, Math.round(Number.isFinite(n) ? n : 0));
  if (v < 1000) return String(v);
  const mil = v / 1000;
  const milR = mil < 100 ? roundHalfUp(mil, 1) : roundHalfUp(mil, 0);
  if (milR < 1000) return semZeros(milR, mil < 100 ? 1 : 0) + " mil";
  const mi = semZeros(roundHalfUp(v / 1_000_000, 2), 2);
  return mi.replace(/^\d+/, (i) => i.replace(/\B(?=(\d{3})+(?!\d))/g, ".")) + " mi";
}

/** 63.6 → "64%". */
export function formatPct(p: number): string {
  return Math.round(Number.isFinite(p) ? p : 0) + "%";
}
