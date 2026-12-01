// Plano 86 (I): peças puras da barra de ações embaixo de cada resposta do assistente: hora relativa, texto para ouvir e a
// marca "Gostei / Não gostei". A marca fica SÓ neste dispositivo (localStorage): nada é enviado ao daemon nem a ninguém.

const FUSO = "America/Sao_Paulo";

/** Dia do calendário em São Paulo, como número comparável (AAAAMMDD → dias desde uma época fixa). */
function diaSP(t: Date): number {
  const p = new Intl.DateTimeFormat("en-CA", { timeZone: FUSO, year: "numeric", month: "2-digit", day: "2-digit" }).format(t); // AAAA-MM-DD
  const [a, m, d] = p.split("-").map(Number);
  return Math.floor(Date.UTC(a, m - 1, d) / 86_400_000);
}

/** "agora", "há 5 min", "há 3 h", "ontem", "anteontem", "há 4 dias" (até 6) e depois a data "12/11/2026". Vazio se o carimbo é inválido. */
export function horaRelativa(ts: string, agora: Date = new Date()): string {
  const t = new Date(ts);
  if (Number.isNaN(t.getTime())) return "";
  const seg = Math.max(0, Math.floor((agora.getTime() - t.getTime()) / 1000));
  if (seg < 60) return "agora";
  const min = Math.floor(seg / 60);
  if (min < 60) return `há ${min} min`;
  const dias = diaSP(agora) - diaSP(t);
  if (dias <= 0) return `há ${Math.floor(min / 60)} h`; // no mesmo dia do calendário
  if (dias === 1) return "ontem";
  if (dias === 2) return "anteontem";
  if (dias <= 6) return `há ${dias} dias`;
  return new Intl.DateTimeFormat("pt-BR", { timeZone: FUSO, day: "2-digit", month: "2-digit", year: "numeric" }).format(t);
}

/** Data e hora exatas na hora de São Paulo (para o tooltip): "30/11/2026 14:05". */
export function horaExata(ts: string): string {
  const t = new Date(ts);
  if (Number.isNaN(t.getTime())) return "";
  return new Intl.DateTimeFormat("pt-BR", { timeZone: FUSO, day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" }).format(t).replace(",", "");
}

/** Hora do relógio em São Paulo, "14:05". */
function horaDoDia(t: Date): string {
  return new Intl.DateTimeFormat("pt-BR", { timeZone: FUSO, hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).format(t);
}

/**
 * Texto ao lado do "há 5 min" (pedido do dono 30/11): a hora exata. No mesmo dia só "14:05"; em outro dia "29/11 14:05"
 * (com a data curta, porque "ontem"/"há 3 dias" não diz a hora). Passou de 6 dias, o relativo já é a data: só "14:05".
 * Vazio se o carimbo é inválido.
 */
export function horaAoLado(ts: string, agora: Date = new Date()): string {
  const t = new Date(ts);
  if (Number.isNaN(t.getTime())) return "";
  const dias = diaSP(agora) - diaSP(t);
  if (dias <= 0 || dias > 6) return horaDoDia(t);
  const dia = new Intl.DateTimeFormat("pt-BR", { timeZone: FUSO, day: "2-digit", month: "2-digit" }).format(t);
  return `${dia} ${horaDoDia(t)}`;
}

/** Markdown → texto corrido para a voz do sistema: sem cercas de código, sem símbolos de formatação, links só com o texto. */
export function textoParaFala(md: string): string {
  return md
    .replace(/```[\s\S]*?```/g, " (trecho de código) ")
    .replace(/`([^`]+)`/g, "$1")
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
    .replace(/^\s{0,3}#{1,6}\s+/gm, "")
    .replace(/^\s*[-*+]\s+/gm, "")
    .replace(/^\s*>\s?/gm, "")
    .replace(/(\*\*|__|\*|_|~~)/g, "")
    .replace(/\|/g, " ")
    .replace(/\n{2,}/g, ". ")
    .replace(/\s+/g, " ")
    .trim();
}

export type Marca = "gostei" | "nao";
const CHAVE = "podium.chat.marcas.v1";
const MAX_MARCAS = 2000;

function ler(storage?: Storage): Record<string, Marca> {
  try {
    const o = JSON.parse((storage ?? localStorage).getItem(CHAVE) ?? "{}");
    return typeof o === "object" && o !== null && !Array.isArray(o) ? (o as Record<string, Marca>) : {};
  } catch {
    return {};
  }
}

export function marcaDe(id: string, storage?: Storage): Marca | null {
  const m = ler(storage)[id];
  return m === "gostei" || m === "nao" ? m : null;
}

/** Alterna: apertar a marca que já está ligada a desliga; apertar a outra troca. Devolve a marca resultante. Só localStorage. */
export function alternarMarca(id: string, quer: Marca, storage?: Storage): Marca | null {
  const mapa = ler(storage);
  const nova = mapa[id] === quer ? null : quer;
  if (nova) mapa[id] = nova;
  else delete mapa[id];
  const chaves = Object.keys(mapa);
  for (const k of chaves.slice(0, Math.max(0, chaves.length - MAX_MARCAS))) delete mapa[k]; // as mais antigas saem primeiro
  try {
    (storage ?? localStorage).setItem(CHAVE, JSON.stringify(mapa));
  } catch {
    // armazenamento cheio ou bloqueado: a marca só não persiste
  }
  return nova;
}
