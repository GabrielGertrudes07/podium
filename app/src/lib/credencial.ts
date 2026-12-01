// Segredos no Podium: regras puras do cartão de credencial. O valor digitado nunca passa por aqui (nem por rascunho, localStorage,
// URL ou mensagem): só nomes de serviço e variáveis, que o daemon valida de novo.
import type { CredencialPedido, QueueItem } from "@contrato/types";

export const RE_SERVICO = /^[a-z0-9][a-z0-9_-]*$/;
export const RE_VARIAVEL = /^[A-Z][A-Z0-9_]*$/;
export const MAX_VARIAVEIS = 10;

export function ehCredencial(it: QueueItem): boolean {
  return it.kind === "credencial";
}

/** O pedido guardado no `command` do item (JSON escrito pelo daemon). Qualquer coisa fora do formato vira null: nada é interpretado. */
export function lerPedido(it: QueueItem): CredencialPedido | null {
  if (!ehCredencial(it)) return null;
  try {
    const p = JSON.parse(it.command) as Partial<CredencialPedido>;
    if (typeof p.servico !== "string" || !Array.isArray(p.variaveis) || !p.variaveis.every((v) => typeof v === "string")) return null;
    return { servico: p.servico, variaveis: p.variaveis, motivo: typeof p.motivo === "string" ? p.motivo : "" };
  } catch {
    return null;
  }
}

export function servicoValido(s: string): boolean {
  return s.length > 0 && s.length <= 64 && RE_SERVICO.test(s);
}

export function variavelValida(v: string): boolean {
  return v.length > 0 && v.length <= 64 && RE_VARIAVEL.test(v);
}

/** Problema do formulário antes de enviar (sem citar valor). "" = pode enviar. */
export function problemaDoFormulario(servico: string, nomes: string[], valores: Record<string, string>): string {
  if (!servicoValido(servico)) return "Serviço: letras minúsculas, números, - e _ (ex.: loja).";
  if (nomes.length === 0 || nomes.length > MAX_VARIAVEIS) return "Informe de 1 a 10 variáveis.";
  const vistos = new Set<string>();
  for (const n of nomes) {
    if (!variavelValida(n)) return `Nome de variável inválido: use MAIÚSCULAS, números e _ (ex.: LOJA_TOKEN).`;
    if (vistos.has(n)) return `Variável repetida: ${n}.`;
    vistos.add(n);
    const v = valores[n] ?? "";
    if (v === "") return `Preencha o valor de ${n}.`;
    if (/[\r\n\0]/.test(v)) return `O valor de ${n} tem quebra de linha: cole só a chave, numa linha.`;
  }
  return "";
}

/** A linha que fica no chat (e que o compositor recebe) depois de salvar: sem valor. */
export function linhaSalva(servico: string, caminho: string, nomes: string[]): string {
  return `Credencial ${servico} salva em ${caminho} (variáveis: ${nomes.join(", ")}).`;
}
