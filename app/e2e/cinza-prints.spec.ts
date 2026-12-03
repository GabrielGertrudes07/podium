// Plano 287: prints antes/depois da paleta cinza (Configurações, chat com faixa de aviso e rodapé do turno, Sessões), nos dois temas.
// Só roda com PODIUM_PRINT_DIR (pasta de saída) e PODIUM_PRINT_PREFIXO (cinza-antes ou cinza-depois). Não faz parte do e2e normal.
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
const prefixo = process.env.PODIUM_PRINT_PREFIXO ?? "cinza";

test.skip(!pasta, "defina PODIUM_PRINT_DIR para gerar prints");

test("prints do app nos dois temas: Configurações, chat com aviso e Sessões", async () => {
  test.setTimeout(180_000);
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
    const tema = async (t: "escuro" | "claro") => page.evaluate((x) => document.documentElement.setAttribute("data-theme", x === "escuro" ? "dark" : "light"), t);

    // Chat: deixa o roteiro inicial parado (rodapé "Interrompido") e abre uma pergunta (faixa acima do compositor).
    await page.locator(`[data-session-id="${ID_CHAT}"]`).click();
    await expect(page.getByTestId("compositor")).toBeVisible();
    await page.getByRole("button", { name: /permitir/i }).first().click({ timeout: 20_000 });
    const parar = page.getByRole("button", { name: "Parar" });
    await expect(parar).toBeVisible({ timeout: 15_000 });
    await parar.click();
    await expect(page.getByRole("button", { name: "Enviar", exact: true })).toBeVisible({ timeout: 15_000 });
    const caixa = page.getByRole("textbox", { name: "Mensagem para a sessão" });
    await caixa.fill("pergunta");
    await caixa.press("Enter");
    await expect(page.getByTestId("aviso-pergunta")).toBeVisible({ timeout: 15_000 });
    await page.waitForTimeout(600);
    for (const t of ["escuro", "claro"] as const) {
      await tema(t);
      await page.waitForTimeout(300);
      await page.screenshot({ path: join(pasta, `${prefixo}-chat-aviso-${t}.png`) });
    }

    for (const t of ["escuro", "claro"] as const) {
      await tema(t);
      // Sessões
      await page.getByRole("button", { name: /^Sessões/ }).first().click();
      await page.waitForTimeout(400);
      await page.screenshot({ path: join(pasta, `${prefixo}-sessoes-${t}.png`) });
      // Configurações: todas as abas
      await page.getByRole("button", { name: /^Configurações/ }).click();
      const nav = page.getByRole("navigation", { name: "Seções de configuração" });
      await expect(nav).toBeVisible({ timeout: 20_000 });
      const botoes = nav.getByRole("button");
      const n = await botoes.count();
      for (let i = 0; i < n; i++) {
        const nome = ((await botoes.nth(i).innerText()).split("\n")[0] ?? `aba${i}`).trim().toLowerCase().normalize("NFD").replace(/[\u0300-\u036f]/g, "").replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
        await botoes.nth(i).click();
        await page.waitForTimeout(450);
        await page.screenshot({ path: join(pasta, `${prefixo}-config-${nome || i}-${t}.png`) });
      }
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
