// Plano 74: o roteiro do tour só vale se cada passo aponta para um elemento que existe no código.
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { acharAlvo, marcarTourVisto, passosNaTela, PASSOS_CELULAR, PASSOS_DESKTOP, posicaoBalao, tourVisto, TOUR_KEY } from "./tour";

function fontes(dir: string): string[] {
  return readdirSync(dir).flatMap((n) => {
    const p = join(dir, n);
    if (statSync(p).isDirectory()) return fontes(p);
    return /\.tsx$/.test(n) && !/\.test\.tsx$/.test(n) ? [p] : [];
  });
}
const linhasComDataTour = fontes(join(import.meta.dirname, "..")).flatMap((f) => readFileSync(f, "utf8").split("\n").filter((l) => l.includes("data-tour=")));

describe("roteiro do tour", () => {
  for (const [nome, passos] of [["desktop", PASSOS_DESKTOP], ["celular", PASSOS_CELULAR]] as const) {
    it(`${nome}: cada passo tem data-tour="<alvo>" em algum componente (sumiu o atributo, o teste falha)`, () => {
      expect(passos.length).toBeGreaterThanOrEqual(4);
      for (const p of passos) expect(linhasComDataTour.some((l) => l.includes(`"${p.alvo}"`)), `sem data-tour="${p.alvo}" no código`).toBe(true);
    });
    it(`${nome}: alvos únicos e textos escritos`, () => {
      expect(new Set(passos.map((p) => p.alvo)).size).toBe(passos.length);
      for (const p of passos) {
        expect(p.titulo.trim()).not.toBe("");
        expect(p.texto.trim().length).toBeGreaterThan(20);
      }
    });
  }

  it("o desktop cobre o que o dono pediu: lista, nova sessão, cartão, painel, cabeçalho, executoras, contas e dashboard", () => {
    const alvos = PASSOS_DESKTOP.map((p) => p.alvo);
    for (const a of ["lista-sessoes", "nova-sessao", "cartao-sessao", "painel-central", "cabecalho-sessao", "executoras", "telas"]) expect(alvos).toContain(a);
    const telas = PASSOS_DESKTOP.find((p) => p.alvo === "telas")!;
    expect(telas.texto).toMatch(/Dashboard/);
    expect(telas.texto).toMatch(/Contas/);
  });
});

describe("preferência: uma vez por instalação", () => {
  const memoria = (ini?: string) => {
    let v = ini ?? null;
    return { getItem: () => v, setItem: (_k: string, x: string) => void (v = x) };
  };
  it("começa não visto, grava e lembra", () => {
    const s = memoria();
    expect(tourVisto(s)).toBe(false);
    marcarTourVisto(s, new Date("2026-11-29T22:00:00Z"));
    expect(tourVisto(s)).toBe(true);
    expect(JSON.parse((s.getItem() as string) ?? "{}")).toEqual({ visto: true, em: "2026-11-29T22:00:00.000Z" });
  });
  it("storage quebrado ou valor ilegível não derruba o app", () => {
    const quebrado = { getItem: () => { throw new Error("bloqueado"); }, setItem: () => { throw new Error("cheio"); } };
    expect(tourVisto(quebrado)).toBe(false);
    expect(() => marcarTourVisto(quebrado)).not.toThrow();
    expect(tourVisto(memoria("{não é json"))).toBe(false);
    expect(tourVisto(memoria('{"visto":"sim"}'))).toBe(false);
  });
  it("usa a chave podium.tour no localStorage por padrão", () => {
    localStorage.clear();
    marcarTourVisto();
    expect(localStorage.getItem(TOUR_KEY)).toContain('"visto":true');
    expect(tourVisto()).toBe(true);
  });
});

describe("alvos na tela", () => {
  it("passo cujo elemento não existe ou está escondido é pulado, na ordem do roteiro", () => {
    const raiz = document.createElement("div");
    raiz.innerHTML = `<i data-tour="a"></i><i data-tour="b" style="display:none"></i><div hidden><i data-tour="c"></i></div><i data-tour="d"></i>`;
    document.body.append(raiz);
    const passos = ["a", "b", "c", "d", "e"].map((alvo) => ({ alvo, titulo: alvo, texto: alvo }));
    expect(passosNaTela(passos, raiz).map((p) => p.alvo)).toEqual(["a", "d"]);
    expect(acharAlvo("b", raiz)).toBeNull();
    raiz.remove();
  });
});

describe("posição do balão", () => {
  const janela = { width: 1000, height: 700 };
  const balao = { width: 340, height: 200 };
  it("abaixo do alvo quando cabe", () => {
    expect(posicaoBalao({ top: 50, left: 100, width: 200, height: 40 }, balao, janela)).toEqual({ top: 102, left: 30 });
  });
  it("acima quando embaixo não cabe", () => {
    const p = posicaoBalao({ top: 600, left: 400, width: 100, height: 40 }, balao, janela);
    expect(p.top).toBe(600 - 12 - 200);
  });
  it("alvo enorme: balão no meio do alvo, dentro da janela", () => {
    const p = posicaoBalao({ top: 0, left: 0, width: 1000, height: 700 }, balao, janela);
    expect(p).toEqual({ top: 250, left: 330 });
  });
  it("nunca sai pelos lados, nem em tela de celular", () => {
    expect(posicaoBalao({ top: 10, left: 0, width: 20, height: 20 }, balao, janela).left).toBe(12);
    expect(posicaoBalao({ top: 10, left: 990, width: 10, height: 20 }, balao, janela).left).toBe(1000 - 340 - 12);
    const cel = posicaoBalao({ top: 10, left: 0, width: 390, height: 20 }, { width: 360, height: 200 }, { width: 390, height: 780 });
    expect(cel.left).toBeGreaterThanOrEqual(12);
    expect(cel.left + 360).toBeLessThanOrEqual(390 - 12 + 0.001);
  });
});
