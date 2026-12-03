// Playwright mínimo: abre a janela Electron real contra `podiumd --fake` (build de dist/ já feito por `pnpm e2e`).
import { _electron as electron, expect, test, type ElectronApplication, type Page } from "@playwright/test";
import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:net";
import { homedir, tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { semTour } from "./sem-tour";

const appDir = resolve(import.meta.dirname, "..");
const daemonDir = resolve(appDir, "../daemon");

let tmp: string;
let bin: string;
let addr: string;
let daemon: ChildProcess | null = null;
let app: ElectronApplication;
let page: Page;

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

async function startDaemon() {
  daemon = spawn(bin, ["--fake"], {
    env: { ...process.env, PODIUM_ADDR: addr, PODIUM_DATA_DIR: tmp, PODIUM_FAKE_SAI_COM_PAI: "1" },
    stdio: "ignore",
  });
  for (let i = 0; i < 50; i++) {
    try {
      if ((await fetch(`http://${addr}/healthz`)).ok) return;
    } catch {
      /* ainda subindo */
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error("podiumd --fake não subiu");
}

async function stopDaemon() {
  const d = daemon;
  daemon = null;
  if (!d) return;
  await new Promise<void>((ok) => {
    d.once("exit", () => ok());
    d.kill("SIGTERM");
  });
}

test.describe.configure({ mode: "serial" });

const rows = () => page.locator(".xterm-rows");

test.beforeAll(async () => {
  tmp = mkdtempSync(join(tmpdir(), "podium-e2e-"));
  bin = join(tmp, "podiumd");
  execFileSync("go", ["build", "-o", bin, "./cmd/podiumd"], { cwd: daemonDir });
  addr = `127.0.0.1:${await freePort()}`;
  await startDaemon();
  app = await electron.launch({
    args: [appDir, `--user-data-dir=${join(tmp, "userdata")}`],
    env: { ...process.env, PODIUM_ADDR: addr, PODIUM_DATA_DIR: tmp, PODIUM_FAKE: "1" },
  });
  page = await semTour(await app.firstWindow());
});

test.afterAll(async () => {
  await app?.close();
  await stopDaemon();
  if (pastaHome) rmSync(pastaHome, { recursive: true, force: true });
});

// O autocompletar só enxerga pastas dentro do home (regra do daemon): o teste cria uma pasta temporária lá e a remove no fim.
let pastaHome = "";

test("lista as sessões do daemon com status em texto e o custo total no canto do cartão (09cc422)", async () => {
  await expect(page).toHaveTitle("Podium");
  const item = page.locator('[data-session-id]', { hasText: "Revisão pós-Core" }).first();
  await expect(item).toBeVisible();
  await expect(item).toContainText("ativa");
  await expect(item.getByTestId("custo-cartao")).toHaveText(/^US\$ \d+,\d{2}$/); // 09cc422: o total fica no canto do cartão (a divisão, no title)
  await expect(item).toHaveAttribute("title", /US\$ \d+,\d{2}/);
  await expect(page.getByRole("region", { name: "Sessões" })).toContainText("Plataforma de agentes");
  await expect(page.getByRole("heading", { name: /^(Pessoal|Trabalho)$/ })).toHaveCount(0);
  // executoras da orquestradora selecionada à direita
  await expect(page.getByRole("complementary", { name: "Executoras" })).toContainText("04a · migrations");
});

test("terminal: a saída do fake aparece e o que digito volta (eco)", async () => {
  await expect(rows()).toContainText("Lendo o escopo da tarefa", { timeout: 10_000 });
  await expect(rows()).toContainText("(s/n)>", { timeout: 15_000 }); // roteiro terminou: sem intercalar com a digitação
  await page.locator(".xterm-helper-textarea").focus();
  await page.keyboard.type("oi podium");
  await expect(rows()).toContainText("oi podium");
});

test("anexar de novo (trocar de sessão e voltar) não duplica a saída", async () => {
  await page.locator('[data-session-id]', { hasText: "Câmeras da Filial A" }).first().click();
  await expect(rows()).toContainText("Lendo o escopo da tarefa", { timeout: 10_000 });
  await page.locator('[data-session-id]', { hasText: "Revisão pós-Core" }).first().click();
  await expect(rows()).toContainText("Escrevendo o teste que falha primeiro", { timeout: 10_000 });
  const txt = (await rows().innerText()).match(/Lendo o escopo da tarefa/g) ?? [];
  expect(txt).toHaveLength(1);
});

test("plano 79 (C): o cartão da sessão é enxuto: status em texto, modelo e selo Orquestradora; conta, custo e git ficam nos detalhes", async () => {
  const item = page.locator("[data-session-id]", { hasText: "Revisão pós-Core" }).first();
  await expect(item).toContainText("ativa");
  await expect(item.getByTestId("modelo-cartao")).toBeVisible();
  await expect(item.getByTestId("selo-papel")).toHaveText("Orquestradora");
  await expect(item.getByTestId("conta-cartao")).toHaveCount(0);
  await expect(item.getByTestId("git-selos")).toHaveCount(0);
});

test("plano 16, item F: sem campo de busca; com a coluna em 280 px, o filtro de conta fica numa linha só, sem corte (plano 70: sem filtro de área)", async () => {
  const aside = page.getByRole("complementary", { name: "Sessões" });
  await expect(page.getByRole("searchbox", { name: "Buscar sessão" })).toHaveCount(0);
  await aside.evaluate((e) => e.style.setProperty("--col-esq", "280px"));
  try {
    // plano 172: o filtro de conta fica recolhido atrás do botão de filtros da lista
    await page.getByRole("button", { name: "Filtros da lista" }).click();
    const m = await page.getByTestId("filtros").evaluate((bloco) => {
      const f = Array.from(bloco.children).map((c) => c.getBoundingClientRect());
      return {
        qtd: f.length,
        mesmaLinha: f.every((r) => Math.abs(r.top - f[0]!.top) < 1),
        cabe: bloco.scrollWidth <= bloco.clientWidth + 1,
        altura: Math.round(bloco.getBoundingClientRect().height),
        larguras: f.map((r) => Math.round(r.width)),
      };
    });
    expect(m.qtd).toBe(1);
    expect(m.mesmaLinha).toBe(true);
    expect(m.cabe).toBe(true);
    expect(m.altura).toBe(40);
    expect(m.larguras.every((w) => w >= 100)).toBe(true); // "Contas" cabe inteiro
  } finally {
    await aside.evaluate((e) => e.style.removeProperty("--col-esq"));
  }
});

test("plano 23: o fadeIn do GSAP no app real não tira o <main> do DOM nem derruba o foco do cabeçalho", async () => {
  await page.locator("[data-session-id]", { hasText: "Revisão pós-Core" }).first().click();
  await page.getByRole("main", { name: "Terminal" }).waitFor();
  await page.waitForTimeout(500); // termina a animação da seleção anterior
  await page.evaluate(() => {
    const w = window as unknown as { __remocoes: string[] };
    w.__remocoes = [];
    new MutationObserver((ms) => {
      for (const m of ms) m.removedNodes.forEach((n) => n instanceof Element && (n.tagName === "MAIN" || n.querySelector("main")) && w.__remocoes.push(n.tagName));
    }).observe(document.body, { subtree: true, childList: true });
  });
  // troca a seleção (dispara o fadeIn) e, na hora, leva o foco ao botão ⋯ do cabeçalho
  await page.locator("[data-session-id]", { hasText: "Câmeras da Filial A" }).first().click();
  const gatilho = page.getByRole("main", { name: "Terminal" }).locator("[data-menu-gatilho]");
  await gatilho.focus();
  await page.waitForTimeout(700); // além dos 300 ms máximos da animação
  const r = await page.evaluate(() => ({
    remocoes: (window as unknown as { __remocoes: string[] }).__remocoes,
    foco: document.activeElement?.hasAttribute("data-menu-gatilho") ?? false,
    estilo: document.querySelector("main[aria-label=Terminal]")?.getAttribute("style") ?? "",
  }));
  expect(r.remocoes).toEqual([]);
  expect(r.foco).toBe(true);
  expect(r.estilo).not.toContain("opacity");
});

// Plano 23, itens A–D, medidos na janela real (o jsdom não tem layout). Larguras: normal, coluna central estreita e modo foco.
for (const caso of [
  { nome: "normal", janela: [1500, 900], colunas: [300, 320], foco: false },
  { nome: "central-estreita", janela: [1100, 900], colunas: [340, 340], foco: false },
  { nome: "modo-foco", janela: [1280, 900], colunas: [300, 320], foco: true },
] as const) {
  test(`plano 23: cabeçalho e coluna de executoras sem corte nem quebra feia (${caso.nome})`, async () => {
    await app.evaluate(({ BrowserWindow }, [w, h]) => BrowserWindow.getAllWindows()[0]!.setSize(w, h), [...caso.janela]);
    await page.locator("[data-session-id]", { hasText: "Revisão pós-Core" }).first().click();
    await expect(page.getByTestId("cabecalho-sessao")).toBeVisible();
    await page.getByTestId("colunas").evaluate((e, [esq, dir]) => {
      e.style.setProperty("--col-esq", `${esq}px`);
      e.style.setProperty("--col-dir", `${dir}px`);
    }, [...caso.colunas]);
    // Foco do teclado no terminal por clique (Enter na lista agora abre a tela inteira, plano 30: o cabeçalho sai da tela).
    if (caso.foco) await page.getByTestId("terminal").click();
    await page.waitForTimeout(500);
    const m = await page.evaluate(() => {
      const q = (id: string) => document.querySelector<HTMLElement>(`[data-testid="${id}"]`);
      const cabeVisivel = (el: HTMLElement | null) => !!el && el.scrollWidth <= el.clientWidth + 1 && el.getClientRects().length === 1;
      const status = q("cabecalho-status")!;
      const abas = Array.from(document.querySelectorAll<HTMLElement>('[role=tablist][aria-label="Painel da sessão"] [role=tab]'));
      const caixas = abas.map((a) => a.getBoundingClientRect());
      const l1 = q("cabecalho-linha-1")!.getBoundingClientRect();
      const lista = document.querySelector<HTMLElement>('[role=tablist][aria-label="Painel da sessão"]')!;
      const cont = q("contador-executoras");
      const titulosCartao = Array.from(document.querySelectorAll<HTMLElement>('aside[aria-label=Executoras] [data-session-id] span.line-clamp-2'));
      const ctx = q("contexto-valor")!;
      const barra = document.querySelector<HTMLElement>("[role=meter]");
      return {
        central: Math.round(document.querySelector("main[aria-label=Terminal]")!.getBoundingClientRect().width),
        status: cabeVisivel(status) && cabeVisivel(status.firstElementChild as HTMLElement),
        statusTexto: status.textContent,
        modeloSumiu: q("cabecalho-modelo") === null, // pedido do dono 30/11: modelo e esforço saem do cabeçalho
        linha1Altura: Math.round(l1.height),
        abasUmaLinha: caixas.every((c) => Math.abs(c.top - caixas[0]!.top) < 1 && c.height <= 46),
        abasSemRolagem: lista.scrollWidth <= lista.clientWidth + 1,
        abasTextos: abas.map((a) => a.textContent),
        contexto: cabeVisivel(ctx) && ctx.getClientRects().length === 1,
        contextoTexto: ctx.textContent,
        barra: barra ? Math.round(barra.getBoundingClientRect().width) : null,
        modeloConta: q("modelo-conta") === null, // plano 65: modelo · conta saíram do cabeçalho
        contador: cont ? cabeVisivel(cont) : null,
        contadorTexto: cont?.textContent ?? "",
        titulosCartao: titulosCartao.every((t) => t.getBoundingClientRect().height <= 2 * parseFloat(getComputedStyle(t).lineHeight) + 1),
        semRolagemHorizontal: document.documentElement.scrollWidth <= document.documentElement.clientWidth,
      };
    });
    expect(m.status, `status ${m.statusTexto}`).toBe(true);
    expect(m.modeloSumiu, "modelo e esforço não aparecem no cabeçalho").toBe(true); // o custo também saiu (plano 79)
    expect(m.linha1Altura).toBeLessThanOrEqual(48);
    expect(m.abasUmaLinha, `abas ${m.abasTextos}`).toBe(true);
    expect(m.abasSemRolagem, `central ${m.central}px`).toBe(true);
    expect(m.contexto, `contexto ${m.contextoTexto}`).toBe(true);
    expect(m.barra === null || m.barra >= 64).toBe(true);
    expect(m.modeloConta, "modelo · conta não aparecem no cabeçalho").toBe(true);
    expect(m.contador, m.contadorTexto).not.toBe(false);
    expect(m.titulosCartao).toBe(true);
    expect(m.semRolagemHorizontal).toBe(true);
    // Capturas do PR (docs/capturas/plano-23): só regrava com PODIUM_CAPTURAS=1, para o e2e normal não sujar o repositório.
    if (process.env.PODIUM_CAPTURAS) await page.screenshot({ path: join(appDir, `../docs/capturas/plano-65/depois-${caso.nome}.png`) });
    if (caso.foco) await page.keyboard.press("Escape");
  });
}

test("plano 30: Enter abre a sessão em tela inteira na janela real, Ctrl+Q volta ao layout de antes e o foco acompanha", async () => {
  await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0]!.setSize(1280, 900));
  const lista = page.getByRole("complementary", { name: "Sessões" });
  const cartao = lista.locator("[data-session-id]", { hasText: "Revisão pós-Core" }).first();
  await cartao.click();
  const centro = page.locator("main[aria-label=Terminal]");
  const caixa = async () => (await centro.boundingBox())!;
  const antes = await caixa();
  const colEsq = await page.getByTestId("colunas").evaluate((e) => e.style.getPropertyValue("--col-esq"));
  if (process.env.PODIUM_CAPTURAS) await page.screenshot({ path: join(appDir, "../docs/capturas/plano-30/antes.png") });

  await cartao.press("Enter");
  await expect(page.getByTestId("barra-tela-inteira")).toBeVisible();
  await page.waitForTimeout(400); // animação (≤ 200 ms) + fit
  const janela = await page.evaluate(() => ({ w: window.innerWidth, h: window.innerHeight }));
  const cheia = await caixa();
  expect(cheia.x).toBe(0);
  expect(cheia.y).toBe(0);
  expect(Math.round(cheia.width)).toBe(janela.w);
  expect(Math.round(cheia.height)).toBe(janela.h);
  expect(await page.evaluate(() => !!document.activeElement?.closest(".xterm"))).toBe(true); // teclado já no terminal
  expect(await lista.isVisible()).toBe(false); // visibility: hidden
  await page.keyboard.press("Escape"); // pertence ao agente: não sai
  await expect(page.getByTestId("barra-tela-inteira")).toBeVisible();
  if (process.env.PODIUM_CAPTURAS) await page.screenshot({ path: join(appDir, "../docs/capturas/plano-30/depois.png") });

  await page.keyboard.press("Control+q");
  await expect(page.getByTestId("barra-tela-inteira")).toHaveCount(0);
  await page.waitForTimeout(400);
  const volta = await caixa();
  expect(Math.abs(volta.width - antes.width)).toBeLessThanOrEqual(1);
  expect(Math.abs(volta.height - antes.height)).toBeLessThanOrEqual(1);
  expect(await page.getByTestId("colunas").evaluate((e) => e.style.getPropertyValue("--col-esq"))).toBe(colEsq);
  expect(await lista.isVisible()).toBe(true);
  expect(await page.evaluate(() => document.activeElement?.getAttribute("data-session-id") ?? "")).not.toBe(""); // foco no cartão
});

// Plano 35: o FitAddon lê a altura do pai do xterm com padding incluso; com `p-3` nesse pai sobravam 24 px de linhas além da área
// e o rodapé do agente (caixa de entrada do Codex) ficava cortado. Mede na janela real: a tela do xterm cabe na área, com sobra menor que uma linha.
test("plano 35: o terminal ocupa exatamente a área visível, sem cortar a última linha (janela normal, redimensionada e tela inteira)", async () => {
  const cartao = page.locator("[data-session-id]", { hasText: "Revisão pós-Core" }).first();
  await cartao.click();
  const [larg0, alt0] = await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0]!.getSize());
  const medir = () =>
    page.getByTestId("terminal").evaluate((host) => {
      const tela = host.querySelector<HTMLElement>(".xterm-screen")!.getBoundingClientRect();
      const area = host.getBoundingClientRect();
      const cs = getComputedStyle(host);
      const linhas = host.querySelectorAll(".xterm-rows > div").length;
      return {
        padding: parseFloat(cs.paddingTop) + parseFloat(cs.paddingBottom),
        passou: tela.bottom - area.bottom, // > 0: a última linha sai da área
        sobra: area.height - tela.height, // < uma linha: nenhuma linha cabia a mais
        celula: tela.height / linhas,
      };
    });
  for (const [w, h] of [[1500, 900], [1280, 700], [1100, 1000]]) {
    await app.evaluate(({ BrowserWindow }, [lw, lh]) => BrowserWindow.getAllWindows()[0]!.setSize(lw, lh), [w, h]);
    await page.waitForTimeout(600);
    const m = await medir();
    expect(m.padding, `${w}x${h}: o elemento medido pelo fit não pode ter padding`).toBe(0);
    expect(m.passou, `${w}x${h}: a tela do xterm passa da área em ${m.passou}px`).toBeLessThanOrEqual(0.5);
    expect(m.sobra, `${w}x${h}: sobra ${m.sobra}px (linha de ${m.celula}px) sem uso`).toBeLessThan(m.celula);
  }
  await cartao.press("Enter"); // tela inteira
  await expect(page.getByTestId("barra-tela-inteira")).toBeVisible();
  await page.waitForTimeout(600);
  const cheia = await medir();
  expect(cheia.passou).toBeLessThanOrEqual(0.5);
  expect(cheia.sobra).toBeLessThan(cheia.celula);
  await page.keyboard.press("Control+q");
  await expect(page.getByTestId("barra-tela-inteira")).toHaveCount(0);
  await app.evaluate(({ BrowserWindow }, [lw, lh]) => BrowserWindow.getAllWindows()[0]!.setSize(lw, lh), [larg0, alt0]); // não vaza o tamanho para os testes seguintes
});

test("plano 14, item A: arrastar a divisória muda a largura, recarregar o app mantém, duplo clique volta ao padrão", async () => {
  const alca = page.getByRole("separator", { name: "Largura da coluna Sessões" });
  const largura = async () => Number(await alca.getAttribute("aria-valuenow"));
  const lateral = () => page.getByRole("complementary", { name: "Sessões" }).evaluate((e) => Math.round(e.getBoundingClientRect().width));
  await alca.dblclick(); // começa do padrão
  expect(await largura()).toBe(320);
  const box = (await alca.boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width / 2 + 60, box.y + box.height / 2, { steps: 6 });
  await page.mouse.up();
  expect(await largura()).toBe(380);
  expect(await lateral()).toBe(380);
  // direita também arrasta, para o lado oposto
  const dir = page.getByRole("separator", { name: "Largura da coluna Executoras" });
  const caixaDir = (await dir.boundingBox())!;
  await page.mouse.move(caixaDir.x + caixaDir.width / 2, caixaDir.y + caixaDir.height / 2);
  await page.mouse.down();
  await page.mouse.move(caixaDir.x + caixaDir.width / 2 - 40, caixaDir.y + caixaDir.height / 2, { steps: 4 });
  await page.mouse.up();
  expect(Number(await dir.getAttribute("aria-valuenow"))).toBe(340);
  // sem rolagem horizontal da página
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  // fechar e abrir: a largura volta como estava
  await page.reload();
  await expect(page.getByRole("separator", { name: "Largura da coluna Sessões" })).toHaveAttribute("aria-valuenow", "380");
  await expect(page.getByRole("separator", { name: "Largura da coluna Executoras" })).toHaveAttribute("aria-valuenow", "340");
  expect(await lateral()).toBe(380);
  // por teclado e duplo clique
  await page.getByRole("separator", { name: "Largura da coluna Sessões" }).focus();
  await page.keyboard.press("ArrowLeft");
  await expect(page.getByRole("separator", { name: "Largura da coluna Sessões" })).toHaveAttribute("aria-valuenow", "364");
  await page.getByRole("separator", { name: "Largura da coluna Sessões" }).dblclick();
  await page.getByRole("separator", { name: "Largura da coluna Executoras" }).dblclick();
  await expect(page.getByRole("separator", { name: "Largura da coluna Sessões" })).toHaveAttribute("aria-valuenow", "320");
  await expect(page.getByRole("separator", { name: "Largura da coluna Executoras" })).toHaveAttribute("aria-valuenow", "300");
  await expect(rows()).toContainText("Lendo o escopo da tarefa", { timeout: 10_000 }); // o terminal reanexou depois do reload
});

test("plano 14, item C: Enter na lista foca o terminal, Esc vai para a sessão, só Ctrl+Q sai; borda e rótulo acompanham", async () => {
  const cartao = page.locator("[data-session-id]", { hasText: "Revisão pós-Core" }).first();
  const chat = page.getByTestId("chat");
  const campo = page.locator(".xterm-helper-textarea");
  await expect(rows()).toContainText("(s/n)>", { timeout: 15_000 });
  // fora do foco: teclas na lista não vão ao terminal (texto sem as letras de atalho p/e/m/f, que agem na sessão selecionada)
  await cartao.focus();
  await expect(chat).toHaveAttribute("data-foco", "false");
  await page.keyboard.type("xyz-vwk-zonk");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("ArrowUp");
  await page.waitForTimeout(300);
  await expect(rows()).not.toContainText("xyz-vwk-zonk");
  const corBorda = () => page.getByRole("main", { name: "Terminal" }).evaluate((e) => getComputedStyle(e).borderTopColor);
  const corFora = await corBorda();
  // Enter: o teclado vai direto ao terminal, sem clicar no campo
  await cartao.focus();
  await page.keyboard.press("Enter");
  await expect(campo).toBeFocused();
  await expect(chat).toHaveAttribute("data-foco", "true");
  await expect(page.getByTestId("rotulo-foco")).toHaveText("foco: Ctrl+Q sai");
  await expect.poll(corBorda).not.toBe(corFora); // borda destacada em foco (a transição leva um instante)
  await page.keyboard.type("direto-no-chat");
  await expect(rows()).toContainText("direto-no-chat");
  // Esc NÃO sai: continua em foco (o Esc pertence ao agente)
  await page.keyboard.press("Escape");
  await expect(campo).toBeFocused();
  await expect(chat).toHaveAttribute("data-foco", "true");
  // Ctrl+Q sai e devolve o teclado ao cartão
  await page.keyboard.press("Control+q");
  await expect(chat).toHaveAttribute("data-foco", "false");
  await expect(page.getByTestId("rotulo-foco")).toHaveCount(0);
  await expect(cartao).toBeFocused();
  await expect.poll(corBorda).toBe(corFora); // a borda volta ao discreto
  // clicar em outra sessão com o mouse mantém o foco desligado
  await page.locator("[data-session-id]", { hasText: "Câmeras da Filial A" }).first().click();
  await expect(chat).toHaveAttribute("data-foco", "false");
  await page.locator("[data-session-id]", { hasText: "Revisão pós-Core" }).first().click();
  await expect(rows()).toContainText("Escrevendo o teste que falha primeiro", { timeout: 10_000 });
});

test("plano 15: arrastar arquivos (drop real do SO) insere os caminhos escapados no prompt, sem Enter; Cmd+V de imagem manda Ctrl+V", async () => {
  await expect(rows()).toContainText("(s/n)>", { timeout: 15_000 });
  // fora das pastas voláteis (/var/folders, /tmp): o caminho vai direto, sem cópia
  const pasta = mkdtempSync(join(homedir(), "podium-e2e-capturas-"));
  const a = join(pasta, "Captura de Tela 1.png");
  const b = join(pasta, "relatório ação.pdf");
  writeFileSync(a, "x");
  writeFileSync(b, "x");
  const chat = page.getByTestId("chat");
  const caixa = (await chat.boundingBox())!;
  const x = caixa.x + caixa.width / 2;
  const y = caixa.y + caixa.height / 2;
  const cdp = await page.context().newCDPSession(page);
  const dados = { items: [], files: [a, b], dragOperationsMask: 1 };
  await cdp.send("Input.dispatchDragEvent", { type: "dragEnter", x, y, data: dados });
  await cdp.send("Input.dispatchDragEvent", { type: "dragOver", x, y, data: dados });
  await expect(page.getByTestId("solte-para-anexar")).toBeVisible();
  await cdp.send("Input.dispatchDragEvent", { type: "drop", x, y, data: dados });
  await expect(page.getByTestId("solte-para-anexar")).toHaveCount(0);
  await expect(page.getByTestId("nota-resumo")).toHaveText("Captura de Tela 1.png +1");
  await expect(page.getByTestId("nota-anexo")).toHaveAttribute("data-copiado", "false");
  // o fake devolve em eco o que o pty recebeu: o dono vê o caminho digitado no prompt e confirma com Enter
  const esc = (p: string) => p.replace(/[^\w\-.,/:@%+=~¡-￿]/g, (c) => "\\" + c);
  await expect(rows()).toContainText(esc(a).slice(-30));
  await expect(rows()).toContainText("relatório\\ ação.pdf");

  // Cmd+V com só imagem na área de transferência: o terminal recebe Ctrl+V (eco ^V no fake)
  await app.evaluate(async ({ clipboard, ClipboardItem }) => {
    const bytes = Buffer.from(
      "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
      "base64",
    );
    await clipboard.write([new ClipboardItem({ "image/png": new Blob([bytes], { type: "image/png" }) })]);
  });
  await page.locator(".xterm-helper-textarea").focus();
  // O eco do fake não mostra 0x16 (controle sem glifo): a prova é o que a página envia no WebSocket do stream.
  await page.evaluate(() => {
    const w = window as unknown as { __enviado: string[] };
    w.__enviado = [];
    const orig = WebSocket.prototype.send;
    WebSocket.prototype.send = function (d: unknown) {
      if (d instanceof ArrayBuffer || ArrayBuffer.isView(d)) w.__enviado.push(new TextDecoder().decode(d as ArrayBufferView));
      return orig.call(this, d as string);
    };
  });
  const enviado = () => page.evaluate(() => (window as unknown as { __enviado: string[] }).__enviado);
  await page.keyboard.press("Meta+v");
  await expect.poll(enviado).toEqual(["\u0016"]);
  // só texto na área de transferência: o paste normal do xterm, sem Ctrl+V
  await app.evaluate(({ clipboard }) => clipboard.writeText("so-texto"));
  await page.keyboard.press("Meta+v");
  await expect.poll(enviado).toEqual(["\u0016", "so-texto"]);
  rmSync(pasta, { recursive: true, force: true });
});

// PNG 1x1 válido (o daemon detecta o tipo pelo conteúdo, não pela extensão)
const PNG_1X1 = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
  "base64",
);

async function soltar(alvo: ReturnType<Page["locator"]>, arquivos: string[]) {
  const caixa = (await alvo.boundingBox())!;
  const x = caixa.x + caixa.width / 2;
  const y = caixa.y + caixa.height / 2;
  const cdp = await page.context().newCDPSession(page);
  const dados = { items: [], files: arquivos, dragOperationsMask: 1 };
  await cdp.send("Input.dispatchDragEvent", { type: "dragEnter", x, y, data: dados });
  await cdp.send("Input.dispatchDragEvent", { type: "dragOver", x, y, data: dados });
  await expect(page.getByTestId("solte-para-anexar")).toBeVisible();
  await cdp.send("Input.dispatchDragEvent", { type: "drop", x, y, data: dados });
  await expect(page.getByTestId("solte-para-anexar")).toHaveCount(0);
  await cdp.detach();
}

test("plano 27 caso 2: miniatura do print (caminho volátil em TemporaryItems) é COPIADA para a pasta estável e o prompt recebe o caminho da cópia", async () => {
  await expect(page.getByTestId("nota-anexo")).toHaveCount(0, { timeout: 10_000 });
  const vol = join(tmp, "TemporaryItems", "NSIRD_screencaptureui_AbC123");
  mkdirSync(vol, { recursive: true });
  const nome = "Screenshot 2026-11-29 at 00.27.03.png"; // o macOS usa NNBSP antes de AM/PM em alguns idiomas
  const orig = join(vol, nome);
  writeFileSync(orig, PNG_1X1);
  await soltar(page.getByTestId("chat"), [orig]);
  await expect(page.getByTestId("nota-resumo")).toContainText("Screenshot 2026-11-29");
  await expect(page.getByTestId("nota-anexo")).toHaveAttribute("data-copiado", "true");
  // chip discreto: sem o caminho longo, miniatura carregada de verdade (blob: liberado no CSP) e some em ~3 s
  await expect(page.getByTestId("nota-resumo")).not.toContainText("anexos/");
  await expect(page.getByTestId("anexo-miniatura")).toHaveJSProperty("complete", true);
  expect(await page.getByTestId("anexo-miniatura").evaluate((i: HTMLImageElement) => i.naturalWidth)).toBeGreaterThan(0);
  await expect(page.getByTestId("nota-anexo")).toHaveCount(0, { timeout: 6_000 });
  // a cópia existe em <data dir>/fake/anexos/<id da sessão>/, com os mesmos bytes e permissão 600
  const raiz = join(tmp, "fake", "anexos"); // o fake grava em <data dir>/fake/anexos
  const sessoes = readdirSync(raiz);
  expect(sessoes).toHaveLength(1);
  const copias = readdirSync(join(raiz, sessoes[0]!));
  expect(copias).toHaveLength(1);
  expect(copias[0]).toMatch(/^\d{8}-\d{6}.*Screenshot.*\.png$/);
  const copia = join(raiz, sessoes[0]!, copias[0]!);
  expect(readFileSync(copia).equals(PNG_1X1)).toBe(true);
  expect(statSync(copia).mode & 0o777).toBe(0o600);
  // o que o pty recebeu é o caminho da cópia, nunca o volátil
  await expect(rows()).toContainText("anexos/");
  await expect(rows()).not.toContainText("TemporaryItems");
  rmSync(vol, { recursive: true, force: true });
});

test("plano 27 caso 7: soltar no CABEÇALHO da sessão também anexa; fora da área de sessão nada acontece", async () => {
  await expect(page.getByTestId("nota-anexo")).toHaveCount(0, { timeout: 10_000 });
  const pasta = mkdtempSync(join(homedir(), "podium-e2e-cab-"));
  const f = join(pasta, "foto cabecalho.png");
  writeFileSync(f, PNG_1X1);
  const cabecalho = page.getByTestId("cabecalho-sessao") // plano 172: o cabeçalho não tem mais a borda inferior que o seletor antigo usava;
  await soltar(cabecalho, [f]);
  await expect(page.getByTestId("nota-resumo")).toHaveText("foto cabecalho.png");
  await expect(rows()).toContainText("foto\\ cabecalho.png");
  // drop na coluna de executoras (fora da área da sessão): nada é anexado nem navega
  const antes = page.url();
  const topo = page.getByRole("complementary", { name: "Executoras" }); // fora da área da sessão
  const caixa = (await topo.boundingBox())!;
  const cdp = await page.context().newCDPSession(page);
  const dados = { items: [], files: [f], dragOperationsMask: 1 };
  const x = caixa.x + caixa.width / 2;
  const y = caixa.y + caixa.height / 2;
  await cdp.send("Input.dispatchDragEvent", { type: "dragEnter", x, y, data: dados });
  await cdp.send("Input.dispatchDragEvent", { type: "dragOver", x, y, data: dados });
  await cdp.send("Input.dispatchDragEvent", { type: "drop", x, y, data: dados });
  await cdp.detach();
  await page.waitForTimeout(500);
  expect(page.url()).toBe(antes);
  await expect(page.getByTestId("solte-para-anexar")).toHaveCount(0);
  // fora da área o dragover devolve dropEffect "none" (cursor de proibido): o Chromium nem dispara o drop, então não há anexo
  await expect(page.getByTestId("nota-anexo")).toHaveCount(1);
  rmSync(pasta, { recursive: true, force: true });
});

/** Plano 217: as chaves viraram a tela de Configurações (botão na barra lateral, uma seção por vez). */
async function abrirConfiguracoes(secao: string) {
  await page.getByRole("button", { name: /^Configurações/ }).click();
  await page.getByRole("navigation", { name: "Seções de configuração" }).getByRole("button", { name: secao }).click();
}

test("tema: alterna escuro/claro e o terminal acompanha (tokens do DESIGN.md)", async () => {
  const bg = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  await abrirConfiguracoes("Aparência");
  const tema = page.getByRole("radiogroup", { name: "Tema" });
  // sistema -> escuro
  await tema.getByRole("radio", { name: /Escuro/ }).click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
  const dark = await bg();
  // escuro -> claro
  await tema.getByRole("radio", { name: /Claro/ }).click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  const light = await bg();
  expect(light).not.toBe(dark);
  expect(light).toBe("rgb(246, 246, 246)"); // 240 4% 96,5% do DESIGN.md (claro, paleta mais cinza do plano 287)
  // a tela de Configurações (plano 217) ocupa o lugar do terminal: volta às Sessões para ler o xterm
  await page.getByRole("navigation", { name: "Telas" }).getByRole("button", { name: /^Sessões/ }).click();
  await expect(page.locator(".xterm-scrollable-element")).toHaveCSS("background-color", "rgb(255, 255, 255)");
});

test("plano 47/217: Tela acesa e Retomada automática falam com o daemon pela origem do app (PUT passa no CORS)", async () => {
  const cenas: [string, string, RegExp][] = [
    ["Sistema", "Tela acesa", /^Tela acesa$/],
    ["Sessões", "Retomar sessão após erro de API", /Retomar sessão após erro de API/],
  ];
  for (const [secao, , nome] of cenas) {
    await abrirConfiguracoes(secao);
    const chave = page.getByRole("switch", { name: nome });
    const antes = await chave.getAttribute("aria-checked");
    await chave.click();
    await expect(chave).not.toHaveAttribute("aria-checked", antes ?? "", { timeout: 5000 });
    await expect(page.getByText("Não consegui falar com o Podium")).toHaveCount(0);
    await chave.click(); // devolve ao estado original
    await expect(chave).toHaveAttribute("aria-checked", antes ?? "", { timeout: 5000 });
  }
});

test("plano 46/79/217: barra lateral com o botão Configurações cabe em 900 px sem quebra de linha e sem rolagem horizontal", async () => {
  await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0]!.setSize(900, 800));
  await page.waitForTimeout(400);
  if (process.env.PODIUM_ANTES) {
    // captura do layout antigo (só para o "antes" do PR; não afirma nada)
    await page.screenshot({ path: join(appDir, "../docs/capturas/plano-46/antes-900.png") });
    return;
  }
  await expect(page.getByRole("button", { name: /^Configurações/ })).toBeVisible();
  await abrirConfiguracoes("Aparência");
  await expect(page.getByRole("radiogroup", { name: "Tema" })).toBeVisible();
  await abrirConfiguracoes("Notificações");
  await expect(page.getByRole("radiogroup", { name: /Avisos/ })).toBeVisible();
  await abrirConfiguracoes("Sistema");
  await expect(page.getByRole("switch", { name: /^Tela acesa$/ })).toBeVisible();
  await page.getByRole("button", { name: /^Sessões/ }).first().click();
  // Plano 86: o cabeçalho virou a barra lateral de ícones (76 px, vertical). A intenção do teste fica: em 900 px nada
  // corta nem rola de lado, e o botão Configurações continua inteiro dentro da janela.
  const r = await page.evaluate(() => {
    const h = document.querySelector<HTMLElement>('[data-testid="barra-lateral"]')!;
    const pref = [...h.querySelectorAll("button")].find((b) => /^Configurações/.test(b.getAttribute("aria-label") ?? b.textContent ?? ""))!.getBoundingClientRect();
    return {
      largura: Math.round(h.getBoundingClientRect().width),
      prefDentro: pref.left >= 0 && pref.right <= window.innerWidth && pref.top >= 0 && pref.bottom <= window.innerHeight,
      rolagem: document.documentElement.scrollWidth > document.documentElement.clientWidth,
    };
  });
  expect(r.largura).toBe(76);
  expect(r.prefDentro).toBe(true);
  expect(r.rolagem).toBe(false);
  if (process.env.PODIUM_CAPTURAS) await page.screenshot({ path: join(appDir, "../docs/capturas/plano-46/depois-900.png") });
  await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0]!.setSize(1280, 900));
});

test("plano 13: a etapa 1 do modal já abre com os cartões das contas (cache aquecido ao abrir o app)", async () => {
  await page.waitForTimeout(1_500); // o app já abriu há tempo: o cache de contas está aquecido
  const t0 = await page.evaluate(() => performance.now());
  await page.getByRole("button", { name: "Nova sessão" }).click();
  const dlg = page.getByRole("dialog", { name: "Nova sessão" });
  await expect(dlg.getByRole("radiogroup", { name: "Conta" }).getByRole("radio").first()).toBeVisible({ timeout: 2_000 });
  const ms = (await page.evaluate(() => performance.now())) - t0;
  console.log(`[medida] clique em Nova sessão -> cartões das contas visíveis: ${Math.round(ms)} ms`);
  expect(ms).toBeLessThan(1_000);
  await page.keyboard.press("Escape");
  await expect(dlg).toHaveCount(0);
});

test("nova sessão em 3 passos (plano 12): conta, agente e opções, pasta com Tab/Enter/Esc; conta esgotada mostra o 429", async () => {
  pastaHome = mkdtempSync(join(homedir(), "podium-e2e-"));
  mkdirSync(join(pastaHome, "projeto-alfa"));
  const nomePasta = pastaHome.split("/").pop();

  await page.getByRole("button", { name: "Nova sessão" }).click();
  const dlg = page.getByRole("dialog", { name: "Nova sessão" });
  await expect(dlg).toBeVisible();

  // passo 1: só as contas, com «X% usado»; a da última sessão já vem escolhida (plano 238); nada dos outros passos
  const contas = dlg.getByRole("radiogroup", { name: "Conta" }).getByRole("radio");
  await expect(contas.first()).toBeVisible();
  expect(await contas.count()).toBeGreaterThanOrEqual(3);
  await expect(dlg.locator('[role="radio"][aria-checked="true"]')).toHaveCount(1);
  await expect(dlg.getByTestId("cota-resumo").first()).toContainText(/\d+% usado/);
  await expect(dlg.getByRole("combobox")).toHaveCount(0);
  const continuar = dlg.getByRole("button", { name: "Continuar" });
  await expect(continuar).toBeEnabled();
  await dlg.getByRole("radio", { name: /esgotada/ }).click();
  await expect(continuar).toBeEnabled();
  await continuar.click();

  // passo 2 (plano 70): o agente é o da conta (sem seletor Claude/Codex), sem "Primeiro prompt" e sem Pessoal/Trabalho
  await expect(dlg.getByTestId("ns-agente")).toHaveText("Claude Code");
  await expect(dlg.getByRole("radio", { name: /Codex/ })).toHaveCount(0);
  await expect(dlg.getByRole("radio", { name: "Pessoal", exact: true })).toHaveCount(0);
  await expect(dlg.getByText(/prompt/i)).toHaveCount(0);
  await expect(continuar).toBeEnabled();
  await continuar.click();

  // passo 3: só a pasta; Tab completa, Enter abre (a conta esgotada devolve o 429)
  const pasta = dlg.getByRole("combobox", { name: /Pasta do projeto/ });
  await expect(pasta).toBeFocused();
  await pasta.fill(`~/${nomePasta}/pro`);
  await expect(dlg.getByRole("option", { name: "projeto-alfa/" })).toBeVisible();
  await page.keyboard.press("Tab");
  await expect(pasta).toHaveValue(`~/${nomePasta}/projeto-alfa/`);
  await expect(pasta).toBeFocused();
  // pasta que não existe: mostra o aviso de pasta nova (criar só no Enter, que o teste não aperta)
  await pasta.fill(`~/${nomePasta}/nada`);
  await expect(dlg.getByTestId("pasta-nova")).toContainText(`Será criada em ~/${nomePasta}/nada`);
  await expect(dlg.getByRole("button", { name: "Criar pasta nada" })).toBeVisible();
  // fora do home: o daemon recusa e a tela explica
  await pasta.fill("/etc/");
  await expect(dlg.getByRole("alert")).toContainText("dentro da sua pasta pessoal");
  await pasta.fill(`~/${nomePasta}/projeto-alfa/`);
  await page.keyboard.press("Enter");
  await expect(dlg.getByRole("alert")).toContainText(/cota/i);

  // Esc fecha a lista (se aberta) e depois o diálogo
  await page.keyboard.press("Escape");
  if ((await dlg.count()) > 0) await page.keyboard.press("Escape");
  await expect(dlg).toHaveCount(0);
});

const usd = (n: number) => "US$ " + n.toLocaleString("pt-BR", { minimumFractionDigits: 2, maximumFractionDigits: 2 });

/** Resumo direto da API do fake (o que a tela precisa mostrar sem recalcular). */
async function apiSummary(days: number, account?: string) {
  const token = readFileSync(join(tmp, "fake", "token"), "utf8").trim();
  const q = account ? `&account=${encodeURIComponent(account)}` : "";
  const r = await fetch(`http://${addr}/v1/cost/summary?days=${days}${q}`, { headers: { Authorization: `Bearer ${token}` } });
  expect(r.status).toBe(200);
  return (await r.json()) as {
    totals: { today_usd: number; last_7d_usd: number; month_projection_usd: number };
    by_day: { date: string; cost_usd: number }[];
    by_model: { cost_usd: number }[];
    by_account?: { key: string; cost_usd: number }[];
    by_session: { label: string; account?: string }[];
    alerts: { kind: string }[];
  };
}

test("Dashboard: os cartões, o gráfico e os alertas são os números da API (comparação fake × tela)", async () => {
  await page.getByRole("button", { name: "Dashboard" }).click();
  const dash = page.getByTestId("dashboard");
  await expect(dash).toBeVisible();
  // o fake soma custo a cada tick: tenta de novo até a tela e a API baterem no mesmo instante
  await expect(async () => {
    const api = await apiSummary(30);
    await expect(dash.getByTestId("kpis").getByRole("group", { name: "Hoje" })).toContainText(usd(api.totals.today_usd), { timeout: 1500 });
    await expect(dash.getByTestId("kpis").getByRole("group", { name: "Últimos 7 dias" })).toContainText(usd(api.totals.last_7d_usd), { timeout: 1500 });
    await expect(dash.getByTestId("kpis").getByRole("group", { name: "Projeção do mês" })).toContainText(usd(api.totals.month_projection_usd), { timeout: 1500 });
  }).toPass({ timeout: 30_000 });
  const api = await apiSummary(30);
  await expect(dash.getByTestId("day-stack")).toHaveCount(api.by_day.length); // "Todas": empilhado por conta (plano 66)
  await expect(dash.getByTestId("alert")).toHaveCount(api.alerts.length);
  if (api.alerts.length === 0) await expect(dash).toContainText("Nada a avisar.");
  // por modelo: a soma das linhas é a da API
  await expect(dash.getByRole("region", { name: "Por modelo" }).getByTestId("cost-row")).toHaveCount(api.by_model.length);
});

test("Dashboard: trocar para 7 dias refaz o GET com days=7 e o gráfico acompanha", async () => {
  const dash = page.getByTestId("dashboard");
  const pedido = page.waitForRequest((r) => r.url().includes("/v1/cost/summary?days=7"));
  await dash.getByRole("button", { name: "7 dias" }).click();
  await pedido;
  const api = await apiSummary(7);
  await expect(dash.getByTestId("day-stack")).toHaveCount(api.by_day.length);
  expect(api.by_day).toHaveLength(7);
});

test("Dashboard por conta: seletor filtra a tela, o cartão 'Por conta' e o gráfico empilhado batem com a API (2 contas)", async () => {
  const dash = page.getByTestId("dashboard");
  await dash.getByRole("button", { name: "30 dias" }).click();
  const todas = await apiSummary(30);
  const contasComUso = (todas.by_account ?? []).filter((c) => c.key !== "_sem_conta");
  expect(contasComUso.length).toBeGreaterThanOrEqual(2); // o fake tem sessões em mais de uma conta
  // Todas: cartão "Por conta" com uma linha por conta, legenda e uma pilha por dia
  const cartao = dash.getByRole("region", { name: "Por conta" });
  await expect(cartao.getByTestId("custo-conta")).toHaveCount((todas.by_account ?? []).length);
  await expect(dash.getByTestId("legenda-contas")).toBeVisible();
  await expect(dash.getByTestId("day-stack")).toHaveCount(todas.by_day.length);

  // escolhe a conta pelo seletor: refaz o GET com account= e a tela passa a mostrar só ela
  const alvo = contasComUso[0].key;
  const seletor = dash.getByRole("combobox", { name: "Conta" });
  const nome = (await seletor.locator(`option[value="${alvo}"]`).textContent())!.trim();
  const pedido = page.waitForRequest((r) => r.url().includes("/v1/cost/summary") && r.url().includes(`account=${alvo}`));
  await seletor.selectOption(alvo);
  await pedido;
  await expect(async () => {
    const so = await apiSummary(30, alvo);
    await expect(dash.getByTestId("kpis").getByRole("group", { name: "Hoje" })).toContainText(usd(so.totals.today_usd), { timeout: 1500 });
  }).toPass({ timeout: 30_000 });
  const so = await apiSummary(30, alvo);
  await expect(dash.getByTestId("day-bar")).toHaveCount(so.by_day.length); // uma conta: barras simples
  await expect(dash.getByTestId("day-stack")).toHaveCount(0);
  await expect(dash.getByTestId("kpis").getByRole("group", { name: "Hoje" })).toContainText(`só a conta ${nome}`);
  // sessões mais caras: só as da conta, cada uma com o nome dela no texto secundário
  const linhas = dash.getByRole("region", { name: /Sessões mais caras/ }).getByTestId("cost-row");
  await expect(linhas).toHaveCount(Math.min(10, so.by_session.length));
  for (const l of await linhas.all()) await expect(l).toContainText(`${nome} · `);
  // o cartão continua mostrando todas as contas e marca a escolhida
  await expect(cartao.getByTestId("custo-conta")).toHaveCount((todas.by_account ?? []).length);
  await expect(cartao.getByRole("button", { name: `Mostrando a conta ${nome}` })).toHaveAttribute("aria-pressed", "true");

  // clicar de novo na conta do cartão volta para Todas
  await cartao.getByRole("button", { name: `Mostrando a conta ${nome}` }).click();
  await expect(seletor).toHaveValue("");
  await expect(dash.getByTestId("day-stack")).toHaveCount(todas.by_day.length);
});

test("Resumo da sessão: aba Custo da orquestradora mostra total, próprio e executoras; Terminal continua funcionando", async () => {
  await page.getByRole("button", { name: "Sessões" }).click();
  await page.locator('[data-session-id]', { hasText: "Revisão pós-Core" }).first().click();
  await page.getByRole("tab", { name: "Custo" }).click();
  const painel = page.getByTestId("session-cost");
  await expect(painel).toBeVisible();
  await expect(painel.getByTestId("total-usd")).toContainText(/US\$ \d/);
  await expect(painel.getByTestId("own-usd")).toContainText(/US\$ \d/);
  await expect(painel.getByTestId("executors-usd")).toContainText(/US\$ \d/);
  await expect(painel.getByRole("region", { name: "Por executora" })).toContainText("04a · migrations");
  await expect(page.getByTestId("context-meter").first()).toContainText(/\d+%|sem referência/);
  await page.getByRole("tab", { name: "Terminal" }).click();
  await expect(rows()).toContainText("Escrevendo o teste que falha primeiro", { timeout: 10_000 });
});

const semRolagemHorizontal = () => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);

test("Executora expandida: a orquestradora vira tira, o Chat é a última aba e dá para voltar; sem rolagem horizontal em larguras diferentes", async () => {
  await page.getByRole("button", { name: "Sessões" }).click();
  await page.locator('[data-session-id]', { hasText: "Revisão pós-Core" }).first().click();
  await page.getByRole("complementary", { name: "Executoras" }).getByText("04a · migrations").click();
  const tira = page.getByTestId("rail-orquestradora");
  await expect(tira).toBeVisible();
  await expect(page.getByRole("complementary", { name: "Sessões" })).toHaveCount(0);
  await expect(page.getByRole("tab").last()).toHaveText("Chat");
  for (const [w, h] of [[1280, 800], [900, 700], [600, 800]]) {
    await app.evaluate(({ BrowserWindow }, [ww, hh]) => BrowserWindow.getAllWindows()[0].setSize(ww, hh), [w, h]);
    await expect.poll(semRolagemHorizontal, { message: `rolagem horizontal em ${w}x${h}` }).toBe(true);
    await expect(tira).toBeVisible();
  }
  await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0].setSize(1280, 800));
  await page.getByRole("tab", { name: "Chat" }).click();
  await expect(rows()).toContainText("Escrevendo o teste que falha primeiro", { timeout: 10_000 });
  await tira.click();
  await expect(tira).toHaveCount(0);
  await expect(page.getByRole("complementary", { name: "Sessões" })).toBeVisible();
});

test("Menu de contexto: tornar orquestradora e voltar a normal; com executora viva o item fica desabilitado, com o motivo (plano 71)", async () => {
  const solta = page.locator('[data-session-id]', { hasText: "Login do contador-de-fluxo" }).first();
  await solta.click({ button: "right" });
  const marcar = page.getByRole("menuitem", { name: "Tornar orquestradora" });
  await expect(page.getByRole("menuitem").first()).toBeFocused(); // acessível por teclado: o foco entra no menu (plano 19: o primeiro item agora é Renomear)
  await page.keyboard.press("ArrowDown"); // Tornar orquestradora: setas navegam o menu (plano 52: o menu é compacto e "Encerrar" foi para o fim, no grupo de perigo)
  await expect(marcar).toBeFocused();
  await page.keyboard.press("End"); // End vai ao último item: Encerrar (perigo fica no fim)
  await expect(page.getByRole("menuitem", { name: "Encerrar" })).toBeFocused();
  await page.keyboard.press("Home");
  await page.keyboard.press("ArrowDown");
  await expect(marcar).toBeFocused();
  await marcar.press("Enter");
  await expect(solta.getByTestId("selo-papel")).toBeVisible(); // o daemon (fake) devolveu session.updated; plano 79: selo com texto
  await solta.click({ button: "right" });
  await page.getByRole("menuitem", { name: "Voltar a normal" }).press("Enter"); // sem executoras: volta
  await expect(solta.getByTestId("selo-papel")).toHaveCount(0);
  // orquestradora com executoras vivas (plano 71): o item fica desabilitado, com o motivo visível, e Enter não abre nada nem desmarca
  const comFilhas = page.locator('[data-session-id]', { hasText: "Revisão pós-Core" }).first();
  await comFilhas.click({ button: "right" });
  const voltar = page.getByRole("menuitem", { name: /Voltar a normal/ });
  await expect(voltar).toHaveAttribute("aria-disabled", "true");
  await expect(page.getByRole("menu")).toContainText(/Encerre ou conclua as \d+ executoras vivas antes de voltar a normal/);
  await voltar.press("Enter");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(comFilhas.getByTestId("selo-papel")).toBeVisible();
});

test("plano 19: renomear por duplo clique, encerrar com confirmação, desfazer em 8 s, e orquestradora com executoras vivas pede o diálogo da cascata", async () => {
  const cartao = (titulo: string) => page.locator("[data-session-id]", { hasText: titulo }).first();
  // renomear: Esc cancela, Enter salva (o daemon fake devolve session.updated e a lista mostra o nome novo)
  // plano 172: o cartão selecionado mostra os detalhes e o anterior encolhe, então o título muda de lugar entre os dois cliques do
  // duplo clique num cartão ainda não selecionado: seleciona primeiro, depois renomeia (o item "Renomear" do menu não tem essa limitação).
  await cartao("Login do contador-de-fluxo").click();
  await cartao("Login do contador-de-fluxo").getByText("Login do contador-de-fluxo").dblclick();
  const campo = page.getByRole("textbox", { name: "Novo título" });
  await expect(campo).toBeFocused();
  await campo.fill("texto descartado");
  await campo.press("Escape");
  await expect(page.getByRole("textbox", { name: "Novo título" })).toHaveCount(0);
  await expect(cartao("Login do contador-de-fluxo")).toBeVisible();
  await cartao("Login do contador-de-fluxo").getByText("Login do contador-de-fluxo").dblclick();
  await page.getByRole("textbox", { name: "Novo título" }).fill("Login renomeado");
  await page.getByRole("textbox", { name: "Novo título" }).press("Enter");
  await expect(cartao("Login renomeado")).toBeVisible();
  // encerrar: Cancelar não muda nada
  await cartao("Login renomeado").click({ button: "right" });
  await page.getByRole("menuitem", { name: "Encerrar" }).press("Enter");
  const dialogo = page.getByRole("dialog");
  await expect(dialogo).toContainText("Encerrar «Login renomeado»?");
  await expect(dialogo).toContainText("Ela vai para o Histórico e pode ser retomada.");
  await dialogo.getByRole("button", { name: "Cancelar" }).click();
  await expect(dialogo).toHaveCount(0);
  await expect(cartao("Login renomeado")).toBeVisible();
  // encerrar de verdade: sai da lista, aparece "Encerrada. Desfazer"; Desfazer retoma
  await cartao("Login renomeado").click({ button: "right" });
  await page.getByRole("menuitem", { name: "Encerrar" }).press("Enter");
  await page.getByRole("dialog").getByRole("button", { name: "Encerrar", exact: true }).click();
  await expect(page.getByTestId("aviso-desfazer")).toContainText("Encerrada.");
  await expect(cartao("Login renomeado")).toHaveCount(0);
  await page.getByTestId("aviso-desfazer").getByRole("button", { name: "Desfazer" }).click();
  await expect(cartao("Login renomeado")).toBeVisible();
  // volta ao nome original (os testes seguintes procuram por ele)
  await cartao("Login renomeado").getByText("Login renomeado").dblclick();
  await page.getByRole("textbox", { name: "Novo título" }).fill("Login do contador-de-fluxo");
  await page.getByRole("textbox", { name: "Novo título" }).press("Enter");
  await expect(cartao("Login do contador-de-fluxo")).toBeVisible();
  // orquestradora com executoras vivas: o daemon responde 409 e o diálogo só encerra tudo pelo botão explícito
  await cartao("Revisão pós-Core").click({ button: "right" });
  await page.getByRole("menuitem", { name: "Encerrar" }).press("Enter");
  await page.getByRole("dialog").getByRole("button", { name: "Encerrar", exact: true }).click();
  const cascata = page.getByRole("dialog");
  await expect(cascata).toContainText("Encerrar só a orquestradora não é possível. Encerrar todas?");
  await cascata.getByRole("button", { name: "Cancelar" }).click();
  await expect(cascata).toHaveCount(0);
  await expect(cartao("Revisão pós-Core")).toBeVisible(); // nada foi encerrado
});

test("Teto: com teto baixo o aviso aparece, com texto, e nada é bloqueado", async () => {
  await page.getByRole("button", { name: "Dashboard" }).click();
  const dash = page.getByTestId("dashboard");
  await dash.getByRole("button", { name: /Definir teto|Alterar teto/ }).click(); // plano 270: o campo só aparece ao abrir
  await dash.getByLabel("Teto diário (US$)").fill("1");
  await dash.getByRole("button", { name: "Salvar" }).click();
  await expect(page.getByTestId("aviso-teto")).toContainText("Teto diário ultrapassado");
  await expect(page.getByTestId("aviso-teto")).toContainText("nada foi bloqueado");
  await dash.getByRole("button", { name: /Alterar teto/ }).click();
  await dash.getByLabel("Teto diário (US$)").fill("");
  await dash.getByRole("button", { name: "Salvar" }).click();
  await expect(page.getByTestId("aviso-teto")).toHaveCount(0);
  await page.getByRole("button", { name: "Sessões" }).click();
});

test("git/PR (plano 08): selo na lista, resumo da sessão e remoção de worktree de sessão encerrada com confirmação", async () => {
  // selo na linha e resumo (sessão do fake com 1 arquivo sem commit e 2 commits atrás)
  const linha = page.locator("[data-session-id]", { hasText: "Login do contador-de-fluxo" }).first();
  await expect(linha.getByTestId("git-selos")).toHaveCount(0); // plano 79: o card não mostra git; o resumo fica no painel
  await linha.click();
  const painel = page.getByTestId("git-painel");
  await expect(painel).toContainText("↓2");
  await expect(painel).not.toContainText("main"); // plano 65: a branch saiu da faixa (fica no hover do título e nos Detalhes do ⋯)

  // plano 63 (E): a lista de sessões não mostra mais worktree de sessão encerrada; o que sobra fica, recolhido, no Histórico
  await expect(page.getByRole("region", { name: "Worktrees de sessões encerradas" })).toHaveCount(0);
  await expect(page.locator('details[aria-label="Worktrees pendentes"]')).toHaveCount(0);
  await page.getByRole("navigation", { name: "Telas" }).getByRole("button", { name: "Histórico" }).click();
  const secao = page.locator('details[aria-label="Worktrees pendentes"]');
  await secao.locator("summary").click();
  await expect(secao).toContainText("04d · documentação");
  await secao.getByRole("button", { name: "Remover worktree…" }).click();
  const dialogo = page.getByRole("dialog");
  await expect(dialogo.getByTestId("wt-pasta")).toContainText(".claude/worktrees/04d-documentacao");
  await expect(dialogo.getByRole("button", { name: "Cancelar" })).toBeFocused();
  await dialogo.getByRole("button", { name: "Remover worktree" }).click();
  await expect(secao).toHaveCount(0);
  await page.getByRole("navigation", { name: "Telas" }).getByRole("button", { name: "Sessões" }).click();

  // diálogo de nova sessão: "Usar worktree" desmarcada e explicada
  await page.getByRole("button", { name: "Nova sessão" }).click();
  const nova = page.getByRole("dialog");
  await nova.getByRole("radiogroup", { name: "Conta" }).getByRole("radio").first().click();
  await nova.getByRole("button", { name: "Continuar" }).click();
  await nova.getByRole("button", { name: /Mais opções/ }).click(); // plano 26: worktree e título ficam recolhidos
  await expect(nova.getByRole("checkbox", { name: /Usar worktree/ })).not.toBeChecked();
  await expect(nova).toContainText("Cópia isolada do repositório");
  await nova.getByRole("button", { name: "Cancelar" }).click();

  await page.locator("[data-session-id]", { hasText: "Revisão pós-Core" }).first().click();
  await expect(rows()).toContainText("Escrevendo o teste que falha primeiro", { timeout: 10_000 });
});

test("Histórico (plano 07): busca, Renovar só abre sessão no clique final, ⌘K acha por conteúdo", async () => {
  await page.getByRole("navigation", { name: "Telas" }).getByRole("button", { name: "Histórico" }).click();
  const hist = page.getByRole("region", { name: "Histórico" });
  await expect(hist.getByTestId("cartao-historico").first()).toBeVisible();
  await expect(hist.getByTestId("cartao-historico").filter({ hasText: "Importar planilha de produtos" })).toBeVisible();
  // busca filtra; entrada hostil não quebra a tela nem vira marcação
  await hist.getByLabel("Buscar no histórico").fill("planilha");
  await expect(hist.getByTestId("cartao-historico")).toHaveCount(1);
  await hist.getByLabel("Buscar no histórico").fill('"<img src=x onerror=alert(1)> OR');
  await expect(hist.getByText(/Nada no histórico para/)).toBeVisible();
  await expect(page.locator("img[src=x]")).toHaveCount(0);
  await hist.getByLabel("Buscar no histórico").fill("planilha");

  // Renovar: o diálogo mostra o resumo para revisão; cancelar não cria nada
  await hist.getByRole("button", { name: /^Renovar: Importar planilha/ }).click();
  const dlg = page.getByRole("dialog");
  await expect(dlg.getByLabel(/Resumo \(você pode editar\)/)).not.toHaveValue("");
  await expect(dlg.getByText("Resumo do agente")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(dlg).toHaveCount(0);

  // Renovar de verdade: edita, escolhe a conta e abre; a sessão nova vira a selecionada
  await hist.getByRole("button", { name: /^Renovar: Importar planilha/ }).click();
  const campo = dlg.getByLabel(/Resumo \(você pode editar\)/);
  await campo.fill("Continuar a importação a partir do resumo editado.");
  await expect(dlg.getByRole("radio", { name: /pessoal/i })).toHaveAttribute("aria-checked", "true");
  await dlg.getByRole("button", { name: "Abrir sessão nova" }).click();
  await expect(dlg).toHaveCount(0);
  await expect(page.getByRole("main", { name: "Terminal" })).toContainText("Importar planilha de produtos (renovada)");

  // ⌘K: ação e busca global
  await page.keyboard.press("Control+k");
  const paleta = page.getByRole("dialog", { name: "Paleta de comandos" });
  await expect(paleta.getByRole("combobox")).toBeFocused();
  await paleta.getByRole("combobox").fill("deploy");
  await expect(paleta.getByRole("option").filter({ hasText: "Deploy do agente web" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(paleta).toHaveCount(0);
});

test("plano 64: mover UMA executora de conta pelo menu do card; a orquestradora e a irmã seguem como estavam", async () => {
  const nav = page.getByRole("navigation", { name: "Telas" });
  await nav.getByRole("button", { name: /^Sessões( \(|$)/ }).click();
  const mae = page.locator("[data-session-id]", { hasText: "Revisão pós-Core" }).first();
  await mae.click();
  const painel = page.getByRole("complementary", { name: "Executoras" });
  const irma = painel.locator("[data-session-id]", { hasText: "04a · migrations" });
  await expect(irma).toContainText("ativa");
  // o menu do card (⋯) tem o item de mover; a executora 04b está trabalhando: o aviso fala em interromper
  await painel.getByRole("button", { name: /^Ações de 04b/ }).click();
  await page.getByRole("menuitem", { name: /^Mover para outra conta/ }).click();
  const dlg = page.getByRole("dialog", { name: /Mover/ });
  await expect(dlg.getByTestId("aviso-interromper")).toBeVisible();
  await expect(dlg.getByRole("radio", { name: /^Pessoal/ })).toBeEnabled();
  await dlg.getByRole("radio", { name: /^Pessoal/ }).click();
  await dlg.getByRole("button", { name: /^Interromper e mover para pessoal/i }).click();
  await expect(dlg).toHaveCount(0);
  // o fake termina a troca em ~300 ms e devolve a executora parada, já na conta nova; ninguém mais mudou
  await expect(painel.locator("[data-session-id]", { hasText: "04b · testes de contrato" })).toContainText("parada", { timeout: 10_000 });
  await expect(irma).toContainText("ativa");
  await expect(mae).toContainText("ativa");
  await expect(painel.locator("[data-session-id]", { hasText: "04b · testes de contrato" })).toHaveCount(1); // continua filha: segue na lista da mãe
});

test("plano 53: adicionar conta pela aba Contas e ela aparece no Nova sessão na hora, sem reiniciar; remover tira de lá", async () => {
  const nav = page.getByRole("navigation", { name: "Telas" });
  await nav.getByRole("button", { name: "Contas", exact: true }).click();
  const aba = page.getByRole("main", { name: "Contas" });
  await expect(aba.getByRole("listitem", { name: "Conta Principal" })).toContainText("Com login");

  await aba.getByRole("button", { name: "Adicionar conta" }).click();
  const dlg = page.getByRole("dialog", { name: "Adicionar conta" });
  await dlg.getByLabel("Nome da conta").fill("Conta E2E");
  await dlg.getByRole("button", { name: "Adicionar conta" }).click();
  await expect(dlg).toHaveCount(0);
  const cartao = aba.getByRole("listitem", { name: "Conta Conta E2E" });
  await expect(cartao).toContainText("Sem login");
  await expect(cartao).toContainText("Pasta própria do Podium");

  // sem recarregar nada: o Nova sessão já lista a conta nova
  await nav.getByRole("button", { name: /^Sessões( \(|$)/ }).click();
  await page.getByRole("button", { name: "Nova sessão" }).click();
  const nova = page.getByRole("dialog", { name: "Nova sessão" });
  await expect(nova.getByRole("radio", { name: /^Conta E2E/ })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(nova).toHaveCount(0);

  // nome repetido: o erro do daemon aparece no diálogo
  await nav.getByRole("button", { name: "Contas", exact: true }).click();
  await aba.getByRole("button", { name: "Adicionar conta" }).click();
  await dlg.getByLabel("Nome da conta").fill("conta e2e");
  await dlg.getByRole("button", { name: "Adicionar conta" }).click();
  await expect(dlg.getByRole("alert")).toContainText("já existe uma conta chamada");
  await dlg.getByRole("button", { name: "Cancelar" }).click();

  // renomear: o PATCH passa pelo CORS da origem do app (defeito nomeado: rota nova com método fora do Allow-Methods)
  await cartao.getByRole("button", { name: "Renomear" }).click();
  const ren = page.getByRole("dialog", { name: "Renomear conta" });
  await ren.getByLabel("Novo nome").fill("Conta Renomeada");
  await ren.getByRole("button", { name: "Salvar" }).click();
  await expect(ren).toHaveCount(0);
  const renomeada = aba.getByRole("listitem", { name: "Conta Conta Renomeada" });
  await expect(renomeada).toBeVisible();
  await expect(cartao).toHaveCount(0);

  // remover, com confirmação
  await renomeada.getByRole("button", { name: "Remover" }).click();
  const conf = page.getByRole("dialog", { name: "Remover a conta Conta Renomeada?" });
  await conf.getByRole("button", { name: "Remover conta" }).click();
  await expect(renomeada).toHaveCount(0);
  await nav.getByRole("button", { name: /^Sessões( \(|$)/ }).click();
  await page.getByRole("button", { name: "Nova sessão" }).click();
  await expect(page.getByRole("dialog", { name: "Nova sessão" }).getByRole("radio", { name: /^Conta (E2E|Renomeada)/ })).toHaveCount(0);
  await page.keyboard.press("Escape");
});

test("WS cai: avisa, reconecta e refaz o replay sem duplicar; daemon fora do ar tem mensagem", async () => {
  await stopDaemon();
  await expect(page.getByRole("status").filter({ hasText: /reconectando/i })).toBeVisible({ timeout: 10_000 });
  await startDaemon();
  await expect(page.getByRole("status").filter({ hasText: /reconectando/i })).toHaveCount(0, { timeout: 20_000 });
  await expect(rows()).toContainText("Escrevendo o teste que falha primeiro", { timeout: 10_000 });
  expect(((await rows().innerText()).match(/Lendo o escopo da tarefa/g) ?? []).length).toBe(1);
});

// Por último: a navegação cancelada deixa o Playwright esperando "navigation to finish" nos testes seguintes.
test("navegação para fora do app é bloqueada (o preload expõe o token a quem estiver na janela)", async () => {
  await page.evaluate(() => {
    location.href = "https://example.com/";
  });
  await page.waitForTimeout(500);
  expect(page.url()).toMatch(/^app:\/\/podium\//);
  const popup = await page.evaluate(() => window.open("https://example.com/") === null);
  expect(popup).toBe(true);
});
