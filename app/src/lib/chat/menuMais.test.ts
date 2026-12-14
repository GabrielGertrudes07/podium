import { describe, expect, it } from "vitest";
import type { ConectorSessao } from "@contrato/types";
import { conectoresComProblema, formatarTamanho, montarPedidoConector, tipoDoArquivo } from "./menuMais";

describe("formatarTamanho", () => {
  it.each([
    [0, "0 B"],
    [8, "8 B"],
    [1536, "1,5 KB"],
    [2048, "2 KB"],
    [20 * 1024 * 1024, "20 MB"],
    [25 * 1024 * 1024 + 300 * 1024, "25,3 MB"],
    [-1, ""],
    [NaN, ""],
  ])("%s → %s", (bytes, esperado) => expect(formatarTamanho(bytes)).toBe(esperado));
});

describe("tipoDoArquivo", () => {
  it.each([
    ["foto.png", "image/png", "imagem"],
    ["a.pdf", "", "pdf"],
    ["b.zip", "application/zip", "compactado"],
    ["b.tar.gz", "", "compactado"],
    ["c.csv", "text/csv", "planilha"],
    ["c.xlsx", "", "planilha"],
    ["main.go", "", "codigo"],
    ["notas.txt", "text/plain", "texto"],
    ["Makefile", "", "arquivo"],
    ["dados.bin", "application/octet-stream", "arquivo"],
  ])("%s (%s) → %s", (nome, mime, tipo) => expect(tipoDoArquivo(nome, mime)).toBe(tipo));
});

describe("conectoresComProblema", () => {
  const c = (estado: ConectorSessao["estado"]): ConectorSessao => ({ id: estado, nome: estado, origem: "usuario", ligado: false, estado });
  it("conta erro e precisa_login, não ok", () => {
    expect(conectoresComProblema([c("ok"), c("erro"), c("precisa_login")])).toBe(2);
    expect(conectoresComProblema([])).toBe(0);
  });
});

describe("montarPedidoConector", () => {
  const base = { nome: "srv", tipo: "http" as const, escopo: "usuario" as const, alvo: "https://mcp.exemplo.test/mcp", credenciais: "" };
  it("monta remoto com headers", () => {
    expect(montarPedidoConector({ ...base, credenciais: "Authorization: Bearer FALSO\n\nX-Org: a:b" })).toEqual({
      ok: true,
      pedido: { nome: "srv", tipo: "http", escopo: "usuario", ligar: true, url: "https://mcp.exemplo.test/mcp", headers: { Authorization: "Bearer FALSO", "X-Org": "a:b" } },
    });
  });
  it("monta stdio com aspas e env", () => {
    expect(montarPedidoConector({ ...base, tipo: "stdio", alvo: `npx -y "meu pacote" --flag`, credenciais: "API_KEY=FALSO=1" })).toEqual({
      ok: true,
      pedido: { nome: "srv", tipo: "stdio", escopo: "usuario", ligar: true, comando: "npx", args: ["-y", "meu pacote", "--flag"], env: { API_KEY: "FALSO=1" } },
    });
  });
  it.each([
    ["nome com espaço", { nome: "meu srv" }],
    ["url sem esquema", { alvo: "mcp.exemplo.test" }],
    ["header sem dois-pontos", { credenciais: "Authorization Bearer" }],
    ["credencial no projeto", { escopo: "projeto" as const, credenciais: "X: 1" }],
    ["stdio vazio", { tipo: "stdio" as const, alvo: "  " }],
    ["aspas abertas", { tipo: "stdio" as const, alvo: `npx "abc` }],
  ])("recusa %s", (_n, mud) => {
    expect(montarPedidoConector({ ...base, ...mud }).ok).toBe(false);
  });
});
