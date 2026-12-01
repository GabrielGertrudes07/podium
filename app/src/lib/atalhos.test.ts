import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { ATALHOS } from "./atalhos";

describe("registro de atalhos", () => {
  it("DEFEITO: cada atalho listado ainda existe no handler apontado (lista velha quebra aqui)", () => {
    for (const a of ATALHOS) {
      const codigo = readFileSync(resolve(__dirname, "..", a.fonte), "utf8");
      expect(codigo, `${a.id} em ${a.fonte}`).toContain(a.trecho);
    }
  });
  it("ids únicos", () => {
    expect(new Set(ATALHOS.map((a) => a.id)).size).toBe(ATALHOS.length);
  });
});
