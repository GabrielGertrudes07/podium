// Plano 41: o pedido que a sessão faz ao dono aparece como cartão no chat DELA (antes só o de virar orquestradora), é o mesmo item
// da fila e some nos dois lugares quando decidido. Contra `podiumd --fake` (pasta e porta próprias, nunca 7420), Chromium headless,
// mesa e celular. Com PODIUM_CAPTURAS=<pasta> grava as capturas plano41-*.png.
import { chromium, expect, test, type Browser, type BrowserContext, type Page } from "@playwright/test";
import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { contextoSemTour } from "./sem-tour";

const appDir = resolve(import.meta.dirname, "..");
const daemonDir = resolve(appDir, "../daemon");
const capturas = process.env.PODIUM_CAPTURAS ?? "";
const ID_CHAT = "019357a0-0000-7000-8000-000000000c01";

let tmp: string;
let addr: string;
let daemon: ChildProcess | null = null;
let browser: Browser;
let desk: BrowserContext;
let cel: BrowserContext;
let mesa: Page;
let cap: Page;
let tokenLocal = "";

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

async function pedir(texto: string): Promise<string> {
  const r = await fetch(`http://${addr}/v1/queue/requests`, { method: "POST", headers: { Authorization: `Bearer ${tokenLocal}`, "Content-Type": "application/json" }, body: JSON.stringify({ session_id: ID_CHAT, text: texto }) });
  expect(r.status).toBe(201);
  return ((await r.json()) as { id: string }).id;
}

async function pendentes(): Promise<string[]> {
  const r = await fetch(`http://${addr}/v1/queue`, { headers: { Authorization: `Bearer ${tokenLocal}` } });
  return ((await r.json()) as { items: { id: string }[] }).items.map((i) => i.id);
}

test.describe.configure({ mode: "serial" });

test.beforeAll(async () => {
  tmp = mkdtempSync(join(tmpdir(), "podium-e2e-pedido-"));
  const bin = join(tmp, "podiumd");
  execFileSync("go", ["build", "-o", bin, "./cmd/podiumd"], { cwd: daemonDir });
  addr = `127.0.0.1:${await freePort()}`;
  daemon = spawn(bin, ["--fake"], { env: { ...process.env, PODIUM_FAKE_SAI_COM_PAI: "1", PODIUM_ADDR: addr, PODIUM_DATA_DIR: tmp, PODIUM_WEB_DIR: join(appDir, "dist"), PODIUM_FAKE_CHAT: "1" }, stdio: "ignore" });
  for (let i = 0; i < 50; i++) {
    try {
      if ((await fetch(`http://${addr}/healthz`)).ok) break;
    } catch {
      /* ainda subindo */
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  tokenLocal = readFileSync(join(tmp, "fake", "token"), "utf8").trim();
  const cria = await fetch(`http://${addr}/v1/devices`, { method: "POST", headers: { Authorization: `Bearer ${tokenLocal}`, "Content-Type": "application/json" }, body: JSON.stringify({ name: "Celular de teste" }) });
  const { pair_code } = (await cria.json()) as { pair_code: string };
  const pareia = await fetch(`http://${addr}/v1/pair`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ code: pair_code }) });
  const tokenCel = ((await pareia.json()) as { token: string }).token;

  browser = await chromium.launch();
  desk = await browser.newContext({ viewport: { width: 1280, height: 820 }, deviceScaleFactor: 2 });
  await contextoSemTour(desk);
  await desk.addInitScript(([a, t]) => localStorage.setItem("podium.config", JSON.stringify({ addr: `http://${a}`, token: t })), [addr, tokenLocal]);
  mesa = await desk.newPage();
  cel = await browser.newContext({ viewport: { width: 390, height: 780 }, hasTouch: true, isMobile: true, deviceScaleFactor: 2 });
  await contextoSemTour(cel);
  await cel.addInitScript(([a, t]) => localStorage.setItem("podium.config", JSON.stringify({ addr: `http://${a}`, token: t })), [addr, tokenCel]);
  cap = await cel.newPage();
});

test.afterAll(async () => {
  await desk?.close();
  await cel?.close();
  await browser?.close();
  const d = daemon;
  daemon = null;
  if (d) await new Promise<void>((ok) => { d.once("exit", () => ok()); d.kill("SIGTERM"); }); // pelo PID do filho: nunca por nome
  if (tmp) rmSync(tmp, { recursive: true, force: true });
});

test("mesa: pedido da sessão vira cartão no chat dela; Recusar fecha o mesmo item da fila", async () => {
  await mesa.goto(`http://${addr}/`);
  await mesa.getByRole("button", { name: /Chat de exemplo/ }).first().click();
  await expect(mesa.getByTestId("compositor")).toBeVisible();
  const id = await pedir("Posso abrir executoras em ~/Projetos/Exemplo/podium e virar orquestradora dessa frente?");
  const cartao = mesa.getByTestId("pedido-pendente");
  await expect(cartao).toBeVisible({ timeout: 10_000 }); // pelo evento queue.added, sem recarregar
  await expect(cartao.getByTestId("pedido-o-que")).toContainText("~/Projetos/Exemplo/podium");
  await cartao.scrollIntoViewIfNeeded();
  if (capturas) await mesa.screenshot({ path: join(capturas, "plano41-cartao-mesa.png") });
  await cartao.getByRole("button", { name: "Recusar" }).click();
  await expect(cartao).toHaveCount(0);
  expect(await pendentes()).not.toContain(id);
});

test("decidir na Fila some com o cartão do chat (mesmo item)", async () => {
  await mesa.goto(`http://${addr}/`);
  await mesa.getByRole("button", { name: /Chat de exemplo/ }).first().click();
  const id = await pedir("Posso passar do limite de 8 executoras?");
  await expect(mesa.getByTestId("pedido-pendente")).toBeVisible({ timeout: 10_000 });
  const r = await fetch(`http://${addr}/v1/queue/${id}/decide`, { method: "POST", headers: { Authorization: `Bearer ${tokenLocal}`, "Content-Type": "application/json" }, body: JSON.stringify({ decision: "aprovar" }) });
  expect(r.status).toBe(200);
  await expect(mesa.getByTestId("pedido-pendente")).toHaveCount(0, { timeout: 10_000 }); // pelo evento queue.decided
});

test("celular: o mesmo cartão no chat da sessão", async () => {
  await pedir("Posso abrir a executora fora da minha pasta?");
  await cap.goto(`http://${addr}/`);
  await cap.getByRole("list", { name: "Sessões" }).getByRole("button", { name: /Chat de exemplo/ }).click();
  await expect(cap.getByTestId("chat-movel")).toBeVisible();
  const cartao = cap.getByTestId("pedido-pendente");
  await expect(cartao).toBeVisible({ timeout: 10_000 });
  await cartao.scrollIntoViewIfNeeded();
  if (capturas) await cap.screenshot({ path: join(capturas, "plano41-cartao-celular.png") });
  await expect(cartao.getByRole("button", { name: "Aprovar" })).toBeEnabled();
});
