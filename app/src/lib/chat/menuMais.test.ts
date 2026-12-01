import { describe, expect, it } from "vitest";
import type { ConectorSessao } from "@contrato/types";
import { conectoresComProblema, formatarTamanho, tipoDoArquivo } from "./menuMais";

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
