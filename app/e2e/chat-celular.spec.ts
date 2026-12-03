// Plano 67E: o chat no celular (PWA, viewport de 390 px, toque) contra `podiumd --fake` com a sessão de chat semeada (PODIUM_FAKE_CHAT=1).
// O aparelho é pareado pela API (token local do fake cria o dispositivo; o celular usa SÓ o token do dispositivo, que passa pela borda
// de rotas fechadas): mandar mensagem, decidir permissão, responder pergunta, abrir artifact grande em tela cheia e voltar, sem rolagem
// horizontal na página. Nada toca o daemon nem o mesa.db reais (porta e pasta próprias, nunca 7420).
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

let tmp: string;
let addr: string;
let daemon: ChildProcess | null = null;
let browser: Browser;
let ctx: BrowserContext;
let cel: Page;
let tokenDoAparelho = "";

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
  tmp = mkdtempSync(join(tmpdir(), "podium-e2e-chat-celular-"));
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
  // Pareia pela API: o token local do fake cria o aparelho e o código de uso único; o aparelho troca o código pelo token dele.
  const local = readFileSync(join(tmp, "fake", "token"), "utf8").trim();
  const cria = await fetch(`http://${addr}/v1/devices`, { method: "POST", headers: { Authorization: `Bearer ${local}`, "Content-Type": "application/json" }, body: JSON.stringify({ name: "Celular e2e" }) });
  const { pair_code } = (await cria.json()) as { pair_code: string };
  const pareia = await fetch(`http://${addr}/v1/pair`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ code: pair_code }) });
  tokenDoAparelho = ((await pareia.json()) as { token: string }).token;
  expect(tokenDoAparelho).toBeTruthy();

  browser = await chromium.launch();
  ctx = await browser.newContext({ viewport: { width: 390, height: 780 }, hasTouch: true, isMobile: true, deviceScaleFactor: 2 });
  await contextoSemTour(ctx);
  await ctx.addInitScript(([a, t]) => localStorage.setItem("podium.config", JSON.stringify({ addr: `http://${a}`, token: t })), [addr, tokenDoAparelho]);
  cel = await ctx.newPage();
});

test.afterAll(async () => {
  await ctx?.close();
  await browser?.close();
  const d = daemon;
  daemon = null;
  if (d) await new Promise<void>((ok) => { d.once("exit", () => ok()); d.kill("SIGTERM"); }); // pelo PID do filho: nunca por nome
  if (tmp) rmSync(tmp, { recursive: true, force: true });
});

/** A página inteira não pode rolar na horizontal (DESIGN.md). */
async function semRolagemHorizontal(p: Page) {
  const m = await p.evaluate(() => ({ larg: document.documentElement.scrollWidth, vis: document.documentElement.clientWidth }));
  expect(m.larg).toBeLessThanOrEqual(m.vis);
}

/** Alvo de toque: o botão visível tem pelo menos 44 px de altura. */
async function alvo44(p: Page, nome: string | RegExp) {
  const b = await p.getByRole("button", { name: nome }).first().boundingBox();
  expect(b, `botão ${String(nome)}`).not.toBeNull();
  expect(b!.height).toBeGreaterThanOrEqual(44);
}

test("celular: abre a sessão em chat com as mensagens do chat e o compositor no pé, sem barra de seções", async () => {
  await cel.goto(`http://${addr}/`);
  await cel.getByRole("list", { name: "Sessões" }).getByRole("button", { name: /Chat de exemplo/ }).click();
  await expect(cel.getByTestId("chat-movel")).toBeVisible();
  await expect(cel.getByTestId("compositor")).toBeVisible();
  // o grupo só fica aberto enquanto algo roda; com a conversa aberta depois do roteiro (máquina carregada) ele já está recolhido: expande
  await expect(async () => {
    if (!(await cel.getByTestId("linha-leu").first().isVisible())) await cel.getByTestId("resumo-ferramentas").first().click({ timeout: 2_000 });
    await expect(cel.getByTestId("linha-leu").first()).toContainText("Leu 4 arquivos", { timeout: 1_000 });
  }).toPass({ timeout: 25_000 }); // o roteiro completo do fake
  await expect(cel.getByRole("navigation", { name: "Seções" })).toHaveCount(0);
  await semRolagemHorizontal(cel);
  const comp = await cel.getByTestId("compositor").boundingBox();
  expect(comp!.y + comp!.height).toBeGreaterThan(780 - 24); // colado no pé da tela
  if (capturas) await cel.screenshot({ path: join(capturas, "celular-chat-conversa.png") });
});

test("celular: decide a permissão pelo cartão (botão de 44 px) e a ferramenta recolhida abre o diff", async () => {
  const permitir = cel.getByRole("button", { name: /^Permitir uma vez$/ }).first();
  await expect(permitir).toBeVisible({ timeout: 20_000 });
  await alvo44(cel, /^Permitir uma vez$/);
  await alvo44(cel, /^Recusar$/);
  if (capturas) await cel.screenshot({ path: join(capturas, "celular-chat-permissao.png") });
  await permitir.click();
  await expect(cel.getByTestId("ask-resolvido").first()).toContainText("Permitido por você", { timeout: 15_000 });
  const edit = cel.locator('[data-testid="linha-ferramenta"][data-tool="Edit"]');
  await edit.getByRole("button").click();
  await expect(cel.getByTestId("diff")).toContainText("proc  Runner");
  await semRolagemHorizontal(cel);
  // o turno segue pedindo ao dono: Parar encerra e volta o Enviar
  const parar = cel.getByRole("button", { name: "Parar" });
  await expect(parar).toBeVisible({ timeout: 15_000 });
  await alvo44(cel, "Parar");
  await parar.click();
  await expect(cel.getByRole("button", { name: "Enviar", exact: true })).toBeVisible({ timeout: 15_000 });
});

test("celular: manda mensagem pelo compositor e recebe a resposta", async () => {
  const caixa = cel.getByRole("textbox", { name: "Mensagem para a sessão" });
  await caixa.fill("olá, do celular");
  await cel.getByRole("button", { name: "Enviar", exact: true }).tap();
  await expect(cel.getByText("olá, do celular").first()).toBeVisible();
  await expect(cel.getByText(/Recebi sua mensagem/).last()).toBeVisible({ timeout: 15_000 });
  await semRolagemHorizontal(cel);
});

test("celular: responde a pergunta com opções (cartão na largura toda) e o agente anota a resposta", async () => {
  const caixa = cel.getByRole("textbox", { name: "Mensagem para a sessão" });
  await caixa.fill("tenho uma pergunta");
  await cel.getByRole("button", { name: "Enviar", exact: true }).tap();
  const cartao = cel.getByLabel("Pergunta do agente").last(); // o último: o do pedido que acabei de fazer
  await expect(cartao).toBeVisible({ timeout: 15_000 });
  await cartao.getByText("jsonl do claude").first().tap();
  await cartao.getByText("Celular (PWA)").first().tap();
  if (capturas) await cel.screenshot({ path: join(capturas, "celular-chat-pergunta.png") });
  await semRolagemHorizontal(cel);
  const largura = (await cartao.boundingBox())!.width;
  expect(largura).toBeGreaterThanOrEqual(390 - 2 * 24); // na largura da coluna, sem encolher
  await alvo44(cel, "Enviar respostas");
  await cartao.getByRole("button", { name: "Enviar respostas" }).tap();
  await expect(cel.getByText(/Anotado:/).last()).toContainText("Celular (PWA)", { timeout: 15_000 });
});

test("celular: artifact grande abre em tela cheia (folha), mostra a prévia e volta para a conversa", async () => {
  const caixa = cel.getByRole("textbox", { name: "Mensagem para a sessão" });
  await caixa.fill("mostra a prévia");
  await cel.getByRole("button", { name: "Enviar", exact: true }).tap();
  const chip = cel.getByTestId("artifact-cartao-miniatura").first();
  await expect(chip).toBeVisible({ timeout: 15_000 });
  await expect(cel.getByTestId("folha-artifact")).toHaveCount(0); // não pula sozinha no celular
  await chip.tap();
  const folha = cel.getByTestId("folha-artifact");
  await expect(folha).toBeVisible();
  await expect(folha.getByTestId("artifact-iframe")).toBeVisible({ timeout: 15_000 });
  const f = (await folha.boundingBox())!;
  expect(f.width).toBeGreaterThanOrEqual(388);
  expect(f.height).toBeGreaterThanOrEqual(778); // tela cheia
  await semRolagemHorizontal(cel);
  if (capturas) await cel.screenshot({ path: join(capturas, "celular-chat-artifact.png") });
  await alvo44(cel, "← Conversa");
  await folha.getByRole("button", { name: "← Conversa" }).tap();
  await expect(folha).toHaveCount(0);
  await expect(cel.getByTestId("compositor")).toBeVisible();
  // o botão voltar do aparelho também fecha a folha
  await chip.tap();
  await expect(cel.getByTestId("folha-artifact")).toBeVisible();
  await cel.goBack();
  await expect(cel.getByTestId("folha-artifact")).toHaveCount(0);
  await expect(cel.getByTestId("mobile-shell")).toBeVisible(); // continua no app
});

test("celular: o aviso do push (/#fila) abre direto no cartão de decisão pendente", async () => {
  const caixa = cel.getByRole("textbox", { name: "Mensagem para a sessão" });
  await caixa.fill("preciso de permissão");
  await cel.getByRole("button", { name: "Enviar", exact: true }).tap();
  await expect(cel.getByRole("button", { name: /^Permitir uma vez$/ }).last()).toBeVisible({ timeout: 15_000 });
  // sai da conversa, recarrega pelo link do aviso e cai de novo no cartão
  // navegação completa com o hash (about:blank antes): goto + reload deixava o hashchange correr contra o reload, e o hash já
  // consumido (replaceState) fazia o app abrir sem a rota do aviso
  await cel.goto("about:blank");
  await cel.goto(`http://${addr}/#fila`);
  await expect(cel.getByTestId("chat-movel")).toBeVisible({ timeout: 20_000 });
  await expect(cel.getByRole("button", { name: /^Permitir uma vez$/ }).last()).toBeInViewport({ timeout: 15_000 });
  expect(cel.url()).not.toContain("#fila");
  await cel.getByRole("button", { name: /^Permitir uma vez$/ }).last().tap();
  await expect(cel.getByTestId("ask-resolvido").last()).toContainText("Permitido por você", { timeout: 15_000 });
});

test("borda: o aparelho lê e conversa, mas não troca o modo nem copia anexo para o Mac", async () => {
  const h = { Authorization: `Bearer ${tokenDoAparelho}`, "Content-Type": "application/json" };
  const id = "019357a0-0000-7000-8000-000000000c01";
  expect((await fetch(`http://${addr}/v1/sessions/${id}/conversation`, { headers: h })).status).toBe(200);
  expect((await fetch(`http://${addr}/v1/sessions/${id}/mode`, { method: "POST", headers: h, body: JSON.stringify({ mode: "terminal" }) })).status).toBe(403);
  expect((await fetch(`http://${addr}/v1/sessions/${id}/anexos`, { method: "POST", headers: h, body: "x" })).status).toBe(403);
});
