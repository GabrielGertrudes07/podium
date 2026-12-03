// Rascunho do compositor do chat (plano 04): texto por sessão em localStorage (`podium:rascunho:<id>`), anexos só em memória.
// Tolerante: localStorage indisponível, cheio ou com JSON estragado nunca quebra o compositor (segue sem rascunho).
import type { ChatAnexo } from "@contrato/types";

export const PREFIXO_RASCUNHO = "podium:rascunho:";
export const VALIDADE_RASCUNHO_MS = 14 * 24 * 60 * 60 * 1000;

const chave = (sessionId: string) => PREFIXO_RASCUNHO + sessionId;

export function lerRascunho(sessionId: string): string {
  try {
    const bruto = localStorage.getItem(chave(sessionId));
    if (!bruto) return "";
    const v = JSON.parse(bruto) as { texto?: unknown };
    return typeof v.texto === "string" ? v.texto : "";
  } catch {
    return "";
  }
}

/** Texto vazio remove a chave. */
export function gravarRascunho(sessionId: string, texto: string, agora: Date = new Date()): void {
  try {
    if (texto === "") localStorage.removeItem(chave(sessionId));
    else localStorage.setItem(chave(sessionId), JSON.stringify({ texto, atualizado_em: agora.toISOString() }));
  } catch {
    /* sem rascunho; o compositor segue */
  }
}

export function apagarRascunho(sessionId: string): void {
  gravarRascunho(sessionId, "");
}

/**
 * Revisão do PR #160 (item 1): envio de texto em andamento por sessão (só memória). O daemon pode trocar a sessão DURANTE o POST
 * /messages (a mensagem vai para a nova e o evento session.rotated chega antes da resposta). Enquanto o envio não voltou, o rascunho
 * da antiga ainda guarda o texto que já foi entregue: `moverRascunho` não pode levá-lo à nova (voltaria como texto pronto para reenviar).
 */
export interface EnvioEmCurso {
  texto: string;
  /** Preenchido por moverRascunho quando a troca aconteceu no meio do envio: para onde o texto iria se o envio falhar. */
  rotacionadoPara?: string;
}
const enviosEmCurso = new Map<string, EnvioEmCurso>();

export const envioEmCurso = (sessionId: string): EnvioEmCurso | null => enviosEmCurso.get(sessionId) ?? null;

/** Marca o envio; devolve a função que o encerra com o resultado (se falhou depois de uma troca, o texto não se perde). */
export function iniciarEnvio(sessionId: string, texto: string): (ok: boolean) => void {
  const envio: EnvioEmCurso = { texto };
  enviosEmCurso.set(sessionId, envio);
  return (ok) => {
    if (enviosEmCurso.get(sessionId) === envio) enviosEmCurso.delete(sessionId);
    const nova = envio.rotacionadoPara;
    if (ok || !nova || lerRascunho(sessionId) !== texto) return;
    // o envio falhou e a sessão já trocou: o texto não foi entregue e o dono já está na nova; leva-o para lá (se a nova ainda está vazia)
    if (lerRascunho(nova).trim() === "") gravarRascunho(nova, texto);
    apagarRascunho(sessionId);
  };
}

/** Apaga os rascunhos com mais de 14 dias (ou sem data válida). */
export function limparRascunhosVelhos(agora: Date = new Date()): void {
  try {
    const velhas: string[] = [];
    for (let i = 0; i < localStorage.length; i++) {
      const k = localStorage.key(i);
      if (!k || !k.startsWith(PREFIXO_RASCUNHO)) continue;
      let ts = NaN;
      try {
        ts = Date.parse((JSON.parse(localStorage.getItem(k) ?? "") as { atualizado_em?: string }).atualizado_em ?? "");
      } catch {
        /* JSON estragado: conta como velho */
      }
      if (Number.isNaN(ts) || agora.getTime() - ts > VALIDADE_RASCUNHO_MS) velhas.push(k);
    }
    for (const k of velhas) localStorage.removeItem(k);
  } catch {
    /* ignora */
  }
}

/** Anexo pendente de uma sessão (as miniaturas são data URIs: não há object URL para revogar). */
export interface AnexoPendente {
  id: string;
  nome: string;
  previa: string | null;
  /** Plano 26: bytes e tipo MIME do arquivo que não é imagem (o chip mostra o tamanho e escolhe o ícone). */
  tamanho?: number;
  tipo?: string;
  /** Plano 179: legenda automática das marcas desenhadas no print; vai no fim do texto da mensagem. */
  legenda?: string;
  anexo: ChatAnexo;
}

// Só memória: sobrevive à troca de sessão, não ao recarregar (imagem grande não vai para o localStorage).
const anexosPorSessao = new Map<string, AnexoPendente[]>();

export const lerAnexosPendentes = (sessionId: string): AnexoPendente[] => anexosPorSessao.get(sessionId) ?? [];

export function guardarAnexosPendentes(sessionId: string, anexos: AnexoPendente[]): void {
  if (anexos.length === 0) anexosPorSessao.delete(sessionId);
  else anexosPorSessao.set(sessionId, anexos);
}
