// Plano 86 (I): expectativas escritas à mão (relógio fixo: 30/11/2026 15:00 em São Paulo = 18:00Z).
import { beforeEach, describe, expect, it } from "vitest";
import { alternarMarca, horaAoLado, horaExata, horaRelativa, marcaDe, textoParaFala } from "./respostaAcoes";

const agora = new Date("2026-11-30T18:00:00Z");

describe("horaRelativa", () => {
  it.each([
    ["2026-11-30T17:59:40Z", "agora"],
    ["2026-11-30T18:00:00Z", "agora"],
    ["2026-11-30T17:55:00Z", "há 5 min"],
    ["2026-11-30T17:01:00Z", "há 59 min"],
    ["2026-11-30T15:00:00Z", "há 3 h"], // 12:00 em SP, mesmo dia
    ["2026-11-29T20:00:00Z", "ontem"], // 17:00 de 29/11 em SP
    ["2026-11-29T03:30:00Z", "ontem"], // 00:30 de 29/11 em SP: ainda é ontem (calendário, não 24 h)
    ["2026-11-28T02:59:00Z", "há 3 dias"], // 23:59 de 27/11 em SP
    ["2026-11-28T15:00:00Z", "anteontem"],
    ["2026-11-26T15:00:00Z", "há 4 dias"],
    ["2026-11-10T15:00:00Z", "10/11/2026"],
  ])("%s → %s", (ts, esperado) => {
    expect(horaRelativa(ts, agora)).toBe(esperado);
  });

  it("ontem vale pelo calendário de São Paulo, não por 24 h: 23:50 de ontem, às 00:10 de hoje, ainda é ontem", () => {
    // 00:10 de 30/11 em SP = 03:10Z; 23:50 de 29/11 em SP = 02:50Z do dia 30
    expect(horaRelativa("2026-11-30T02:50:00Z", new Date("2026-11-30T03:10:00Z"))).toBe("há 20 min");
    expect(horaRelativa("2026-11-30T02:50:00Z", new Date("2026-11-30T12:00:00Z"))).toBe("ontem");
  });

  it("carimbo inválido ou do futuro não quebra", () => {
    expect(horaRelativa("lixo", agora)).toBe("");
    expect(horaRelativa("2026-11-30T19:00:00Z", agora)).toBe("agora");
  });

  it("horaAoLado: mesmo dia só a hora; ontem e até 6 dias levam a data curta; depois de 6 dias só a hora; carimbo inválido vazio", () => {
    const agora = new Date("2026-11-30T18:00:00Z"); // 15:00 em São Paulo
    expect(horaAoLado("2026-11-30T17:05:00Z", agora)).toBe("14:05");
    expect(horaAoLado("2026-11-29T15:01:00Z", agora)).toBe("29/11 12:01");
    expect(horaAoLado("2026-11-26T12:30:00Z", agora)).toBe("26/11 09:30");
    expect(horaAoLado("2026-11-10T12:30:00Z", agora)).toBe("09:30");
    expect(horaAoLado("lixo", agora)).toBe("");
  });

  it("horaExata mostra dia e hora de São Paulo", () => {
    expect(horaExata("2026-11-30T17:05:00Z")).toBe("30/11/2026 14:05");
    expect(horaExata("lixo")).toBe("");
  });
});

describe("textoParaFala", () => {
  it("tira símbolos de markdown, troca código por aviso e mantém o texto dos links", () => {
    const md = "# Título\n\nUm **forte** e `inline` com [link](http://x.com).\n\n- item um\n- item dois\n\n```ts\nconst a = 1;\n```\n";
    expect(textoParaFala(md)).toBe("Título. Um forte e inline com link. item um item dois. (trecho de código)");
  });
});

describe("marca Gostei / Não gostei (só local)", () => {
  beforeEach(() => localStorage.clear());

  it("alterna: marcar, apertar de novo desmarca, apertar a outra troca", () => {
    expect(marcaDe("s1:x-4")).toBeNull();
    expect(alternarMarca("s1:x-4", "gostei")).toBe("gostei");
    expect(marcaDe("s1:x-4")).toBe("gostei");
    expect(alternarMarca("s1:x-4", "nao")).toBe("nao");
    expect(marcaDe("s1:x-4")).toBe("nao");
    expect(alternarMarca("s1:x-4", "nao")).toBeNull();
    expect(marcaDe("s1:x-4")).toBeNull();
  });

  it("cada mensagem tem a sua marca e nada além do localStorage é tocado (sem rede)", () => {
    const f = (globalThis.fetch = (() => {
      throw new Error("não pode haver rede");
    }) as typeof fetch);
    alternarMarca("s1:x-1", "gostei");
    alternarMarca("s2:x-1", "nao");
    expect(marcaDe("s1:x-1")).toBe("gostei");
    expect(marcaDe("s2:x-1")).toBe("nao");
    expect(f).toBeDefined();
  });

  it("lixo no localStorage não quebra, e o armazenamento cheio só não persiste", () => {
    localStorage.setItem("podium.chat.marcas.v1", "{quebrado");
    expect(marcaDe("a")).toBeNull();
    const orig = Storage.prototype.setItem;
    Storage.prototype.setItem = () => {
      throw new Error("QuotaExceededError");
    };
    try {
      expect(() => alternarMarca("a", "gostei")).not.toThrow();
    } finally {
      Storage.prototype.setItem = orig;
    }
  });

  it("guarda no máximo 2000 marcas: as mais antigas saem", () => {
    for (let i = 0; i < 2003; i++) alternarMarca(`s:${i}`, "gostei");
    expect(marcaDe("s:0")).toBeNull();
    expect(marcaDe("s:2")).toBeNull();
    expect(marcaDe("s:3")).toBe("gostei");
    expect(marcaDe("s:2002")).toBe("gostei");
  }, 30_000); // 2003 gravações (parse+stringify de até 2000 marcas cada): ~7 s sob carga alta, o limite de 5 s dava falso vermelho
});
