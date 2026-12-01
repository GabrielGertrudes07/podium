// Lógica pura do campo "Pasta do projeto" (plano 12, item B): completar como no terminal.
import type { FsCompleteItem } from "@contrato/types";

/** O daemon só entende caminho que começa por `~` ou `/`. */
export function caminhoValido(v: string): boolean {
  return v === "~" || v.startsWith("~/") || v.startsWith("/");
}

/** Separa o texto digitado em "pasta até a última barra" e "trecho que está sendo digitado". */
export function separar(v: string): { base: string; frag: string } {
  const i = v.lastIndexOf("/");
  if (i < 0) return { base: v, frag: "" }; // "~" sozinho: a base é o próprio "~"
  return { base: v.slice(0, i + 1), frag: v.slice(i + 1) };
}

/** Prefixo em comum (diferenciando maiúsculas) entre os nomes; vazio se não há nome. */
export function prefixoComum(nomes: string[]): string {
  if (nomes.length === 0) return "";
  let p = nomes[0];
  for (const n of nomes.slice(1)) {
    let i = 0;
    while (i < p.length && i < n.length && p[i] === n[i]) i++;
    p = p.slice(0, i);
  }
  return p;
}

/** Texto novo do campo ao escolher `nome`: mantém o que o dono digitou até a última barra e entra na pasta. */
export function entrarEm(v: string, nome: string): string {
  const { base } = separar(v === "~" ? "~/" : v);
  return base + nome + "/";
}

/**
 * Tab no terminal: completa o que for inequívoco. Devolve o novo texto, ou `null` quando não há progresso
 * (várias opções sem prefixo maior em comum): aí quem chama destaca a primeira da lista.
 */
export function completarTab(v: string, itens: FsCompleteItem[]): string | null {
  if (itens.length === 0) return null;
  if (itens.length === 1) return entrarEm(v, itens[0].name);
  const { base, frag } = separar(v === "~" ? "~/" : v);
  const comum = prefixoComum(itens.map((i) => i.name));
  return comum.length > frag.length ? base + comum : null;
}

/** Pastas ocultas só entram quando o trecho digitado já começa por ponto. */
export function querOcultas(v: string): boolean {
  return separar(v).frag.startsWith(".");
}
