import { describe, expect, it } from "vitest";
import type { Session } from "@contrato/types";
import { pedidosPara, sessoesDeDestino, textoDoPedido, textoRepassado } from "./pedidos";

const s = (id: string, status: string, ended: string | null = null) => ({ id, status, ended_at: ended }) as unknown as Session;

describe("pedidos salvos", () => {
  it("filtra pelo prefixo e só com a barra no começo", () => {
    const l = [{ atalho: "rev", texto: "a" }, { atalho: "resumo", texto: "b" }];
    expect(pedidosPara("/re", l).map((x) => x.atalho)).toEqual(["rev", "resumo"]);
    expect(pedidosPara("/rev", l)).toHaveLength(1);
    expect(pedidosPara("oi /rev", l)).toEqual([]);
  });
  it("usa o texto preenchido e mantém a variável sem valor visível", () => {
    expect(textoDoPedido({ atalho: "a", texto: "{pr}", preenchido: "{pr} / parada" })).toBe("{pr} / parada");
    expect(textoDoPedido({ atalho: "a", texto: "{pr}" })).toBe("{pr}");
  });
  it("sessão encerrada e a própria origem somem do seletor", () => {
    const r = sessoesDeDestino([s("a", "ativa"), s("b", "encerrada", "2026-01-01"), s("c", "parada"), s("o", "ativa")], "o");
    expect(r.map((x) => x.id)).toEqual(["a", "c"]);
  });
  it("marca o repasse com o título de origem", () => {
    expect(textoRepassado("PLANO 03", " olá ")).toBe("repassado de PLANO 03:\n\nolá");
  });
});
