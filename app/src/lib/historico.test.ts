import { describe, expect, it } from "vitest";
import { custoDaLinha, dataHoraSP, estadoRotulo, filtraAcoes, juntaPagina, normaliza, trechos, type Acao } from "./historico";

describe("trechos (snippet da busca)", () => {
  it("separa o achado entre « e » e devolve texto puro", () => {
    expect(trechos("faça a «migration» 0700")).toEqual([
      { texto: "faça a ", achado: false },
      { texto: "migration", achado: true },
      { texto: " 0700", achado: false },
    ]);
  });
  it("não interpreta HTML: a tag continua sendo texto", () => {
    const t = trechos("<img src=x onerror=alert(1)> «a»");
    expect(t[0].texto).toBe("<img src=x onerror=alert(1)> ");
    expect(t[0].achado).toBe(false);
  });
  it("marca solta ou desbalanceada não quebra nem some com o texto", () => {
    expect(trechos("sem marca")).toEqual([{ texto: "sem marca", achado: false }]);
    expect(trechos("«aberto sem fechar").map((x) => x.texto).join("")).toBe("aberto sem fechar");
    expect(trechos("fechou» sozinho").map((x) => x.texto).join("")).toBe("fechou» sozinho");
    expect(trechos("")).toEqual([]);
  });
});

describe("dataHoraSP", () => {
  const agora = new Date("2026-11-28T15:00:00Z");
  it("converte de UTC para America/Sao_Paulo (UTC-3)", () => {
    expect(dataHoraSP("2026-11-28T17:32:00Z", agora)).toBe("28/11 14:32");
  });
  it("vira o dia na conversão: 01:10 UTC ainda é o dia anterior em São Paulo", () => {
    expect(dataHoraSP("2026-11-29T01:10:00Z", agora)).toBe("28/11 22:10");
  });
  it("mostra o ano quando não é o ano corrente", () => {
    expect(dataHoraSP("2025-03-02T12:00:00Z", agora)).toContain("2025");
  });
  it("vazio ou inválido vira texto vazio, não 'Invalid Date'", () => {
    expect(dataHoraSP(null)).toBe("");
    expect(dataHoraSP("lixo")).toBe("");
  });
});

describe("paleta: filtraAcoes", () => {
  const acoes: Acao[] = [
    { id: "nova", rotulo: "Nova sessão", chaves: "criar abrir" },
    { id: "hist", rotulo: "Histórico", chaves: "sessões encerradas" },
    { id: "tema", rotulo: "Alternar tema", chaves: "claro escuro" },
  ];
  it("sem texto devolve todas, na ordem", () => {
    expect(filtraAcoes(acoes, "  ").map((a) => a.id)).toEqual(["nova", "hist", "tema"]);
  });
  it("ignora acento e caixa", () => {
    expect(filtraAcoes(acoes, "HISTORICO").map((a) => a.id)).toEqual(["hist"]);
  });
  it("todas as palavras precisam casar", () => {
    expect(filtraAcoes(acoes, "tema escuro").map((a) => a.id)).toEqual(["tema"]);
    expect(filtraAcoes(acoes, "tema nova")).toEqual([]);
  });
  it("caracteres especiais do regex não quebram", () => {
    expect(filtraAcoes(acoes, "(.*[")).toEqual([]);
  });
});

describe("outros", () => {
  it("normaliza tira acento", () => expect(normaliza("Câmeras ÇÃO")).toBe("cameras cao"));
  it("estadoRotulo traduz os conhecidos e devolve o resto como veio", () => {
    expect(estadoRotulo("renovada")).toBe("Renovada");
    expect(estadoRotulo("xyz")).toBe("xyz");
  });
  it("juntaPagina não repete item", () => {
    expect(juntaPagina([{ id: "a" }, { id: "b" }], [{ id: "b" }, { id: "c" }], (x) => x.id).map((x) => x.id)).toEqual(["a", "b", "c"]);
  });
  it("custoDaLinha é o maior acumulado", () => {
    const i = (cost_usd: number) => ({ id: 1, at: "", type: "status" as const, state: "ativa", session_id: "", session_title: "", label: "", cost_usd });
    expect(custoDaLinha([i(1), i(3), i(2.5)])).toBe(3);
    expect(custoDaLinha([])).toBe(0);
  });
});
