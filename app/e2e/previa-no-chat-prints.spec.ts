// Plano 282: prints da miniatura do artifact no chat (escuro/claro, desktop/celular) contra `podiumd --fake` (PODIUM_FAKE_CHAT=1).
// Só roda com PODIUM_PREVIA_PRINTS=<prefixo> (ex.: .podium/artifacts/previa-no-chat-depois); grava <prefixo>-{escuro,claro}-{desktop,celular}.png.
// Sem janela visível: Electron oculto (PODIUM_E2E) e captura da própria página; tamanho pelo CDP (Emulation), não pela janela.
import { _electron as electron, expect, test, type Page } from "@playwright/test";
import { execFileSync, spawn } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { semTour } from "./sem-tour";

const appDir = resolve(import.meta.dirname, "..");
const daemonDir = resolve(appDir, "../daemon");
const prefixo = process.env.PODIUM_PREVIA_PRINTS ?? "";
const ID_CHAT = "019357a0-0000-7000-8000-000000000c01";

test.skip(!prefixo, "defina PODIUM_PREVIA_PRINTS para gerar os prints");

test("prints da miniatura do artifact no chat", async () => {
  test.setTimeout(240_000);
  mkdirSync(dirname(prefixo), { recursive: true });
  const tmp = mkdtempSync(join(tmpdir(), "podium-previa-"));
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
    const page: Page = await semTour(await app.firstWindow());
    const cdp = await page.context().newCDPSession(page);
    const tamanho = (width: number, height: number, mobile: boolean) => cdp.send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile });
    await tamanho(1280, 900, false);
    await expect(page.getByTestId("shell")).toBeVisible({ timeout: 20_000 });
    await page.locator(`[data-session-id="${ID_CHAT}"]`).click();
    await page.getByRole("button", { name: /permitir/i }).first().click({ timeout: 20_000 });
    await page.getByRole("button", { name: "Parar" }).click({ timeout: 15_000 });
    await expect(page.getByRole("button", { name: "Enviar", exact: true })).toBeVisible({ timeout: 15_000 });
    const caixa = page.getByRole("textbox", { name: "Mensagem para a sessão" });
    await caixa.fill("mostre as prévias");
    await caixa.press("Enter");
    // o painel abre sozinho na 1ª prévia grande; fecha para o cartão aparecer sozinho no chat
    const painel = page.getByTestId("painel-artifact");
    await expect(painel).toBeVisible({ timeout: 15_000 });
    await page.getByTestId("painel-artifact-fechar").click();
    const cartao = page.getByTestId("artifact-cartao-miniatura").first().or(page.getByTestId("artifact-chip").first());
    await expect(cartao).toBeVisible({ timeout: 15_000 });
    await cartao.scrollIntoViewIfNeeded();
    await page.waitForTimeout(1500); // a miniatura carrega
    for (const tema of ["dark", "light"]) {
      await page.evaluate((t) => document.documentElement.setAttribute("data-theme", t), tema);
      for (const [nome, l, a, mobile] of [["desktop", 1280, 900, false], ["celular", 390, 844, true]] as const) {
        await tamanho(l, a, mobile);
        await page.waitForTimeout(800);
        await page.getByTestId("artifact-cartao-miniatura").or(page.getByTestId("artifact-chip")).first().scrollIntoViewIfNeeded().catch(() => undefined);
        await page.waitForTimeout(800);
        await page.screenshot({ path: `${prefixo}-${tema === "dark" ? "escuro" : "claro"}-${nome}.png` });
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
