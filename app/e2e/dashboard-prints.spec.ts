// Plano 270: prints do Dashboard de custo (antes/depois) contra `podiumd --fake`. Só roda com PODIUM_DASH_PRINTS=<arquivo.png>
// (não faz parte do e2e normal). Sem janela visível: Electron oculto (PODIUM_E2E) e captura da própria página; o tamanho da área
// vem do CDP (Emulation.setDeviceMetricsOverride), não da janela, para caber o Dashboard inteiro e a largura mínima do app web.
// Gera uma folha com 3 quadros: 1440 px em "Hoje", 1440 px em "30 dias" e 701 px (a menor largura em que o Dashboard aparece:
// abaixo de 700 px o PWA troca para a casca do celular, que não tem Dashboard). Também confere que nada rola na horizontal.
import { _electron as electron, expect, type Page, test } from "@playwright/test";
import { execFileSync, spawn } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { semTour } from "./sem-tour";

const appDir = resolve(import.meta.dirname, "..");
const daemonDir = resolve(appDir, "../daemon");
const arquivo = process.env.PODIUM_DASH_PRINTS ?? "";
const titulo = process.env.PODIUM_DASH_TITULO ?? "Dashboard";

test.skip(!arquivo, "defina PODIUM_DASH_PRINTS para gerar os prints");

test("prints do Dashboard de custo", async () => {
  test.setTimeout(240_000);
  mkdirSync(dirname(arquivo), { recursive: true });
  const tmp = mkdtempSync(join(tmpdir(), "podium-dash-"));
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
  const daemon = spawn(bin, ["--fake"], { env: { ...process.env, PODIUM_FAKE_SAI_COM_PAI: "1", PODIUM_ADDR: addr, PODIUM_DATA_DIR: dados }, stdio: "ignore" });
  for (let i = 0; i < 50; i++) {
    try {
      if ((await fetch(`http://${addr}/healthz`)).ok) break;
    } catch {
      /* subindo */
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  const app = await electron.launch({ args: [appDir, `--user-data-dir=${join(tmp, "userdata")}`], env: { ...process.env, PODIUM_ADDR: addr, PODIUM_DATA_DIR: dados, PODIUM_FAKE: "1" } });
  const quadros: { nome: string; png: Buffer }[] = [];
  try {
    const page: Page = await semTour(await app.firstWindow());
    const cdp = await page.context().newCDPSession(page);
    const tamanho = (width: number, height: number) => cdp.send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: false });
    await page.getByTestId("shell").waitFor({ timeout: 20_000 });
    await page.evaluate(() => document.documentElement.setAttribute("data-theme", "dark"));
    await page.getByRole("navigation", { name: "Telas" }).getByRole("button", { name: /^Dashboard/ }).first().click();
    const periodo = page.getByRole("group", { name: "Período" });
    const foto = async (nome: string, largura: number, botao: string) => {
      await tamanho(largura, 2400);
      await periodo.getByRole("button", { name: botao, exact: true }).click();
      await page.getByRole("group", { name: "Hoje", exact: true }).waitFor();
      await page.waitForTimeout(900);
      // altura real do conteúdo, para o print não ter um vazio enorme no pé
      const alt = await page.getByTestId("dashboard").evaluate((el) => el.scrollHeight + el.getBoundingClientRect().top + 32);
      await tamanho(largura, Math.min(2400, Math.max(700, Math.ceil(alt))));
      await page.waitForTimeout(300);
      const m = await page.evaluate(() => {
        const d = document.querySelector("[data-testid=dashboard]") as HTMLElement;
        return { pagina: document.documentElement.scrollWidth - document.documentElement.clientWidth, dash: d.scrollWidth - d.clientWidth };
      });
      expect(m.pagina, `${nome}: a página rola na horizontal`).toBeLessThanOrEqual(0);
      expect(m.dash, `${nome}: o Dashboard rola na horizontal`).toBeLessThanOrEqual(0);
      quadros.push({ nome, png: await page.screenshot() });
    };
    await foto("1440 px · Hoje", 1440, "Hoje");
    await foto("1440 px · 30 dias", 1440, "30 dias");
    await foto("701 px · 30 dias", 701, "30 dias");
    // folha única com os 3 quadros lado a lado
    await tamanho(1600, 1000);
    const html = `<!doctype html><meta charset="utf-8"><body style="margin:0;background:#111;color:#eee;font:600 22px system-ui;padding:24px">
      <div style="margin-bottom:16px">${titulo}</div>
      <div style="display:flex;gap:24px;align-items:flex-start">${quadros
        .map((q) => `<figure style="margin:0"><figcaption style="margin-bottom:8px;font-weight:500;font-size:18px">${q.nome}</figcaption><img style="display:block;border:1px solid #333;max-width:${q.nome.startsWith("701") ? 701 : 1440}px" src="data:image/png;base64,${q.png.toString("base64")}"></figure>`)
        .join("")}</div></body>`;
    await page.setContent(html);
    const larg = await page.evaluate(() => document.body.scrollWidth);
    const alt = await page.evaluate(() => document.body.scrollHeight);
    await tamanho(larg, alt);
    await page.waitForTimeout(300);
    await page.screenshot({ path: arquivo, fullPage: true });
    expect(readFileSync(arquivo).length).toBeGreaterThan(0);
  } finally {
    await app.close().catch(() => {});
    daemon.kill("SIGTERM"); // pelo PID do filho: nunca por nome
    rmSync(tmp, { recursive: true, force: true });
  }
});
