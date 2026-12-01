// Troca de sessão no teto de contexto. Plano 22: o daemon troca SOZINHO (abre a sessão nova, encerra a antiga e avisa pelo evento
// session.rotated); o app só informa ("Continuou em nova sessão") e segue o dono para a nova. Itens antigos da fila (plano 91.11,
// kind "automacao") continuam decidíveis pela Fila: `tipoDeTroca` os reconhece. O contrato não tem campo de tipo no item.
import type { PodiumEvent, QueueItem } from "@contrato/types";
import type { EnvioEmCurso } from "./rascunho";

export type TipoTroca = "continuar_sessao" | "trocar_orquestradora";

/** Começo do `command` que o daemon grava (rótulo do tipo + ": " + porquê): automacao/automacao.go, mapa `rotulos`. */
const PREFIXO_ORQUESTRADORA = "Trocar a orquestradora quando o contexto dela encher:";
/** O tipo continuar_sessao também serve para "mandar continue" (sem troca); a troca é a que fala do limite do contexto. */
const PREFIXO_CONTINUAR = "Mandar \"continue\" à sessão parada no meio do trabalho:";
const PORQUE_CONTEXTO = "O contexto chegou ao limite";

/**
 * Item de fila que pede a troca da sessão por uma nova. Sem campo de tipo na API, o reconhecimento é pelo texto fixo do daemon;
 * se o texto mudar o cartão deixa de aparecer e o item segue na Fila (nunca decide sozinho). Proposta no Resultado do plano 15:
 * expor `automation_type` em QueueItem.
 */
export function tipoDeTroca(it: Pick<QueueItem, "kind" | "command">): TipoTroca | null {
  if (it.kind !== "automacao") return null;
  if (it.command.startsWith(PREFIXO_ORQUESTRADORA)) return "trocar_orquestradora";
  if (it.command.startsWith(PREFIXO_CONTINUAR) && it.command.slice(PREFIXO_CONTINUAR.length).trimStart().startsWith(PORQUE_CONTEXTO)) return "continuar_sessao";
  return null;
}

export function ehTroca(it: QueueItem): boolean {
  return tipoDeTroca(it) !== null;
}

/** O texto do pedido do dono sem o rótulo do tipo (o que o daemon escreveu depois dos dois-pontos). */
export function pedidoDaTroca(it: QueueItem): string {
  const i = it.command.indexOf(": ");
  return (i >= 0 ? it.command.slice(i + 2) : it.command).trim();
}

export function tituloDaTroca(tipo: TipoTroca): string {
  return tipo === "trocar_orquestradora" ? "Trocar a orquestradora por uma sessão nova" : "Continuar numa sessão nova";
}

/** Plano 22: de onde a sessão nova veio (guardado em memória a partir do evento session.rotated; o aviso some ao recarregar o app). */
export interface Continuacao {
  antigaId: string;
}

/** Acrescenta ao mapa nova → antiga a troca anunciada pelo evento (qualquer sessão, olhando ou não). Outro evento devolve o mesmo mapa. */
export function registrarContinuacao(atual: Record<string, Continuacao>, ev: PodiumEvent): Record<string, Continuacao> {
  if (ev.type !== "session.rotated" || !ev.data.new_id || !ev.data.old_id) return atual;
  if (atual[ev.data.new_id]?.antigaId === ev.data.old_id) return atual;
  return { ...atual, [ev.data.new_id]: { antigaId: ev.data.old_id } };
}

/**
 * Plano 22: o texto não enviado da sessão antiga vai junto para a nova (a troca roda com o app fechado ou com o dono em outra
 * sessão, e o rascunho ficaria preso numa sessão encerrada). Só move se a nova ainda não tem rascunho.
 */
export function moverRascunho(
  ev: PodiumEvent,
  ler: (id: string) => string,
  gravar: (id: string, texto: string) => void,
  apagar: (id: string) => void,
  emEnvio: (id: string) => EnvioEmCurso | null = () => null,
): void {
  if (ev.type !== "session.rotated" || !ev.data.new_id || !ev.data.old_id) return;
  const texto = ler(ev.data.old_id);
  const envio = emEnvio(ev.data.old_id);
  if (envio && texto === envio.texto) {
    // a troca aconteceu dentro do envio deste mesmo texto: o daemon o entregou à nova. Não volta como rascunho (seria a mensagem
    // duas vezes); se o envio falhar, o Compositor leva o texto (rotacionadoPara).
    envio.rotacionadoPara = ev.data.new_id;
    return;
  }
  if (texto.trim() === "" || ler(ev.data.new_id).trim() !== "") return;
  gravar(ev.data.new_id, texto);
  apagar(ev.data.old_id);
}

export function botaoAprovarTroca(tipo: TipoTroca): string {
  return tipo === "trocar_orquestradora" ? "Trocar agora" : "Abrir sessão nova";
}

/** Para onde o app vai quando o daemon avisa que rotacionou: só se o dono estava olhando a sessão antiga. */
export function destinoDaRotacao(ev: PodiumEvent, selecionada: string | null): string | null {
  if (ev.type !== "session.rotated") return null;
  if (!selecionada || ev.data.old_id !== selecionada || !ev.data.new_id) return null;
  return ev.data.new_id;
}

/** Texto de erro claro quando a decisão não chegou ao daemon (a sessão atual continua como está). */
export const SESSAO_CONTINUA = "A sessão atual continua como está; tente de novo.";
export const ERRO_TROCA = `Não consegui pedir a troca ao daemon. ${SESSAO_CONTINUA}`;
/** Erro de decisão do daemon + a garantia de que nada mudou. */
export function erroDaTroca(mensagem: string): string {
  return mensagem ? `${mensagem.replace(/\s+$/, "")} ${SESSAO_CONTINUA}` : ERRO_TROCA;
}
