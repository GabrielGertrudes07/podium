import { describe, expect, it } from "vitest";
import { juntarEtapas, type AvisoDeFilha } from "./etapas";

const rep = (id: number, filha: string, etapa: string): AvisoDeFilha => ({ id, kind: "child_report", child_id: filha, report: { etapa } });

describe("juntarEtapas (plano 84)", () => {
  it("o aviso mais recente de cada filha vence, e filhas diferentes não se misturam", () => {
    const r = juntarEtapas({}, [rep(1, "a", "lendo o plano"), rep(2, "b", "testando"), rep(3, "a", "abrindo o PR")]);
    expect(r).toEqual({ a: "abrindo o PR", b: "testando" });
  });

  it("só child_report conta; mudança de estado, travamento e etapa vazia não apagam nem criam etapa", () => {
    const antes = { a: "testando" };
    const r = juntarEtapas(antes, [
      { id: 4, kind: "child_state", child_id: "a", report: { etapa: "não é relato" } },
      { id: 5, kind: "child_stalled", child_id: "a" },
      rep(6, "a", "   "),
    ]);
    expect(r).toBe(antes); // nada mudou: mesma referência, sem render à toa
  });

  it("quebras de linha e espaços repetidos viram um espaço só (uma linha no card)", () => {
    expect(juntarEtapas({}, [rep(1, "a", "  passo 1\n\n passo   2  ")])).toEqual({ a: "passo 1 passo 2" });
  });
});
