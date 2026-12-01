import { createRequire } from "node:module";
import { describe, expect, it } from "vitest";

const { resolveAsset } = createRequire(import.meta.url)("../../electron/serve.cjs") as {
  resolveAsset: (dist: string, url: string) => { status: number; file?: string };
};
const DIST = "/opt/podium/dist";

describe("resolveAsset (protocolo app://podium)", () => {
  it("raiz serve o index.html e arquivos ficam dentro de dist", () => {
    expect(resolveAsset(DIST, "app://podium/")).toEqual({ status: 200, file: "/opt/podium/dist/index.html" });
    expect(resolveAsset(DIST, "app://podium/assets/a.js")).toEqual({ status: 200, file: "/opt/podium/dist/assets/a.js" });
  });

  it.each([
    ["app://podium/../secret", "ponto-ponto"],
    ["app://podium/%2e%2e/secret", "ponto-ponto codificado"],
    ["app://podium/..%2fsecret", "barra codificada"],
    ["app://podium/assets/%2e%2e/%2e%2e/secret", "subindo por assets"],
    ["app://podium//etc/passwd", "caminho absoluto"],
  ])("não sai de dist: %s (%s)", (url) => {
    const r = resolveAsset(DIST, url);
    if (r.status === 200) expect(r.file!.startsWith(DIST + "/")).toBe(true);
    else expect([400, 403]).toContain(r.status);
  });

  it("URL malformada ou com NUL responde 400 em vez de lançar", () => {
    expect(resolveAsset(DIST, "app://podium/%E0%A4%A").status).toBe(400);
    expect(resolveAsset(DIST, "app://podium/a%00b").status).toBe(400);
    expect(resolveAsset(DIST, "não é url").status).toBe(400);
  });

  it("só serve o host podium", () => {
    expect(resolveAsset(DIST, "app://outro/index.html").status).toBe(403);
    expect(resolveAsset(DIST, "https://podium/index.html").status).toBe(403);
  });
});
