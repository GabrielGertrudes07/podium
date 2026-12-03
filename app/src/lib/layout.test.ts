import { describe, expect, it } from "vitest";
import { ALCA, CHAVE_LAYOUT, clampLateral, efetivo, lerLayout, MIN_CENTRO, PADRAO, salvarLayout } from "./layout";

const mem = (inicial?: string) => {
  let v = inicial ?? null;
  return { getItem: () => v, setItem: (_: string, x: string) => void (v = x), ler: () => v };
};

describe("clampLateral", () => {
  it("não deixa a lateral abaixo de 220 px", () => {
    expect(clampLateral(100, 1400, 332)).toBe(220);
  });
  it("não deixa passar de 50% da janela", () => {
    expect(clampLateral(900, 1400, 100)).toBe(700);
  });
  it("o centro nunca fica abaixo de 360 px: 1000 − 344 − 360 = 296", () => {
    expect(clampLateral(600, 1000, 320 + 2 * ALCA)).toBe(296);
  });
  it("janela pequena demais: o mínimo da lateral vence e não dá valor negativo", () => {
    expect(clampLateral(300, 700, 344)).toBe(220);
  });
  it("largura da janela desconhecida (0): só vale o mínimo", () => {
    expect(clampLateral(500, 0, 0)).toBe(500);
    expect(clampLateral(10, 0, 0)).toBe(220);
  });
  it("NaN vira o mínimo", () => {
    expect(clampLateral(Number.NaN, 1400, 0)).toBe(220);
  });
});

describe("efetivo", () => {
  it("janela que encolheu: as duas laterais respeitam o centro mínimo", () => {
    const r = efetivo({ esq: 500, dir: 500 }, 1100, 0);
    expect(1100 - r.esq - r.dir - 2 * ALCA).toBeGreaterThanOrEqual(MIN_CENTRO);
  });
  it("com a tira da orquestradora só a direita é limitada, descontando a tira (64) e a alça", () => {
    expect(efetivo({ esq: 300, dir: 700 }, 1200, 64).dir).toBe(600); // 50% de 1200
    expect(efetivo({ esq: 300, dir: 500 }, 900, 64).dir).toBe(450); // 900 − 76 − 360 = 464 > 450 (50%)
  });
});

describe("lerLayout / salvarLayout", () => {
  it("sem nada salvo: padrão", () => {
    expect(lerLayout(mem())).toEqual(PADRAO);
  });
  it("restaura o que foi salvo", () => {
    const s = mem();
    salvarLayout({ esq: 333.4, dir: 410 }, s);
    expect(JSON.parse(s.ler()!)).toEqual({ esq: 333, dir: 410 });
    expect(lerLayout(s)).toEqual({ esq: 333, dir: 410 });
  });
  it.each([
    ["lixo", "não é json"],
    ["null", "null"],
    ["tipos errados", '{"esq":"largo","dir":null}'],
    ["abaixo do mínimo", '{"esq":10,"dir":-5}'],
    ["absurdo", '{"esq":1e9,"dir":1e9}'],
  ])("valor inválido (%s): padrão, sem erro", (_n, bruto) => {
    expect(lerLayout(mem(bruto))).toEqual(PADRAO);
  });
  it("um campo bom e outro ruim: aproveita o bom", () => {
    expect(lerLayout(mem('{"esq":280,"dir":"x"}'))).toEqual({ esq: 280, dir: PADRAO.dir });
  });
  it("o padrão antigo (280/280, plano 86) salvo vira o padrão novo; outra largura escolhida é respeitada", () => {
    expect(lerLayout(mem('{"esq":280,"dir":280}'))).toEqual({ esq: 320, dir: 300 });
    expect(lerLayout(mem('{"esq":280,"dir":300}'))).toEqual({ esq: 280, dir: 300 });
  });
  it("storage que lança: padrão na leitura e silêncio na gravação", () => {
    const quebrado = {
      getItem: () => {
        throw new Error("negado");
      },
      setItem: () => {
        throw new Error("cheio");
      },
    };
    expect(lerLayout(quebrado)).toEqual(PADRAO);
    expect(() => salvarLayout(PADRAO, quebrado)).not.toThrow();
  });
  it("a chave é versionada", () => {
    expect(CHAVE_LAYOUT).toBe("podium.layout.v1");
  });
});
