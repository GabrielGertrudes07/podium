// Plano 173: prints de todas as telas e diálogos fora do chat. Só roda com PODIUM_VARREDURA_DIR (não faz parte do e2e normal).
// Sem janela visível: Electron oculto (PODIUM_E2E) e captura da própria página, nas duas paletas (PODIUM_VARREDURA_PALETA = "" ou "b").
import { _electron as electron, type Page, test } from "@playwright/test";
import { execFileSync, spawn } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { semTour } from "./sem-tour";

const appDir = resolve(import.meta.dirname, "..");
const daemonDir = resolve(appDir, "../daemon");
const saida = process.env.PODIUM_VARREDURA_DIR ?? "";
const paleta = process.env.PODIUM_VARREDURA_PALETA ?? "";
const prefixo = process.env.PODIUM_VARREDURA_PREFIXO ?? "";
const tema = process.env.PODIUM_VARREDURA_TEMA ?? "dark";
const larg = Number(process.env.PODIUM_VARREDURA_LARGURA ?? 1440);

test.skip(!saida, "defina PODIUM_VARREDURA_DIR para gerar os prints");

test("varredura visual das telas fora do chat", async () => {
  test.setTimeout(240_000);
  mkdirSync(saida, { recursive: true });
  const tmp = mkdtempSync(join(tmpdir(), "podium-varredura-"));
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
  const falhas: string[] = [];
  try {
    const page: Page = await semTour(await app.firstWindow());
    await app.evaluate(({ BrowserWindow }, l) => BrowserWindow.getAllWindows()[0]?.setSize(l, 900), larg);
    await page.getByTestId("shell").waitFor({ timeout: 20_000 });
    await page.evaluate(([t, p]) => {
      document.documentElement.setAttribute("data-theme", t);
      if (p) document.documentElement.setAttribute("data-paleta", p);
    }, [tema, paleta]);
    const foto = async (nome: string, passos?: () => Promise<void>) => {
      try {
        await passos?.();
        await page.waitForTimeout(600);
        await page.screenshot({ path: join(saida, `${prefixo}${nome}.png`) });
      } catch (e) {
        falhas.push(`${nome}: ${(e as Error).message.split("\n")[0]}`);
      }
      await page.keyboard.press("Escape").catch(() => {});
    };
    const nav = page.getByRole("navigation", { name: "Telas" });
    const ir = (rotulo: string) => async () => { await nav.getByRole("button", { name: new RegExp(`^${rotulo}`) }).first().click(); };

    await foto("01-sessoes", ir("Sessões"));
    await foto("02-sessoes-orquestradora", async () => {
      // seleciona a primeira orquestradora, se houver, para mostrar a coluna de executoras
      const orq = page.locator("[data-session-id]").first();
      await orq.click();
    });
    await foto("04-dashboard", ir("Dashboard"));
    await foto("05-funcionarios", ir("Agentes"));
    await foto("06-historico", ir("Histórico"));
    await foto("07-contas", ir("Contas"));
    await foto("08-nova-sessao", async () => { await ir("Sessões")(); await page.getByRole("button", { name: "Nova sessão" }).first().click(); });
    await foto("09-paleta-de-comandos", async () => { await page.keyboard.press("Meta+k"); });
    await foto("10-configuracoes", async () => { await page.getByRole("button", { name: /^Configurações/ }).click(); });
    await foto("11-atalhos", async () => { await page.keyboard.press("Shift+/"); });
    await foto("12-perfil", async () => { await page.getByRole("button", { name: /perfil/i }).first().click(); });
    await foto("13-celular", async () => { await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0]?.setSize(420, 860)); });
  } finally {
    await app.close();
    await new Promise<void>((ok) => {
      daemon.once("exit", () => ok());
      daemon.kill("SIGTERM");
    });
    rmSync(tmp, { recursive: true, force: true });
    if (falhas.length) console.log("VARREDURA falhas:\n" + falhas.join("\n"));
  }
});
