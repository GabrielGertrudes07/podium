import { beforeEach, describe, expect, it, vi } from "vitest";
import { CHAVE_ORDEM, gravarOrdem, lerOrdem, mover, moverPasso, ordenar } from "./ordem";

const it_ = (...ids: string[]) => ids.map((id) => ({ id }));
const ids = (l: { id: string }[]) => l.map((x) => x.id);

describe("ordenar", () => {
  it("sem ordem salva, mantém a ordem padrão recebida", () => {
    expect(ids(ordenar(it_("a", "b", "c"), []))).toEqual(["a", "b", "c"]);
  });
  it("segue a ordem salva; id novo vai para o topo; id salvo que sumiu é ignorado", () => {
    // padrão: n2 (mais novo), n1, a, b, c — salvo: c, fantasma, a, b
    const r = ordenar(it_("n2", "n1", "a", "b", "c"), ["c", "fantasma", "a", "b"]);
    expect(ids(r)).toEqual(["n2", "n1", "c", "a", "b"]);
  });
});

describe("mover", () => {
  const todos = ["a", "b", "c", "d"];
  it("solta antes e depois do alvo", () => {
    expect(mover(todos, todos, "d", "b", false)).toEqual(["a", "d", "b", "c"]);
    expect(mover(todos, todos, "a", "c", true)).toEqual(["b", "c", "a", "d"]);
  });
  it("sem mudança devolve a mesma referência (nada a gravar)", () => {
    expect(mover(todos, todos, "b", "a", true)).toBe(todos); // já está logo depois de a
    expect(mover(todos, todos, "b", "b", true)).toBe(todos);
    expect(mover(todos, todos, "b", "zzz", true)).toBe(todos);
  });
  it("com filtro, só os lugares dos visíveis mudam e a posição dos ocultos se mantém", () => {
    // b e d estão ocultos; a, c, e visíveis. Move e para antes de a.
    const completa = ["a", "b", "c", "d", "e"];
    expect(mover(completa, ["a", "c", "e"], "e", "a", false)).toEqual(["e", "b", "a", "d", "c"]);
  });
});

describe("moverPasso", () => {
  const todos = ["a", "b", "c"];
  it("sobe e desce uma posição", () => {
    expect(moverPasso(todos, todos, "b", -1)).toEqual(["b", "a", "c"]);
    expect(moverPasso(todos, todos, "b", 1)).toEqual(["a", "c", "b"]);
  });
  it("na ponta não muda", () => {
    expect(moverPasso(todos, todos, "a", -1)).toBe(todos);
    expect(moverPasso(todos, todos, "c", 1)).toBe(todos);
  });
});

describe("persistência", () => {
  beforeEach(() => localStorage.clear());
  it("grava, lê e apaga com lista vazia", () => {
    gravarOrdem(["x", "y"]);
    expect(lerOrdem()).toEqual(["x", "y"]);
    gravarOrdem([]);
    expect(localStorage.getItem(CHAVE_ORDEM)).toBeNull();
    expect(lerOrdem()).toEqual([]);
  });
  it("conteúdo corrompido ou fora do formato vira lista vazia", () => {
    localStorage.setItem(CHAVE_ORDEM, "{não é json");
    expect(lerOrdem()).toEqual([]);
    localStorage.setItem(CHAVE_ORDEM, '{"a":1}');
    expect(lerOrdem()).toEqual([]);
    localStorage.setItem(CHAVE_ORDEM, '["a",3,"a","b"]');
    expect(lerOrdem()).toEqual(["a", "b"]);
  });
  it("armazenamento que lança erro não derruba", () => {
    const g = vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("bloqueado");
    });
    const s = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("bloqueado");
    });
    expect(lerOrdem()).toEqual([]);
    expect(() => gravarOrdem(["a"])).not.toThrow();
    g.mockRestore();
    s.mockRestore();
  });
});
