// Plano 172: prints da MESMA conversa (fake) para comparar antes/A/B. Só roda com PODIUM_PRINT_ARQUIVO (não faz parte do e2e normal).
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
const arquivo = process.env.PODIUM_PRINT_ARQUIVO ?? "";
const paleta = process.env.PODIUM_PRINT_PALETA ?? "";

test.skip(!arquivo, "defina PODIUM_PRINT_ARQUIVO para gerar prints");

test("print da conversa de exemplo", async () => {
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
    await page.evaluate((p) => {
      document.documentElement.setAttribute("data-theme", "dark");
      if (p) document.documentElement.setAttribute("data-paleta", p);
    }, paleta);
    await page.locator(`[data-session-id="${ID_CHAT}"]`).click();
    await expect(page.getByTestId("compositor")).toBeVisible();
    await expect(page.getByTestId("linha-leu").first().or(page.getByTestId("resumo-ferramentas").first()).first()).toBeVisible({ timeout: 20_000 });
    await page.waitForTimeout(800);
    await page.screenshot({ path: arquivo });
  } finally {
    await app.close();
    await new Promise<void>((ok) => {
      daemon.once("exit", () => ok());
      daemon.kill("SIGTERM");
    });
    rmSync(tmp, { recursive: true, force: true });
  }
});
