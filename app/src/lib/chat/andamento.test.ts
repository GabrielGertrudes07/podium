import { describe, expect, it } from "vitest";
import { ehPerguntaDeAndamento, normalizarPergunta } from "./andamento";

describe("ehPerguntaDeAndamento (plano 177)", () => {
  const positivos = [
    "iai",
    "iai?",
    "Iaí?",
    "e aí?",
    "falta muito?",
    "Falta muito?!",
    "acabou?",
    "já acabou?",
    "terminou?",
    "iai falta quanto?",
    "iai, falta muito?",
    "quanto falta?",
    "quanto tempo falta",
    "como está isso?",
    "como anda?",
    "qual o andamento?",
    "alguma novidade?",
    "novidades",
    "  IAI   ",
    "tá pronto?",
  ];
  for (const t of positivos) {
    it(`reconhece "${t}"`, () => expect(ehPerguntaDeAndamento(t)).toBe(true));
  }

  const negativos = [
    "",
    "   ",
    "iai, mergeia o PR",
    "acabou? então faz o deploy",
    "falta muito para o plano 12 e depois abre o PR",
    "corrige o teste do login",
    "como está o teste X? ajusta o que falhar",
    "status do plano 177 e manda o resumo",
    "iai falta quanto pra eu poder dormir tranquilo e você me mandar o resumo completo do dia",
    "acabou o café, compra mais",
    "não acabou ainda, continua",
    "faz um iai",
    "oi",
  ];
  for (const t of negativos) {
    it(`não reconhece "${t}"`, () => expect(ehPerguntaDeAndamento(t)).toBe(false));
  }

  it("normaliza acento, pontuação final e espaços", () => {
    expect(normalizarPergunta("  Iaí ,  Falta   MUITO?!? ")).toBe("iai falta muito");
  });
});
