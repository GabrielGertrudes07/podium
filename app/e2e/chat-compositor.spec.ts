// Plano 88: o compositor do chat como no app do Claude (seletor de modelo/esforço, menu "+", linha da IA, arrastar e soltar,
// folha de baixo no celular) contra `podiumd --fake` com a sessão de chat semeada. Porta e pasta próprias (nunca 7420).
// Com PODIUM_CAPTURAS=<pasta> grava as capturas r5-*.png.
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

test.describe.configure({ mode: "serial" });

test.beforeAll(async () => {
  tmp = mkdtempSync(join(tmpdir(), "podium-e2e-compositor-"));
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

// A sessão semeada do fake roda um roteiro (permissão, depois pergunta): o seletor só abre com o turno parado, como no app real.
async function pararTurno(page: Page) {
  const permitir = page.getByRole("button", { name: /permitir/i }).first();
  if (await permitir.waitFor({ state: "visible", timeout: 20_000 }).then(() => true, () => false)) await permitir.click();
  const parar = page.getByRole("button", { name: "Parar" });
  if (await parar.waitFor({ state: "visible", timeout: 15_000 }).then(() => true, () => false)) await parar.click();
  await expect(page.getByRole("button", { name: "Enviar", exact: true })).toBeVisible({ timeout: 15_000 });
}

test("mesa: seletor troca o esforço pelo PATCH, a linha da IA e o menu + aparecem", async () => {
  await mesa.goto(`http://${addr}/`);
  await mesa.getByRole("button", { name: /Chat de exemplo/ }).first().click();
  const compositor = mesa.getByTestId("compositor");
  await expect(compositor).toBeVisible();
  await expect(mesa.getByTestId("aviso-ia")).toHaveText("O Claude é uma IA e pode cometer erros.");
  await expect(mesa.getByTestId("dica-compositor")).toHaveCount(0);

  await pararTurno(mesa);
  const seletor = mesa.getByTestId("compositor-modelo");
  await expect(seletor).toContainText("Alto");
  await seletor.click();
  await expect(mesa.getByTestId("menu-modelo")).toBeVisible();
  await expect(mesa.getByTestId("chip-permissoes")).toHaveAttribute("aria-label", /^Permissões: /); // plano 11: o chip de permissões fica ao lado do seletor, fora do menu do modelo
  if (capturas) await mesa.screenshot({ path: join(capturas, "r5-compositor-seletor-mesa.png") });
  await mesa.getByTestId("item-esforco").click(); // o esforço virou submenu do menu do modelo
  await mesa.getByTestId("submenu-esforco").getByRole("menuitemradio", { name: /^Máx/ }).click();
  await expect(mesa.getByTestId("compositor-modelo")).toContainText("Máx", { timeout: 10_000 });
  await expect(mesa.getByTestId("menu-modelo")).toHaveCount(0); // fechou depois de trocar

  await mesa.getByTestId("botao-anexar").click();
  await expect(mesa.getByTestId("menu-anexo")).toContainText("20 MB");
  if (capturas) await mesa.screenshot({ path: join(capturas, "r5-compositor-menu-anexo-mesa.png") });
  await mesa.keyboard.press("Escape");
  await expect(mesa.getByTestId("menu-anexo")).toHaveCount(0);

  // soltar uma imagem na caixa mostra a miniatura removível
  const dt = await mesa.evaluateHandle(() => {
    const d = new DataTransfer();
    d.items.add(new File([new Uint8Array([137, 80, 78, 71])], "print.png", { type: "image/png" }));
    return d;
  });
  await mesa.getByTestId("caixa-compositor").dispatchEvent("dragover", { dataTransfer: dt });
  await expect(mesa.getByTestId("soltar-aqui")).toBeVisible();
  if (capturas) await mesa.screenshot({ path: join(capturas, "r5-compositor-arrastando-mesa.png") });
  await mesa.getByTestId("caixa-compositor").dispatchEvent("drop", { dataTransfer: dt });
  await expect(mesa.getByTestId("anexos-chat").getByRole("img", { name: "print.png" })).toBeVisible();
  await mesa.getByRole("button", { name: "Tirar o anexo print.png" }).click();
  await expect(mesa.getByTestId("anexos-chat")).toHaveCount(0);
});

// Plano 42: clicar na miniatura abre a foto ampliada (diálogo com object-contain); Esc fecha e devolve o foco.
test("mesa: clicar na imagem anexada abre o visualizador ampliado", async () => {
  await mesa.goto(`http://${addr}/`);
  await mesa.getByRole("button", { name: /Chat de exemplo/ }).first().click();
  await expect(mesa.getByTestId("compositor")).toBeVisible();
  const dt = await mesa.evaluateHandle(async () => {
    const c = document.createElement("canvas");
    c.width = 960;
    c.height = 600;
    const g = c.getContext("2d")!;
    const grad = g.createLinearGradient(0, 0, 960, 600);
    grad.addColorStop(0, "#2f6fed");
    grad.addColorStop(1, "#18a058");
    g.fillStyle = grad;
    g.fillRect(0, 0, 960, 600);
    g.fillStyle = "#fff";
    g.font = "bold 64px sans-serif";
    g.fillText("Print de exemplo", 220, 320);
    const blob = await new Promise<Blob>((ok) => c.toBlob((b) => ok(b!), "image/png"));
    const d = new DataTransfer();
    d.items.add(new File([blob], "print-grande.png", { type: "image/png" }));
    return d;
  });
  await mesa.getByTestId("caixa-compositor").dispatchEvent("drop", { dataTransfer: dt });
  const mini = mesa.getByRole("button", { name: "Ampliar print-grande.png" });
  await expect(mini).toBeVisible();
  await mini.click();
  const dialogo = mesa.getByRole("dialog", { name: "print-grande.png" });
  await expect(dialogo).toBeVisible();
  await expect(mesa.getByTestId("visualizador-imagem")).toBeVisible();
  if (capturas) {
    await mesa.waitForTimeout(500); // fim da animação de entrada: o print mostra o estado final
    await mesa.screenshot({ path: join(capturas, "p42-visualizador-mesa.png") });
  }
  await mesa.keyboard.press("Escape");
  await expect(dialogo).toHaveCount(0);
  await expect(mini).toBeFocused();
  await mesa.getByRole("button", { name: "Tirar o anexo print-grande.png" }).click();
});

test("celular: o seletor vira folha de baixo com alvos de 44 px e troca pelo token do aparelho", async () => {
  await cap.goto(`http://${addr}/`);
  await cap.getByRole("list", { name: "Sessões" }).getByRole("button", { name: /Chat de exemplo/ }).click();
  await expect(cap.getByTestId("compositor")).toBeVisible();
  await expect(cap.getByTestId("aviso-ia")).toHaveCount(0); // no celular o aviso da IA não aparece (Compositor.tsx: !celular)
  await pararTurno(cap);
  const gatilho = cap.getByTestId("compositor-modelo");
  expect((await gatilho.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  await gatilho.click();
  await expect(cap.getByTestId("folha-fundo")).toBeVisible();
  const folha = cap.getByTestId("popover-compositor");
  await expect(folha).toHaveAttribute("data-folha", "true");
  await expect(folha.getByRole("menuitem").first()).toBeVisible();
  for (const item of await folha.getByRole("menuitem").all()) expect((await item.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  await cap.getByTestId("item-esforco").click(); // o esforço virou submenu do menu do modelo
  const niveis = cap.getByTestId("submenu-esforco").getByRole("menuitemradio");
  for (const nivel of await niveis.all()) expect((await nivel.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  if (capturas) await cap.screenshot({ path: join(capturas, "r5-compositor-folha-celular.png") });
  await niveis.filter({ hasText: /^Baixo/ }).click(); // o PATCH passa pela borda do dispositivo
  await expect(cap.getByTestId("compositor-modelo")).toContainText("Baixo", { timeout: 10_000 });
  await expect(cap.getByTestId("erro-modelo")).toHaveCount(0);
  const m = await cap.evaluate(() => ({ larg: document.documentElement.scrollWidth, vis: document.documentElement.clientWidth }));
  expect(m.larg).toBeLessThanOrEqual(m.vis);
});
