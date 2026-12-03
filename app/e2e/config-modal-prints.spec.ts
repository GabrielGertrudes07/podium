// Plano 280: prints de Configurações (Custo e Sistema) e do modal "Marcar o print", nos dois temas, para comparar antes/depois.
// Só roda com PODIUM_PRINT_DIR (pasta de saída) e PODIUM_PRINT_PREFIXO (ex.: config-modal-antes). Não faz parte do e2e normal.
// Sem janela visível: o Electron sobe oculto (PODIUM_E2E, electron/modo-teste.cjs) e a captura é da própria página.
import { _electron as electron, expect, test } from "@playwright/test";
import { execFileSync, spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { semTour } from "./sem-tour";

const appDir = resolve(import.meta.dirname, "..");
const daemonDir = resolve(appDir, "../daemon");
const ID_CHAT = "019357a0-0000-7000-8000-000000000c01";
const pasta = process.env.PODIUM_PRINT_DIR ?? "";
const prefixo = process.env.PODIUM_PRINT_PREFIXO ?? "config-modal";

test.skip(!pasta, "defina PODIUM_PRINT_DIR para gerar prints");

test("prints de Configurações e do modal Marcar o print nos dois temas", async () => {
  const tmp = mkdtempSync(join(tmpdir(), "podium-print-"));
  const bin = join(tmp, "podiumd");
  execFileSync("go", ["build", "-o", bin, "./cmd/podiumd"], { cwd: daemonDir });
  const porta = await new Promise<number>((ok) => {
    const s = createServer();
    s.listen(0, "127.0.0.1", () => {
      const p = (s.address() as { port: number }).port;
      s.close(() => ok(p));
    });
  });
  const addr = `127.0.0.1:${porta}`;
  const dados = join(tmp, "dados");
  const daemon = spawn(bin, ["--fake"], { env: { ...process.env, PODIUM_FAKE_SAI_COM_PAI: "1", PODIUM_ADDR: addr, PODIUM_DATA_DIR: dados, PODIUM_FAKE_CHAT: "1" }, stdio: "ignore" });
  for (let i = 0; i < 50; i++) {
    try {
      if ((await fetch(`http://${addr}/healthz`)).ok) break;
    } catch {
      /* subindo */
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  const app = await electron.launch({ args: [appDir, `--user-data-dir=${join(tmp, "userdata")}`], env: { ...process.env, PODIUM_ADDR: addr, PODIUM_DATA_DIR: dados, PODIUM_FAKE: "1" } });
  try {
    const page = await semTour(await app.firstWindow());
    await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0]?.setSize(1440, 900));
    await expect(page.getByTestId("shell")).toBeVisible({ timeout: 20_000 });
    for (const tema of ["escuro", "claro"] as const) {
      await page.evaluate((t) => document.documentElement.setAttribute("data-theme", t === "escuro" ? "dark" : "light"), tema);
      // Configurações: Custo e Sistema
      await page.getByRole("button", { name: /^Configurações/ }).click();
      const nav = page.getByRole("navigation", { name: "Seções de configuração" });
      await expect(nav).toBeVisible({ timeout: 20_000 });
      for (const [secao, arq] of [["Custo", "custo"], ["Sistema", "sistema"]] as const) {
        await nav.getByRole("button", { name: new RegExp(`^${secao}`) }).click();
        await page.waitForTimeout(500);
        await page.screenshot({ path: join(pasta, `${prefixo}-config-${arq}-${tema}.png`) });
      }
      // Modal "Marcar o print": solta um PNG na caixa do compositor e abre a marcação
      await page.getByRole("button", { name: /^Sessões/ }).first().click();
      await page.locator(`[data-session-id="${ID_CHAT}"]`).click();
      await expect(page.getByTestId("compositor")).toBeVisible();
      const dt = await page.evaluateHandle(async () => {
        const c = document.createElement("canvas");
        c.width = 640;
        c.height = 360;
        const g = c.getContext("2d")!;
        g.fillStyle = "#3b3f5c";
        g.fillRect(0, 0, 640, 360);
        g.fillStyle = "#f5f5f7";
        g.font = "28px sans-serif";
        g.fillText("print de exemplo", 40, 80);
        g.fillStyle = "#6ee7a8";
        g.fillRect(40, 120, 260, 120);
        const blob: Blob = await new Promise((ok) => c.toBlob((b) => ok(b!), "image/png"));
        const d = new DataTransfer();
        d.items.add(new File([blob], "print.png", { type: "image/png" }));
        return d;
      });
      await page.getByTestId("caixa-compositor").dispatchEvent("drop", { dataTransfer: dt });
      await expect(page.getByTestId("anexos-chat").getByRole("img", { name: "print.png" })).toBeVisible();
      await page.getByTestId("anexo-marcar").click();
      await expect(page.getByTestId("marcar-print")).toBeVisible();
      await page.waitForTimeout(500);
      await page.screenshot({ path: join(pasta, `${prefixo}-modal-marcar-print-${tema}.png`) });
      await page.getByRole("button", { name: "Cancelar" }).click();
      await page.getByRole("button", { name: /Tirar o anexo/ }).click();
    }
  } finally {
    await app.close();
    await new Promise<void>((ok) => {
      daemon.once("exit", () => ok());
      daemon.kill("SIGTERM");
    });
    rmSync(tmp, { recursive: true, force: true });
  }
});
