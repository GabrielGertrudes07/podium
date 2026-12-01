// Diff de Edit/MultiEdit para a linha de ferramenta expandida (plano 67B). jsdiff por linha; só texto, nunca HTML.
import { diffLines } from "diff";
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
