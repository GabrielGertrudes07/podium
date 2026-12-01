import { describe, expect, it } from "vitest";
import { tituloOuPadrao } from "./titulo";

describe("tituloOuPadrao", () => {
  it("vazio, só espaços e indefinido viram Novo chat; título real fica como está", () => {
    expect(tituloOuPadrao("")).toBe("Novo chat");
    expect(tituloOuPadrao("   ")).toBe("Novo chat");
    expect(tituloOuPadrao(undefined)).toBe("Novo chat");
    expect(tituloOuPadrao(" Meu título ")).toBe(" Meu título ");
  });
});
