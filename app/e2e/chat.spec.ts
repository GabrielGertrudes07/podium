// Plano 67B: a janela Electron real contra `podiumd --fake` com a sessão de chat semeada (PODIUM_FAKE_CHAT=1).
// Prova o caminho inteiro: histórico + WebSocket, ferramentas recolhidas, permissão decidida na conversa, Parar, envio e fila.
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

test("conversa de chat: ferramentas recolhidas, permissão na conversa, Parar e nova mensagem", async () => {
  const e = await subir();
  const { page } = e;
  try {
    await expect(page.getByTestId("shell")).toBeVisible({ timeout: 20_000 });
    await page.locator(`[data-session-id="${ID_CHAT}"]`).click();

    // abre na aba Conversa, sem terminal
    await expect(page.getByRole("tab", { name: "Conversa", selected: true })).toBeVisible();
    await expect(page.getByTestId("compositor")).toBeVisible();

    // o roteiro completo do fake: texto, 3 Read + 1 Grep agrupados e a ferramenta Edit com diff
    // o grupo só fica aberto enquanto algo roda; com a conversa aberta depois do roteiro (máquina carregada) ele já está recolhido: expande
    await expect(async () => {
      if (!(await page.getByTestId("linha-leu").first().isVisible())) await page.getByTestId("resumo-ferramentas").first().click({ timeout: 2_000 });
      await expect(page.getByTestId("linha-leu").first()).toContainText("Leu 4 arquivos", { timeout: 1_000 });
    }).toPass({ timeout: 25_000 });
    const edit = page.locator('[data-testid="linha-ferramenta"][data-tool="Edit"]');
    await expect(edit).toBeVisible();
    await expect(page.getByTestId("diff")).toHaveCount(0); // recolhida
    await edit.getByRole("button").click();
    await expect(page.getByTestId("diff")).toContainText("proc  Runner");

    // plano 84: a permissão fala em português simples (o nome técnico só no hover) e o rodapé do compositor é a linha da IA (plano 88)
    const cartao = page.getByTestId("ask-aberto").first();
    await expect(cartao.getByRole("heading", { level: 3 })).toHaveText(/^Quer /);
    await expect(cartao).not.toContainText("Pede permissão");
    await expect(page.getByTestId("aviso-ia")).toHaveText("O Claude é uma IA e pode cometer erros."); // plano 88 (D): a linha do app do Claude no lugar do rodapé de teclado

    // permissão decidida na própria conversa
    await page.getByRole("button", { name: /permitir/i }).first().click();
    await expect(page.getByTestId("ask-resolvido").first()).toContainText("Permitido por você", { timeout: 15_000 });

    // o turno segue (pergunta ao dono): o botão é Parar; parar encerra o turno e volta o Enviar
    const parar = page.getByRole("button", { name: "Parar" });
    await expect(parar).toBeVisible({ timeout: 15_000 });
    await parar.click();
    await expect(page.getByRole("button", { name: "Enviar", exact: true })).toBeVisible({ timeout: 15_000 });

    // nova mensagem: aparece na conversa e a resposta curta do fake chega
    const caixa = page.getByRole("textbox", { name: "Mensagem para a sessão" });
    await caixa.fill("olá, tudo bem?");
    await caixa.press("Enter");
    await expect(page.getByText("olá, tudo bem?")).toBeVisible();
    await expect(page.getByText(/Recebi sua mensagem/)).toBeVisible({ timeout: 15_000 });
  } finally {
    await derrubar(e);
  }
});

// Plano 92 (teste 6f): a fila de mensagens mora no daemon; recarregar a janela mostra a mesma fila, cancelar tira do daemon e
// "Parar e enviar a fila" entrega a que ficou, junta, no turno seguinte.
test("fila do chat: com turno rodando a mensagem espera no daemon, sobrevive ao recarregar e sai ao Parar e enviar a fila", async () => {
  const e = await subir();
  const { page } = e;
  try {
    await expect(page.getByTestId("shell")).toBeVisible({ timeout: 20_000 });
    await page.locator(`[data-session-id="${ID_CHAT}"]`).click();
    await expect(page.getByTestId("compositor")).toBeVisible();
    await page.getByRole("button", { name: /permitir/i }).first().click({ timeout: 20_000 });
    // o roteiro do fake segue com uma pergunta ao dono: o turno fica rodando (botão Parar)
    await expect(page.getByRole("button", { name: "Parar" })).toBeVisible({ timeout: 15_000 });

    const caixa = page.getByRole("textbox", { name: "Mensagem para a sessão" });
    const fila = page.getByTestId("fila-bolhas");
    await caixa.fill("primeira da fila");
    await caixa.press("Enter");
    // o compositor ignora um Enter com envio em andamento: só digita a segunda depois de a primeira entrar na fila (sob load o Enter perdia a corrida)
    await expect(fila).toContainText("primeira da fila", { timeout: 15_000 });
    await caixa.fill("segunda da fila");
    await caixa.press("Enter");
    await expect(fila).toContainText("segunda da fila", { timeout: 15_000 });

    // recarregar a janela: a fila vem do daemon, não do app
    await page.reload();
    await expect(page.getByTestId("shell")).toBeVisible({ timeout: 20_000 });
    await page.locator(`[data-session-id="${ID_CHAT}"]`).click();
    const filaDepois = page.getByTestId("fila-bolhas");
    await expect(filaDepois).toContainText("primeira da fila", { timeout: 20_000 });
    await expect(filaDepois).toContainText("segunda da fila");

    // cancelar tira do daemon (não volta ao recarregar nem sai depois)
    await filaDepois.getByRole("button", { name: /Cancelar a mensagem na fila: segunda/ }).click();
    await expect(filaDepois).not.toContainText("segunda da fila");

    // Enviar agora (antigo "Parar e enviar a fila"): o turno para e a que ficou vira a próxima mensagem do dono
    await page.getByRole("button", { name: /Enviar agora/ }).click();
    await expect(page.getByTestId("fila-bolhas")).toHaveCount(0, { timeout: 15_000 });
    await expect(page.getByText("primeira da fila")).toBeVisible();
    await expect(page.getByText(/Recebi sua mensagem/)).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText("segunda da fila")).toHaveCount(0); // a cancelada nunca saiu
  } finally {
    await derrubar(e);
  }
});
