// Diff de Edit/MultiEdit para a linha de ferramenta expandida (plano 67B). jsdiff por linha; só texto, nunca HTML.
import { diffLines } from "diff";
import type { DiffArquivo as DiffDoArquivo, DiffLinha } from "@contrato/types";
import type { LinhaDiff } from "./ferramentas";

export function diffDeLinhas(antes: string, depois: string): LinhaDiff[] {
  const out: LinhaDiff[] = [];
  for (const p of diffLines(antes, depois)) {
    const t: LinhaDiff["t"] = p.added ? "+" : p.removed ? "-" : " ";
    const ls = p.value.split("\n");
    if (ls[ls.length - 1] === "") ls.pop(); // o \n final de cada pedaço não é uma linha a mais
    for (const l of ls) out.push({ t, texto: l });
  }
  return out;
}

// ---- Plano 146: tela de diff da sessão com comentário por linha ----
export const LIMITE_MENSAGEM = 100_000; // o daemon recusa texto acima disso em POST /input

/** Um comentário preso a uma linha do diff. */
export interface ComentarioLinha {
  caminho: string;
  linha: DiffLinha;
  comentario: string;
}

/** Chave estável da linha dentro do arquivo: lado + número (o mesmo número existe nos dois lados). */
export function chaveDaLinha(l: DiffLinha): string {
  return l.t === "-" ? `-${l.a}` : `+${l.b}`;
}

/** Texto de "onde": arquivo:linha, ou arquivo:linha (removida) para o lado antigo. */
export function localDaLinha(caminho: string, l: DiffLinha): string {
  return l.t === "-" ? `${caminho}:${l.a} (linha removida)` : `${caminho}:${l.b}`;
}

/** Aviso do que o daemon não mandou (binário, segredo, acima do teto); null = o arquivo tem conteúdo. */
export function avisoDoArquivo(a: DiffDoArquivo): string | null {
  if (a.omitido === "segredo") return "Arquivo de segredo: o conteúdo não é exibido.";
  if (a.omitido === "grande") return "Arquivo grande demais para exibir aqui (acima de 200 KB de diff). Veja pelo git na pasta da sessão.";
  if (a.omitido === "limite") return "O diff total passou do teto (2 MB): este arquivo não foi carregado.";
  if (a.binario) return "Arquivo binário: não há diff de texto.";
  if (a.adicoes + a.remocoes === 0) return "Sem mudança de conteúdo (renomeado ou só permissão).";
  return null;
}

/**
 * Junta todos os comentários numa mensagem só para a sessão: agrupa por arquivo, na ordem do diff, e dentro do arquivo pela
 * ordem das linhas. Cada comentário leva o local e a linha de código citada, para a sessão achar o ponto sem o diff aberto.
 */
export function montarPedidoDeComentarios(cs: ComentarioLinha[]): string {
  const validos = cs.map((c) => ({ ...c, comentario: c.comentario.trim() })).filter((c) => c.comentario !== "");
  if (validos.length === 0) return "";
  const porArquivo = new Map<string, typeof validos>();
  for (const c of validos) porArquivo.set(c.caminho, [...(porArquivo.get(c.caminho) ?? []), c]);
  const partes: string[] = [`Revisei o diff e deixei ${validos.length} ${validos.length === 1 ? "comentário" : "comentários"}. Resolva cada ponto e me diga o que mudou:`];
  for (const [caminho, lista] of porArquivo) {
    lista.sort((x, y) => (x.linha.t === "-" ? x.linha.a : x.linha.b) - (y.linha.t === "-" ? y.linha.a : y.linha.b));
    for (const c of lista) {
      const citado = c.linha.texto.length > 160 ? `${c.linha.texto.slice(0, 160)}…` : c.linha.texto;
      partes.push(`${localDaLinha(caminho, c.linha)}\n> ${citado.trim()}\n${c.comentario}`);
    }
  }
  return partes.join("\n\n");
}
