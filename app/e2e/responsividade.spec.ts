// Plano 274: varredura de responsividade em 360, 600, 900 e 1280 px (cliente web, Chromium sem janela) contra `podiumd --fake` com a sessão de chat.
// Só roda com PODIUM_RESP_DIR (pasta dos prints; o e2e normal não gera arquivo). PODIUM_RESP_PREFIXO = "antes" | "depois"; PODIUM_RESP_WEB = dist a servir.
// Afirma o que o dono pediu (menu de modelo e submenu "Mais modelos" inteiros dentro da janela) e REGISTRA o resto (rolagem horizontal, botão fora da tela,
// alvo de toque < 32 px) em responsividade-<prefixo>.json, que o PR resume.
import { chromium, expect, test, type Browser, type BrowserContext, type Page } from "@playwright/test";
import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { contextoSemTour } from "./sem-tour";

const appDir = resolve(import.meta.dirname, "..");
const daemonDir = resolve(appDir, "../daemon");
const saida = process.env.PODIUM_RESP_DIR ?? "";
const prefixo = process.env.PODIUM_RESP_PREFIXO ?? "depois";
const web = process.env.PODIUM_RESP_WEB || join(appDir, "dist");
const LARGURAS = [360, 600, 900, 1280];
const ALTURA = 800;

test.skip(!saida, "defina PODIUM_RESP_DIR para gerar os prints");

let tmp: string;
let addr: string;
let daemon: ChildProcess | null = null;
let browser: Browser;
let ctx: BrowserContext;
let page: Page;
const relatorio: Record<string, unknown> = {};

const portaLivre = () =>
  new Promise<number>((ok, err) => {
    const s = createServer();
    s.listen(0, "127.0.0.1", () => {
      const p = (s.address() as { port: number }).port;
      s.close(() => ok(p));
    });
    s.on("error", err);
  });

test.beforeAll(async () => {
  mkdirSync(saida, { recursive: true });
  tmp = mkdtempSync(join(tmpdir(), "podium-resp-"));
  const bin = join(tmp, "podiumd");
  execFileSync("go", ["build", "-o", bin, "./cmd/podiumd"], { cwd: daemonDir });
  addr = `127.0.0.1:${await portaLivre()}`;
  daemon = spawn(bin, ["--fake"], { env: { ...process.env, PODIUM_FAKE_SAI_COM_PAI: "1", PODIUM_ADDR: addr, PODIUM_DATA_DIR: tmp, PODIUM_WEB_DIR: web, PODIUM_FAKE_CHAT: "1" }, stdio: "ignore" });
  for (let i = 0; i < 50; i++) {
    try {
      if ((await fetch(`http://${addr}/healthz`)).ok) break;
    } catch {
      /* subindo */
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  const local = readFileSync(join(tmp, "fake", "token"), "utf8").trim();
  const cria = await fetch(`http://${addr}/v1/devices`, { method: "POST", headers: { Authorization: `Bearer ${local}`, "Content-Type": "application/json" }, body: JSON.stringify({ name: "Resp e2e" }) });
  const { pair_code } = (await cria.json()) as { pair_code: string };
  const pareia = await fetch(`http://${addr}/v1/pair`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ code: pair_code }) });
  const token = ((await pareia.json()) as { token: string }).token;
  browser = await chromium.launch();
  ctx = await browser.newContext({ viewport: { width: 1280, height: ALTURA } });
  await contextoSemTour(ctx);
  await ctx.addInitScript(([a, t]) => { localStorage.setItem("podium.config", JSON.stringify({ addr: `http://${a}`, token: t })); document.documentElement.setAttribute("data-theme", "dark"); }, [addr, token]);
  page = await ctx.newPage();
});

test.afterAll(async () => {
  writeFileSync(join(saida, `responsividade-${prefixo}.json`), JSON.stringify(relatorio, null, 2));
  await ctx?.close();
  await browser?.close();
  const d = daemon;
  daemon = null;
  if (d) await new Promise<void>((ok) => { d.once("exit", () => ok()); d.kill("SIGTERM"); }); // pelo PID do filho
  if (tmp) rmSync(tmp, { recursive: true, force: true });
});

/** Problemas medidos na tela atual: rolagem horizontal da página, elementos visíveis que passam da borda e alvos de toque < 32 px. */
async function medir(p: Page) {
  return p.evaluate(() => {
    const vw = document.documentElement.clientWidth;
    const visivel = (el: Element) => {
      const r = el.getBoundingClientRect();
      const cs = getComputedStyle(el);
      return r.width > 0 && r.height > 0 && cs.visibility !== "hidden" && cs.display !== "none" && cs.opacity !== "0";
    };
    const nome = (el: Element) => `${el.tagName.toLowerCase()}${el.getAttribute("data-testid") ? `[${el.getAttribute("data-testid")}]` : ""}:${(el.getAttribute("aria-label") ?? el.textContent ?? "").trim().replace(/\s+/g, " ").slice(0, 40)}`;
    const foraDaTela: string[] = [];
    const pequenos: string[] = [];
    for (const el of Array.from(document.querySelectorAll("button, a[href], input, select, textarea, [role=button], [role=menuitem], [role=tab]"))) {
      if (!visivel(el) || el.closest("[aria-hidden=true]")) continue;
      const r = el.getBoundingClientRect();
      // dentro de um contêiner que rola na horizontal de propósito (faixa rolável) não conta como "fora da tela"
      let rola = false;
      for (let a = el.parentElement; a; a = a.parentElement) {
        const o = getComputedStyle(a).overflowX;
        if ((o === "auto" || o === "scroll" || o === "hidden") && a.scrollWidth > a.clientWidth) { rola = true; break; }
      }
      if (!rola && (r.right > vw + 1 || r.left < -1)) foraDaTela.push(nome(el));
      if (r.height < 32 && !(el instanceof HTMLInputElement && (el.type === "checkbox" || el.type === "radio"))) pequenos.push(`${nome(el)} (${Math.round(r.height)}px)`);
    }
    return { rolagemHorizontal: document.documentElement.scrollWidth - vw, foraDaTela: foraDaTela.slice(0, 12), pequenos: pequenos.slice(0, 12) };
  });
}

async function foto(nome: string, larg: number) {
  await page.waitForTimeout(250);
  await page.screenshot({ path: join(saida, `responsividade-${prefixo}-${larg}-${nome}.png`) });
  relatorio[`${larg}/${nome}`] = await medir(page);
}

async function abrirChat() {
  await page.getByRole("button", { name: /Chat de exemplo/ }).first().click();
  await expect(page.getByTestId("compositor")).toBeVisible();
  await page.getByTestId("compositor-modelo").waitFor({ timeout: 20_000 });
}

for (const larg of LARGURAS) {
  test(`${larg}px: sessões, chat, menu de modelo, dashboard e configurações`, async () => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width: larg, height: ALTURA });
    await page.goto(`http://${addr}/`);
    await page.getByRole("list", { name: "Sessões" }).or(page.getByRole("complementary", { name: "Sessões" })).first().waitFor({ timeout: 20_000 });
    await foto("sessoes", larg);

    await abrirChat();
    await page.waitForTimeout(600);
    await foto("chat", larg);

    // menu de modelo: painel e submenu inteiros dentro da janela
    await page.getByTestId("compositor-modelo").click();
    const popover = page.getByTestId("popover-compositor");
    await expect(popover).toBeVisible();
    // "antes" (código sem a correção) só registra: as asserções soft deixam o print sair e o teste ainda falha no fim
    const ex = (v: unknown, m: string) => (prefixo === "antes" ? expect.soft(v, m) : expect(v, m));
    const dentro = async (loc: ReturnType<Page["getByTestId"]>, rotulo: string) => {
      const b = await loc.boundingBox();
      expect(b, rotulo).not.toBeNull();
      ex(b!.x, `${rotulo}: borda esquerda`).toBeGreaterThanOrEqual(0);
      ex(b!.x + b!.width, `${rotulo}: borda direita`).toBeLessThanOrEqual(larg + 0.5);
      ex(b!.y, `${rotulo}: topo`).toBeGreaterThanOrEqual(0);
      ex(b!.y + b!.height, `${rotulo}: base`).toBeLessThanOrEqual(ALTURA + 0.5);
      // o recorte de um contêiner com overflow (a coluna do chat) também esconde: foi isso que cortou o submenu no print do dono
      const cortadoPor = await loc.evaluate((el) => {
        const r = el.getBoundingClientRect();
        for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
          const cs = getComputedStyle(p);
          if (cs.overflowX === "visible" && cs.overflowY === "visible") continue;
          const c = p.getBoundingClientRect();
          if (r.left < c.left - 0.5 || r.right > c.right + 0.5 || r.top < c.top - 0.5 || r.bottom > c.bottom + 0.5) return `${p.tagName.toLowerCase()}[${p.getAttribute("data-testid") ?? p.className.slice(0, 40)}]`;
        }
        return "";
      });
      ex(cortadoPor, `${rotulo}: cortado por um contêiner`).toBe("");
    };
    await dentro(popover, "menu de modelo");
    await foto("menu-modelo", larg);
    const mais = page.getByTestId("item-mais-modelos");
    if (await mais.count()) {
      await mais.click();
      await dentro(popover, "menu de modelo com submenu");
      const flut = page.getByTestId("submenu-flutuante");
      if (await flut.count()) await dentro(flut, "submenu Mais modelos");
      else await dentro(page.getByTestId("submenu-modelos"), "submenu Mais modelos empilhado");
      await foto("mais-modelos", larg);
    }
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");

    // menu "+" com Skills
    await page.getByTestId("botao-anexar").click();
    await dentro(page.getByTestId("popover-compositor"), "menu +");
    const skills = page.getByTestId("menu-skills");
    if (await skills.count()) {
      await skills.click();
      await dentro(page.getByTestId("popover-compositor"), "menu + com Skills");
      const sub = page.locator("[data-sub]").first();
      if (await sub.count()) await dentro(sub as never, "submenu Skills");
      await foto("menu-mais", larg);
    }
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");

    // diff da ferramenta Edit (o resumo recolhido abre as linhas; a de Edit abre o diff)
    await page.getByTestId("resumo-ferramentas").first().click();
    const edit = page.locator('[data-testid="linha-ferramenta"][data-tool="Edit"]').first();
    if (await edit.count()) {
      await edit.getByRole("button").first().click();
      if (await page.getByTestId("diff").count()) await page.getByTestId("diff").first().scrollIntoViewIfNeeded();
      await foto("diff", larg);
    }

    // telas: Dashboard e Configurações (barra lateral no desktop; na barra de baixo do celular)
    for (const [rotulo, nome] of [[/^Dashboard/, "dashboard"], [/^Configurações/, "configuracoes"]] as const) {
      const botao = page.getByRole("button", { name: rotulo }).first();
      if (await botao.count()) {
        await botao.click();
        await page.waitForTimeout(500);
        await foto(nome, larg);
      } else {
        relatorio[`${larg}/${nome}`] = "sem botão de navegação nesta largura";
      }
    }
    // celular: volta para a lista e passa pelas outras abas (Agentes, Aparelho)
    if (larg <= 700) {
      await page.getByRole("button", { name: "Voltar para as sessões" }).click();
      for (const aba of ["Agentes", "Aparelho"]) {
        const b = page.getByRole("button", { name: new RegExp(`^${aba}`) }).first();
        if (await b.count()) {
          await b.click();
          await page.waitForTimeout(500);
          await foto(aba.toLowerCase(), larg);
        }
      }
    }
  });
}
