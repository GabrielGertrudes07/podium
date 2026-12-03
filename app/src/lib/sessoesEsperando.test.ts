import { describe, expect, it } from "vitest";
import type { Session } from "@contrato/types";
import { sessoesEsperando } from "./sessions";

const s = (id: string, status: string) => ({ id, status }) as unknown as Session;
describe("sessoesEsperando", () => {
  const mapa = { a: s("a", "precisa_voce"), b: s("b", "ativa"), c: s("c", "encerrada"), d: s("d", "parada"), e: s("e", "precisa_voce") };
  it("conta precisa_voce e sessão com pedido pendente; ignora encerrada e pedido já decidido", () => {
    expect(sessoesEsperando(mapa).map((x) => x.id).sort()).toEqual(["a", "e"]);
    const ped = [{ session_id: "d", status: "pendente" }, { session_id: "b", status: "aprovado" }, { session_id: "c", status: "pendente" }];
    expect(sessoesEsperando(mapa, ped).map((x) => x.id).sort()).toEqual(["a", "d", "e"]);
  });
});
