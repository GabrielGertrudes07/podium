import { describe, expect, it } from "vitest";
import type { QueueItem } from "@contrato/types";
import { lerPedido, linhaSalva, problemaDoFormulario, servicoValido, variavelValida } from "./credencial";
import { emLote } from "./queue";

const item = (command: string, kind = "credencial") => ({ id: "q", session_id: "s", kind, command, status: "pendente" }) as unknown as QueueItem;

describe("regras do cartão de credencial", () => {
  it("serviço: só minúsculas, números, - e _; nada de barra, ponto ou ..", () => {
    for (const ok of ["loja", "banco-2", "meta_ads", "0x"]) expect(servicoValido(ok)).toBe(true);
    for (const ruim of ["", "../fora", "a/b", "..", "Loja", "loja.env", "-x", "a b", "a".repeat(65)]) expect(servicoValido(ruim)).toBe(false);
  });

  it("variável: MAIÚSCULAS, números e _ começando por letra", () => {
    for (const ok of ["A", "LOJA_TOKEN", "K2"]) expect(variavelValida(ok)).toBe(true);
    for (const ruim of ["", "token", "1A", "A-B", "A=B", "A\nB", "A".repeat(65)]) expect(variavelValida(ruim)).toBe(false);
  });

  it("formulário: aponta o problema sem citar o valor", () => {
    const segredo = "nao-citar-123";
    expect(problemaDoFormulario("loja", ["A"], { A: "x" })).toBe("");
    expect(problemaDoFormulario("loja", [], {})).toContain("1 a 10");
    expect(problemaDoFormulario("loja", Array.from({ length: 11 }, (_, i) => `V${i}`), {})).toContain("1 a 10");
    expect(problemaDoFormulario("loja", ["A", "A"], { A: "x" })).toContain("repetida");
    const quebra = problemaDoFormulario("loja", ["A"], { A: `${segredo}\nB=1` });
    expect(quebra).toContain("quebra de linha");
    expect(quebra).not.toContain(segredo);
  });

  it("lerPedido não interpreta nada fora do formato", () => {
    expect(lerPedido(item(JSON.stringify({ servico: "x", variaveis: ["A"], motivo: "m" })))).toEqual({ servico: "x", variaveis: ["A"], motivo: "m" });
    expect(lerPedido(item("não é json"))).toBeNull();
    expect(lerPedido(item(JSON.stringify({ servico: "x", variaveis: [1] })))).toBeNull();
    expect(lerPedido(item(JSON.stringify({ servico: "x", variaveis: ["A"] }), "aprovacao"))).toBeNull();
  });

  it("a linha salva não tem valor", () => {
    expect(linhaSalva("loja", "/h/.config/credenciais/loja.env", ["A", "B"])).toBe("Credencial loja salva em /h/.config/credenciais/loja.env (variáveis: A, B).");
  });

  // Defeito: "Aprovar em lote" (ou a tecla "a") aprovava um pedido de credencial sem gravar nada.
  it("pedido de credencial não entra no lote", () => {
    expect(emLote(item("{}"))).toBe(false);
    expect(emLote(item("ls", "aprovacao"))).toBe(true);
  });
});
