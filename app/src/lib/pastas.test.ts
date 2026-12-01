import { describe, expect, it } from "vitest";
import { caminhoValido, completarTab, entrarEm, prefixoComum, querOcultas, separar } from "./pastas";

const it_ = (...nomes: string[]) => nomes.map((name) => ({ name, path: "/h/" + name }));

describe("pastas", () => {
  it("caminhoValido: só ~ e / servem", () => {
    for (const v of ["~", "~/", "~/a", "/", "/Users/x"]) expect(caminhoValido(v)).toBe(true);
    for (const v of ["", "a", "projetos/x", "~outro", "./a"]) expect(caminhoValido(v)).toBe(false);
  });

  it("separar divide na última barra", () => {
    expect(separar("~/Projetos/po")).toEqual({ base: "~/Projetos/", frag: "po" });
    expect(separar("~/Projetos/")).toEqual({ base: "~/Projetos/", frag: "" });
    expect(separar("~")).toEqual({ base: "~", frag: "" });
  });

  it("prefixoComum diferencia maiúsculas", () => {
    expect(prefixoComum(["podium-a", "podium-b"])).toBe("podium-");
    expect(prefixoComum(["Podcast", "podium"])).toBe("");
    expect(prefixoComum([])).toBe("");
  });

  it("entrarEm troca só o trecho digitado e termina em barra", () => {
    expect(entrarEm("~/Projetos/po", "podium")).toBe("~/Projetos/podium/");
    expect(entrarEm("~", "Projetos")).toBe("~/Projetos/");
  });

  // Defeito nomeado: Tab precisa completar o que é inequívoco e NÃO adivinhar quando há várias saídas.
  it("completarTab: uma opção entra na pasta; várias completam só o prefixo comum; sem progresso devolve null", () => {
    expect(completarTab("~/Projetos/pod", it_("podium"))).toBe("~/Projetos/podium/");
    expect(completarTab("~/Projetos/p", it_("podium-api", "podium-app"))).toBe("~/Projetos/podium-ap");
    expect(completarTab("~/Projetos/podium-ap", it_("podium-api", "podium-app"))).toBeNull();
    expect(completarTab("~/Projetos/po", it_("Podcast", "podium"))).toBeNull();
    expect(completarTab("~/Projetos/zz", [])).toBeNull();
  });

  it("querOcultas só quando o trecho começa por ponto", () => {
    expect(querOcultas("~/.co")).toBe(true);
    expect(querOcultas("~/Projetos/")).toBe(false);
    expect(querOcultas("~/a.b/c")).toBe(false);
  });
});
