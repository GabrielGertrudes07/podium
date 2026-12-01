/// <reference types="vitest/config" />
import path from "node:path";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { execSync } from "node:child_process";
import { readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { aplicarCasco, arquivosDoCasco, versaoDoCasco } from "./src/lib/casco.ts";

/** Lista os arquivos de uma pasta (recursivo), com caminhos relativos e "/". */
function listar(dir: string, base = ""): string[] {
  return readdirSync(dir).flatMap((n) => {
    const rel = base ? `${base}/${n}` : n;
    return statSync(path.join(dir, n)).isDirectory() ? listar(path.join(dir, n), rel) : [rel];
  });
}

/** Depois do build, grava no dist/sw.js a versão do casco (hash do conteúdo) e a lista de arquivos a guardar. */
function cascoDoPWA() {
  let outDir = "dist";
  return {
    name: "podium-casco-pwa",
    apply: "build" as const,
    enforce: "post" as const,
    configResolved(c: { root: string; build: { outDir: string } }) {
      outDir = path.resolve(c.root, c.build.outDir);
    },
    closeBundle() {
      const nomes = listar(outDir);
      if (!nomes.includes("sw.js")) return;
      const versao = versaoDoCasco(nomes.map((nome) => ({ nome, conteudo: readFileSync(path.join(outDir, nome)) })));
      const sw = path.join(outDir, "sw.js");
      writeFileSync(sw, aplicarCasco(readFileSync(sw, "utf8"), versao, arquivosDoCasco(nomes)));
    },
  };
}

/** Plano 77: identidade desta build. Vai embutida no código (`__PODIUM_BUILD__`) e em dist/version.json; o app compara as duas. */
const gerado_em = new Date().toISOString();
let commit = "";
try {
  commit = execSync("git rev-parse --short HEAD", { stdio: ["ignore", "pipe", "ignore"] }).toString().trim();
} catch {
  /* fora de um repositório git: segue sem commit */
}
const BUILD = `${commit || "sem-git"}-${gerado_em.replace(/\D/g, "").slice(0, 14)}`;

function versaoJson() {
  return {
    name: "podium-version-json",
    apply: "build" as const,
    generateBundle(this: { emitFile(f: { type: "asset"; fileName: string; source: string }): void }) {
      this.emitFile({ type: "asset", fileName: "version.json", source: JSON.stringify({ build: BUILD, commit, gerado_em }) + "\n" });
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), versaoJson(), cascoDoPWA()],
  define: { __PODIUM_BUILD__: JSON.stringify(BUILD) },
  base: "./",
  resolve: {
    alias: {
      "@": path.resolve(import.meta.dirname, "src"),
      "@contrato": path.resolve(import.meta.dirname, "../docs"),
    },
  },
  server: { host: "127.0.0.1", port: 5173, strictPort: true },
  build: { outDir: "dist", emptyOutDir: true },
  test: {
    environment: "jsdom",
    setupFiles: ["./src/test/setup.ts"],
    include: ["src/**/*.test.{ts,tsx}"],
    css: false,
  },
});
