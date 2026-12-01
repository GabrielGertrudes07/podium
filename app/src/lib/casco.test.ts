import { describe, expect, it } from "vitest";
import { aplicarCasco, arquivosDoCasco, versaoDoCasco } from "./casco";

const base = [
  { nome: "index.html", conteudo: "<html></html>" },
  { nome: "assets/index-abc.js", conteudo: "console.log(1)" },
];

describe("casco do PWA", () => {
  it("a versão muda com UM byte de qualquer arquivo", () => {
    const v = versaoDoCasco(base);
    expect(versaoDoCasco([base[0], { nome: "assets/index-abc.js", conteudo: "console.log(2)" }])).not.toBe(v);
  });

  it("a versão não depende da ordem e ignora o próprio sw.js", () => {
    const v = versaoDoCasco(base);
    expect(versaoDoCasco([...base].reverse())).toBe(v);
    expect(versaoDoCasco([...base, { nome: "sw.js", conteudo: "qualquer coisa" }])).toBe(v);
  });

  it("não confunde dois arquivos que juntos dão o mesmo texto", () => {
    expect(versaoDoCasco([{ nome: "a", conteudo: "xy" }, { nome: "b", conteudo: "z" }])).not.toBe(versaoDoCasco([{ nome: "a", conteudo: "x" }, { nome: "b", conteudo: "yz" }]));
  });

  it("a lista leva só página, manifesto, ícones e assets (sem mapa, sem sw.js, sem API)", () => {
    const l = arquivosDoCasco(["sw.js", "index.html", "manifest.webmanifest", "icons/icon-192.png", "assets/a.js", "assets/a.js.map", "v1/x", "LEIAME.txt"]);
    expect(l).toEqual(["./index.html", "./assets/a.js", "./icons/icon-192.png", "./manifest.webmanifest"]);
  });

  it("aplicarCasco troca os marcadores e rejeita aspa ou barra invertida nos nomes", () => {
    const fonte = `const V="__CASCO_VERSAO__"; const L=JSON.parse('__CASCO_ARQUIVOS__');`;
    const r = aplicarCasco(fonte, "abc123", ["./index.html"]);
    expect(r).toContain('"abc123"');
    expect(r).toContain(`'["./index.html"]'`);
    expect(r).not.toContain("__CASCO");
    expect(() => aplicarCasco(fonte, "v", ["./a'b.js"])).toThrow(/aspa/);
    expect(() => aplicarCasco(fonte, "v", ["./a\\b.js"])).toThrow(/aspa/);
    expect(() => aplicarCasco("sem marcador", "v", [])).toThrow(/marcadores/);
  });
});
