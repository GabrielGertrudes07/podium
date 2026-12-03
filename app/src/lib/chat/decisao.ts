// Regras puras dos cartões de decisão do chat (plano 67C): pergunta com opções, "Permitir sempre" e o texto do cartão já decidido.
// Sem React: o que o dono vê e o que o daemon recebe saem daqui, para os testes pegarem o erro sem montar tela.
import type { ChatAskEvent, ChatQuestion, ChatResolved, ChatSuggestion } from "@contrato/types";

/** Resposta do dono a UMA pergunta: as opções marcadas e, se quiser, o texto livre ("Outro"). */
export interface RespostaPergunta {
  escolhidas: string[];
  outro: string;
  usaOutro: boolean;
}

export type RespostasPergunta = Record<number, RespostaPergunta>;

export const RESPOSTA_VAZIA: RespostaPergunta = { escolhidas: [], outro: "", usaOutro: false };

/** Marca ou desmarca uma opção: rádio troca a escolha (e solta o "Outro"); caixa de seleção alterna só aquela. */
export function alternarOpcao(r: RespostaPergunta | undefined, q: ChatQuestion, label: string): RespostaPergunta {
  const atual = r ?? RESPOSTA_VAZIA;
  if (!q.multi_select) return { escolhidas: [label], outro: atual.outro, usaOutro: false };
  const tem = atual.escolhidas.includes(label);
  return { ...atual, escolhidas: tem ? atual.escolhidas.filter((x) => x !== label) : [...atual.escolhidas, label] };
}

/** Liga ou desliga o "Outro": no rádio ele substitui as opções; na caixa de seleção convive com elas. */
export function alternarOutro(r: RespostaPergunta | undefined, q: ChatQuestion, ligado: boolean): RespostaPergunta {
  const atual = r ?? RESPOSTA_VAZIA;
  if (!q.multi_select && ligado) return { escolhidas: [], outro: atual.outro, usaOutro: true };
  return { ...atual, usaOutro: ligado };
}

/** Digitar no "Outro" o liga; no rádio isso solta a opção marcada (só uma resposta vale). */
export function escreverOutro(r: RespostaPergunta | undefined, q: ChatQuestion, texto: string): RespostaPergunta {
  const atual = r ?? RESPOSTA_VAZIA;
  return { escolhidas: q.multi_select ? atual.escolhidas : [], outro: texto, usaOutro: true };
}

/** A pergunta está respondida: alguma opção marcada, ou "Outro" ligado COM texto. */
export function respondida(r: RespostaPergunta | undefined): boolean {
  if (!r) return false;
  return r.escolhidas.length > 0 || (r.usaOutro && r.outro.trim() !== "");
}

/** "Enviar respostas" só habilita com TODAS as perguntas respondidas. */
export function todasRespondidas(perguntas: ChatQuestion[], resp: RespostasPergunta): boolean {
  return perguntas.length > 0 && perguntas.every((_, i) => respondida(resp[i]));
}

/**
 * Corpo `answers` da decisão: chave = texto da pergunta, valor = o label da opção (multi-seleção separa por ", ", como o claude
 * espera); o "Outro" entra como o texto digitado. Pergunta sem resposta não entra (o chamador não envia antes de estar completo).
 */
export function montarRespostas(perguntas: ChatQuestion[], resp: RespostasPergunta): Record<string, string> {
  const out: Record<string, string> = {};
  perguntas.forEach((q, i) => {
    const r = resp[i];
    if (!respondida(r)) return;
    const partes = [...r.escolhidas];
    if (r.usaOutro && r.outro.trim() !== "") partes.push(r.outro.trim());
    out[q.question] = partes.join(", ");
  });
  return out;
}

/** A prévia (texto monoespaçado) da opção em foco: a primeira marcada que tem prévia; sem marcada, a que está com o foco. */
export function previaEmFoco(q: ChatQuestion, r: RespostaPergunta | undefined, foco: string | null): string {
  const ordem = [...(r?.escolhidas ?? []), ...(foco ? [foco] : [])];
  for (const label of [foco, ...ordem].filter((x): x is string => !!x)) {
    const p = q.options.find((o) => o.label === label)?.preview;
    if (p) return p;
  }
  return "";
}

/**
 * "Permitir sempre": o dono escolhe QUAL sugestão do claude vale (cada uma tem o seu destino: esta sessão, esta pasta, todos os
 * projetos). Só a escolhida vai ao daemon; sem escolha, nada é gravado. O app nunca interpreta o `raw`.
 */
export function permissoesEscolhidas(sugestoes: ChatSuggestion[], escolhida: number | null): unknown[] {
  if (escolhida === null) return [];
  const s = sugestoes[escolhida];
  return s ? [s.raw] : [];
}

export function quemDecidiu(by: string): string {
  if (by === "dono") return "por você";
  if (by === "terminal") return "no terminal";
  if (by.startsWith("orquestradora")) return "pela orquestradora";
  if (by === "expirou") return "(expirou)";
  if (by === "sessao_encerrada") return "(a sessão foi encerrada)";
  if (by === "interrompido") return "(o turno foi interrompido)";
  return "";
}

/** O texto do cartão depois de decidido: "Permitido por você", "Plano aprovado pela orquestradora"… */
export function textoResolvido(ask: ChatAskEvent, r: ChatResolved): string {
  const aprovou = r.decision === "aprovar";
  const quem = quemDecidiu(r.by);
  let verbo: string;
  if (ask.kind === "question") verbo = aprovou ? "Respondido" : "Pergunta recusada";
  else if (ask.kind === "plan") verbo = aprovou ? "Plano aprovado" : "Plano com ajuste pedido";
  else verbo = aprovou ? "Permitido" : "Negado";
  return `${verbo}${quem ? ` ${quem}` : ""}`;
}

/** Mensagem do erro de uma decisão que o daemon recusou (409 = decidida em outro lugar; o cartão fecha pelo evento). */
export function erroDaDecisao(code: string | undefined, message: string | undefined): string {
  if (code === "already_decided") return "Este pedido já foi decidido em outro lugar. O cartão se atualiza em instantes.";
  if (code === "answers_needed") return "Responda todas as perguntas antes de enviar.";
  return message || "Não consegui registrar a decisão. Tente de novo.";
}

/** Pergunta uma por vez: a próxima escolha é a seguinte, ou fica na última (aí o botão envia tudo). */
export function proximaPergunta(atual: number, total: number): number {
  return Math.min(Math.max(atual + 1, 0), Math.max(total - 1, 0));
}

export function perguntaAnterior(atual: number): number {
  return Math.max(atual - 1, 0);
}

/** Tecla 1–9 → índice da opção (null se fora do alcance; o "Outro" não tem número). */
export function opcaoDaTecla(tecla: string, q: ChatQuestion): number | null {
  if (!/^[1-9]$/.test(tecla)) return null;
  const i = Number(tecla) - 1;
  return i < q.options.length ? i : null;
}

/** O alvo é um campo de texto (compositor, "Outro", motivo): tecla digitada ali nunca é atalho de decisão. */
export function emCampoDeTexto(alvo: EventTarget | null): boolean {
  const el = alvo as HTMLElement | null;
  return !!el && (el.tagName === "TEXTAREA" || (el.tagName === "INPUT" && (el as HTMLInputElement).type === "text") || el.isContentEditable);
}

/** O cartão está à vista: nenhum ancestral escondido (o ChatView de outra aba segue montado com `hidden`) nem `aria-hidden`/`inert`. */
export function cartaoVisivel(cartao: HTMLElement | null): boolean {
  if (!cartao || !cartao.isConnected) return false;
  return !cartao.closest('[hidden], [aria-hidden="true"], [inert]');
}

/**
 * Atalho de decisão (aprovar/negar/responder) só com o cartão VISÍVEL e o foco DENTRO dele. Sem foco no cartão (body, compositor,
 * outra aba, outro cartão) nenhuma tecla decide, nem sendo o único pedido aberto: aprovar permissão exige o dono olhando para ela.
 */
export function atalhoPermitido(cartao: HTMLElement | null, foco: Element | null): boolean {
  if (!cartao || !foco) return false;
  return cartaoVisivel(cartao) && cartao.contains(foco);
}
