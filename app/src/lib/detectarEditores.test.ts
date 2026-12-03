// Plano 194: detecção de editores instalados (PATH e pastas de apps falsos; nada do disco real).
import { createRequire } from "node:module";
import { describe, expect, it } from "vitest";

const { detectarEditores, abrirNoEditor } = createRequire(import.meta.url)("../../electron/acoes.cjs") as {
  detectarEditores: (a: { existe: (p: string) => boolean; path: string; home?: string }) => string[];
  abrirNoEditor: (a: { editor?: string; pasta: unknown; existe: (p: string) => boolean; executar: (c: string, a: string[]) => Promise<void> }) => Promise<{ ok: boolean; via?: string; erro?: string }>;
};

const falso = (...presentes: string[]) => (p: string) => presentes.includes(p);

describe("detectarEditores", () => {
  it("acha pelo binário no PATH", () => {
    expect(detectarEditores({ existe: falso("/opt/bin/cursor"), path: "/usr/bin:/opt/bin" })).toEqual(["cursor"]);
  });
  it("acha pelo app em /Applications e em ~/Applications", () => {
    const r = detectarEditores({ existe: falso("/Applications/Zed.app", "/Users/x/Applications/Antigravity.app"), path: "/usr/bin", home: "/Users/x" });
    expect(r).toEqual(["zed", "antigravity"]);
  });
  it("máquina sem nenhum editor devolve lista vazia", () => {
    expect(detectarEditores({ existe: () => false, path: "/usr/bin", home: "/Users/x" })).toEqual([]);
  });
  it("não confunde pasta com nome parecido", () => {
    expect(detectarEditores({ existe: falso("/Applications/Cursor Pro.app"), path: "" })).toEqual([]);
  });
});

describe("antigravity na ação", () => {
  it("abre com a CLI e a pasta como argumento, sem shell", async () => {
    const chamadas: [string, string[]][] = [];
    const r = await abrirNoEditor({ editor: "antigravity", pasta: "/p/a", existe: () => true, executar: async (c, a) => void chamadas.push([c, a]) });
    expect(r.ok).toBe(true);
    expect(chamadas[0]).toEqual(["antigravity", ["/p/a"]]);
  });
});
