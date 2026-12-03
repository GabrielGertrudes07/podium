// E2E do plano 09: o app do Mac (Electron) cria o dispositivo e o QR; um navegador ISOLADO (outro contexto, tela de celular)
// pareia só pelo link, vê as sessões, aprova na fila e manda um prompt; revogar no Mac derruba esse navegador.
// Contra `podiumd --fake` servindo app/dist (o build já feito por `pnpm e2e`); nada toca o daemon nem o mesa.db reais.
import { _electron as electron, chromium, expect, test, type Browser, type BrowserContext, type ElectronApplication, type Page } from "@playwright/test";
import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { request } from "node:http";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { contextoSemTour, semTour } from "./sem-tour";

const appDir = resolve(import.meta.dirname, "..");
const daemonDir = resolve(appDir, "../daemon");
const capturas = process.env.PODIUM_CAPTURAS ?? "";

let tmp: string;
let addr: string;
let daemon: ChildProcess | null = null;
let app: ElectronApplication;
let mac: Page;
let browser: Browser;
let ctx: BrowserContext;
let cel: Page;
let linkDePareamento = "";

function freePort(): Promise<number> {
  return new Promise((ok, err) => {
    const s = createServer();
    s.listen(0, "127.0.0.1", () => {
      const p = (s.address() as { port: number }).port;
      s.close(() => ok(p));
    });
    s.on("error", err);
  });
}

test.describe.configure({ mode: "serial" });

test.beforeAll(async () => {
  tmp = mkdtempSync(join(tmpdir(), "podium-e2e-pwa-"));
  const bin = join(tmp, "podiumd");
  execFileSync("go", ["build", "-o", bin, "./cmd/podiumd"], { cwd: daemonDir });
  addr = `127.0.0.1:${await freePort()}`;
  daemon = spawn(bin, ["--fake"], { env: { ...process.env, PODIUM_FAKE_SAI_COM_PAI: "1", PODIUM_ADDR: addr, PODIUM_DATA_DIR: tmp, PODIUM_WEB_DIR: join(appDir, "dist") }, stdio: "ignore" });
  for (let i = 0; i < 50; i++) {
    try {
      if ((await fetch(`http://${addr}/healthz`)).ok) break;
    } catch {
      /* ainda subindo */
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  app = await electron.launch({ args: [appDir, `--user-data-dir=${join(tmp, "userdata")}`], env: { ...process.env, PODIUM_ADDR: addr, PODIUM_DATA_DIR: tmp, PODIUM_FAKE: "1" } });
  mac = await semTour(await app.firstWindow());
  browser = await chromium.launch();
  ctx = await browser.newContext({ viewport: { width: 390, height: 780 }, hasTouch: true, isMobile: true, deviceScaleFactor: 2 });
  await contextoSemTour(ctx);
  cel = await ctx.newPage();
});

test.afterAll(async () => {
  await ctx?.close();
  await browser?.close();
  await app?.close();
  const d = daemon;
  daemon = null;
  if (d) await new Promise<void>((ok) => { d.once("exit", () => ok()); d.kill("SIGTERM"); });
  if (tmp) rmSync(tmp, { recursive: true, force: true });
});

test("Mac: Dispositivos cria o aparelho e mostra QR, link e contagem", async () => {
  await mac.keyboard.press("Meta+k");
  await mac.getByText(/Dispositivos: parear o celular/).click();
  const nome = mac.getByLabel("Nome do aparelho");
  await nome.fill("Pixel e2e");
  await mac.getByRole("button", { name: "Gerar QR e link" }).click();
  const painel = mac.getByTestId("pareamento");
  await expect(painel.getByRole("img", { name: /QR de pareamento/ })).toBeVisible();
  await expect(painel.getByTestId("contagem")).toContainText(/Vale mais [0-4]:\d\d/);
  linkDePareamento = await painel.getByLabel("Link de pareamento").inputValue();
  expect(linkDePareamento).toMatch(new RegExp(`^http://${addr.replace(".", "\\.")}/pair#[0-9a-f]{32}$`));
  await expect(mac.getByLabel("Pixel e2e: Aguardando pareamento")).toBeVisible();
});

test("celular: o link pareia, o código some da barra e o token não aparece na tela", async () => {
  await cel.goto(linkDePareamento);
  await expect(cel.getByRole("heading", { name: "Parear este celular" })).toBeVisible();
  expect(cel.url()).not.toMatch(/[0-9a-f]{32}/); // fragmento limpo
  await cel.getByRole("button", { name: "Parear este dispositivo" }).click();
  await expect(cel.getByRole("status")).toContainText("Dispositivo pareado");
  const token = await cel.evaluate(() => JSON.parse(localStorage.getItem("podium.config") ?? "{}").token as string);
  expect(token).toMatch(/^[A-Za-z0-9_-]{20,}$/);
  expect(await cel.locator("body").innerText()).not.toContain(token);
  await cel.getByRole("button", { name: "Abrir o Podium" }).click();
  await expect(cel.getByTestId("mobile-shell")).toBeVisible();
});

test("celular: lista as sessões, sem rolagem horizontal, com alvos de toque de 44 px", async () => {
  await expect(cel.getByRole("list", { name: "Sessões" }).getByRole("button").first()).toBeVisible();
  const m = await cel.evaluate(() => ({ larg: document.documentElement.scrollWidth, vis: document.documentElement.clientWidth }));
  expect(m.larg).toBeLessThanOrEqual(m.vis);
  const nav = await cel.getByRole("navigation", { name: "Seções" }).getByRole("button").first().boundingBox();
  expect(nav!.height).toBeGreaterThanOrEqual(44);
  if (capturas) await cel.screenshot({ path: join(capturas, "celular-sessoes.png") });
});

test("celular: aprova um pedido da sessão que espera (daemon decide) e o item some", async () => {
  // plano 175: não há aba Fila; a sessão que espera o dono tem o pedido no cartão dela
  await cel.getByRole("list", { name: "Sessões" }).getByRole("button", { name: /04c · deploy do Painel/ }).click();
  const item = cel.getByText("docker compose up -d painel").first();
  await expect(item).toBeVisible();
  if (capturas) await cel.screenshot({ path: join(capturas, "celular-fila.png") });
  await cel.getByRole("button", { name: /^(Aprovar|Permitir uma vez)$/ }).first().click();
  await expect(item).toHaveCount(0);
});

test("celular: abre a conversa de uma sessão ativa para mandar prompt", async () => {
  // plano 175: a pergunta que só se responde no terminal vivia na aba Fila, removida; recarrega para sair da sessão do teste anterior
  await cel.goto(`http://${addr}/`);
  await cel.getByRole("button", { name: "Sessões" }).click();
  await cel.getByRole("list", { name: "Sessões" }).getByRole("button").filter({ hasText: "ativa" }).first().click();
  await expect(cel.getByTestId("conversa")).toBeVisible();
  await cel.getByLabel("Mensagem para a sessão").fill("oi do celular");
  await cel.getByRole("button", { name: "Enviar", exact: true }).click();
  await expect(cel.getByText("Enviado.")).toBeVisible();
  if (capturas) await cel.screenshot({ path: join(capturas, "celular-chat.png") });
});

test("borda: dispositivo não administra dispositivos; Host estranho leva 421", async () => {
  const token = await cel.evaluate(() => JSON.parse(localStorage.getItem("podium.config") ?? "{}").token as string);
  const r = await fetch(`http://${addr}/v1/devices`, { headers: { Authorization: `Bearer ${token}` } });
  expect(r.status).toBe(403);
  const status = await new Promise<number>((ok, err) => {
    const q = request({ host: "127.0.0.1", port: Number(addr.split(":")[1]), path: "/healthz", headers: { Host: "evil.example" } }, (res) => { res.resume(); ok(res.statusCode ?? 0); });
    q.on("error", err);
    q.end();
  });
  expect(status).toBe(421);
});

test("Mac: o aparelho aparece como Pareado; revogar derruba o celular na hora", async () => {
  await expect(mac.getByLabel("Pixel e2e: Pareado")).toBeVisible({ timeout: 10_000 });
  await mac.getByRole("button", { name: "Revogar Pixel e2e" }).click();
  await mac.getByRole("button", { name: "Sim, revogar" }).click();
  await expect(mac.getByLabel("Pixel e2e: Revogado")).toBeVisible();
  await cel.reload();
  await expect(cel.getByRole("alert")).toContainText("perdeu o acesso");
});
