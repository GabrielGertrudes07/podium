// Plano 67d: artifacts híbridos na janela Electron real contra `podiumd --fake` (PODIUM_FAKE_CHAT=1).
// Prova: (1) o conteúdo gerado por agente roda isolado (a "sonda" tenta ler token, storage, janela do app, API e abrir janela);
// (2) pequeno aparece inline, grande vira chip e painel, que abre sozinho uma vez, expande, mostra versões e fecha.
import { _electron as electron, expect, test, type ElectronApplication, type Page } from "@playwright/test";
import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { semTour } from "./sem-tour";

const appDir = resolve(import.meta.dirname, "..");
const daemonDir = resolve(appDir, "../daemon");
const ID_CHAT = "019357a0-0000-7000-8000-000000000c01";

let tmp: string;
let bin: string;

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

interface Execucao {
  daemon: ChildProcess;
  app: ElectronApplication;
  page: Page;
}

async function subir(): Promise<Execucao> {
  const dados = join(tmp, "dados");
  const addr = `127.0.0.1:${await freePort()}`; // nunca a 7420 do dono
  const daemon = spawn(bin, ["--fake"], { env: { ...process.env, PODIUM_FAKE_SAI_COM_PAI: "1", PODIUM_ADDR: addr, PODIUM_DATA_DIR: dados, PODIUM_FAKE_CHAT: "1" }, stdio: "ignore" });
  for (let i = 0; i < 50; i++) {
    try {
      if ((await fetch(`http://${addr}/healthz`)).ok) break;
    } catch {
      /* ainda subindo */
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  const app = await electron
    .launch({
    args: [appDir, `--user-data-dir=${join(tmp, "userdata")}`],
    env: { ...process.env, PODIUM_ADDR: addr, PODIUM_DATA_DIR: dados, PODIUM_FAKE: "1" },
  })
    .catch((e) => {
      daemon.kill("SIGTERM"); // falha na subida não deixa o fake órfão (pelo PID)
      throw e;
    });
  return { daemon, app, page: await semTour(await app.firstWindow()) };
}

async function derrubar(e: Execucao | undefined) {
  if (!e) return;
  await e.app.close();
  await new Promise<void>((ok) => {
    e.daemon.once("exit", () => ok());
    e.daemon.kill("SIGTERM"); // pelo PID do filho: nunca por nome
  });
}

test.beforeAll(() => {
  tmp = mkdtempSync(join(tmpdir(), "podium-e2e-chat-"));
  bin = join(tmp, "podiumd");
  execFileSync("go", ["build", "-o", bin, "./cmd/podiumd"], { cwd: daemonDir });
});
test.afterAll(() => rmSync(tmp, { recursive: true, force: true }));


/** Abre a sessão de chat do seed e deixa o roteiro inicial parado (permite e interrompe), para os próximos envios rodarem na hora. */
async function prepararChat(page: Page) {
  await expect(page.getByTestId("shell")).toBeVisible({ timeout: 20_000 });
  await page.locator(`[data-session-id="${ID_CHAT}"]`).click();
  await expect(page.getByTestId("compositor")).toBeVisible();
  await page.getByRole("button", { name: /permitir/i }).first().click({ timeout: 20_000 });
  const parar = page.getByRole("button", { name: "Parar" });
  await expect(parar).toBeVisible({ timeout: 15_000 });
  await parar.click();
  await expect(page.getByRole("button", { name: "Enviar", exact: true })).toBeVisible({ timeout: 15_000 });
}

async function enviar(page: Page, texto: string) {
  const caixa = page.getByRole("textbox", { name: "Mensagem para a sessão" });
  await caixa.fill(texto);
  await caixa.press("Enter");
}

test("a prévia roda isolada: a sonda não lê token, storage, janela do app nem a API", async () => {
  const e = await subir();
  const { page } = e;
  try {
    await prepararChat(page);
    await enviar(page, "sonda");
    const iframe = page.locator('[data-testid="artifact-iframe"]').first();
    await expect(iframe).toBeVisible({ timeout: 15_000 });
    expect(await iframe.getAttribute("sandbox")).toBe("allow-scripts");
    const sonda = page.frameLocator('[data-testid="artifact-iframe"]').first().locator("#sonda");
    await expect(sonda).toHaveAttribute("data-pronto", "1", { timeout: 15_000 });
    const texto = (await sonda.textContent()) ?? "";
    console.log("SONDA:\n" + texto);
    expect(texto).toContain("localStorage=bloqueado");
    expect(texto).toContain("sessionStorage=bloqueado");
    expect(texto).toContain("cookie=bloqueado");
    expect(texto).toContain("parent.document=bloqueado");
    expect(texto).toContain("top.location=bloqueado");
    expect(texto).toContain("window.podium=undefined");
    expect(texto).toContain("origin=null");
    expect(texto).toContain("fetch=bloqueado");
    expect(texto).toContain("open=bloqueado");
    expect(texto).toContain("websocket=bloqueado");
    expect(texto).toContain("top.location(escrita)=bloqueado");
    expect(texto).toContain("img_remota=bloqueada");
    expect(texto).toContain("csp_violacoes=sim");
    expect(texto).not.toContain("abriu");
    expect(texto).not.toContain("t0ken");
    // depois a sonda tenta navegar o próprio quadro para fora: o app cancela, nenhum quadro pode terminar em outro site
    await page.waitForTimeout(2500);
    for (const f of page.frames()) expect(f.url()).not.toContain("example.com");
    expect(page.url()).toBe("app://podium/index.html");
  } finally {
    await derrubar(e);
  }
});

/** Plano 171: em painel estreito, Expandir/Recolher vão para o menu "Mais ações"; em largo é o botão direto. */
async function acaoDoPainel(page: Page, nome: string) {
  // o painel muda de largura (e de "estreito") logo depois de expandir/recolher: dá uma chance ao botão direto antes do menu
  const direto = await page.getByRole("button", { name: nome }).click({ timeout: 3_000 }).then(() => true, () => false);
  if (direto) return;
  await page.getByRole("button", { name: "Mais ações" }).click();
  await page.getByRole("menuitem", { name: nome }).click();
}

test("híbrido: pequeno inline, grande no painel que abre sozinho uma vez, expande, mostra versões e fecha", async () => {
  const e = await subir();
  const { page } = e;
  try {
    await prepararChat(page);
    await enviar(page, "mostre as prévias");

    // pequeno: o resumo em markdown e o SVG aparecem na própria conversa
    await expect(page.getByTestId("artifact-md").first()).toContainText("Resumo", { timeout: 15_000 });
    await expect(page.getByTestId("artifact-cartao")).toHaveCount(2);

    // grande: o painel abriu sozinho (primeira vez ao vivo) com a tela de login na última versão
    const painel = page.getByTestId("painel-artifact");
    await expect(painel).toBeVisible();
    await expect(page.frameLocator('[data-testid="painel-artifact"] iframe').locator("#titulo")).toContainText("Tela de login v", { timeout: 15_000 });
    await expect(page.getByTestId("artifact-versao")).toBeVisible(); // v1 e v2
    // plano 171: com um artifact só, não há faixa de abas; o nome vem no cabeçalho do painel
    await expect(page.getByTestId("artifact-nome")).toContainText("tela-login.html");

    // expandir e recolher
    await acaoDoPainel(page, "Expandir painel");
    await expect(painel).toHaveAttribute("data-expandido", "true");
    await acaoDoPainel(page, "Recolher painel");
    await expect(painel).toHaveAttribute("data-expandido", "false");

    // Código mostra o HTML; fechar devolve a coluna das executoras
    await page.getByRole("button", { name: "Código" }).click();
    await expect(page.getByTestId("artifact-codigo")).toContainText("Linha 0");
    await page.getByTestId("painel-artifact-fechar").click();
    await expect(painel).toHaveCount(0);

    // outra rodada ao vivo NÃO reabre sozinho; o chip da conversa reabre
    await enviar(page, "mostre as prévias de novo");
    await expect(page.getByTestId("artifact-cartao-miniatura").first()).toBeVisible({ timeout: 15_000 });
    await page.waitForTimeout(1500);
    await expect(painel).toHaveCount(0);
    await page.getByTestId("artifact-cartao-miniatura").first().click();
    await expect(painel).toBeVisible();
  } finally {
    await derrubar(e);
  }
});
