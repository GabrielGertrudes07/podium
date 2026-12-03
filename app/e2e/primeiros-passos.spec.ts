// Plano 56: a janela Electron real contra `podiumd --fake`. Sem agente (PODIUM_FAKE_SEM_AGENTE=1) a tela Primeiros passos
// bloqueia o app; com o fake normal (agente e conta logada) o app abre direto, sem tela forçada.
import { _electron as electron, expect, test, type ElectronApplication, type Page } from "@playwright/test";
import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { semTour } from "./sem-tour";

const appDir = resolve(import.meta.dirname, "..");
const daemonDir = resolve(appDir, "../daemon");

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
  addr: string;
  daemon: ChildProcess;
  app: ElectronApplication;
  page: Page;
}

async function subir(nome: string, extraEnv: Record<string, string>): Promise<Execucao> {
  const dados = join(tmp, nome);
  const addr = `127.0.0.1:${await freePort()}`;
  const daemon = spawn(bin, ["--fake"], { env: { ...process.env, PODIUM_FAKE_SAI_COM_PAI: "1", PODIUM_ADDR: addr, PODIUM_DATA_DIR: dados, ...extraEnv }, stdio: "ignore" });
  for (let i = 0; i < 50; i++) {
    try {
      if ((await fetch(`http://${addr}/healthz`)).ok) break;
    } catch {
      /* ainda subindo */
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  const app = await electron.launch({
    args: [appDir, `--user-data-dir=${join(tmp, `${nome}-userdata`)}`],
    env: { ...process.env, PODIUM_ADDR: addr, PODIUM_DATA_DIR: dados, PODIUM_FAKE: "1" },
  });
  return { addr, daemon, app, page: await semTour(await app.firstWindow()) };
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
  tmp = mkdtempSync(join(tmpdir(), "podium-e2e-passos-"));
  bin = join(tmp, "podiumd");
  execFileSync("go", ["build", "-o", bin, "./cmd/podiumd"], { cwd: daemonDir });
});
test.afterAll(() => rmSync(tmp, { recursive: true, force: true }));

test("sem agente instalado a tela Primeiros passos bloqueia o app e não deixa concluir", async () => {
  const e = await subir("sem-agente", { PODIUM_FAKE_SEM_AGENTE: "1" });
  try {
    await expect(e.page.getByTestId("primeiros-passos")).toBeVisible({ timeout: 15_000 });
    await expect(e.page.getByTestId("shell")).toHaveCount(0);
    await expect(e.page.getByRole("button", { name: "Concluir" })).toBeDisabled();
    await expect(e.page.getByTestId("item-agente")).toContainText("falta");
  } finally {
    await derrubar(e);
  }
});

test("com agente e conta logada o app abre direto; a paleta reabre Primeiros passos", async () => {
  const e = await subir("normal", {});
  try {
    await expect(e.page.getByTestId("shell")).toBeVisible({ timeout: 15_000 });
    await expect(e.page.getByTestId("primeiros-passos")).toHaveCount(0);
    await e.page.keyboard.press("Meta+k");
    await e.page.getByLabel("Buscar ações e sessões").fill("primeiros");
    await e.page.getByText(/Primeiros passos: conferir/).click();
    await expect(e.page.getByTestId("primeiros-passos")).toBeVisible();
    await expect(e.page.getByRole("button", { name: "Concluir" })).toBeEnabled();
    await e.page.getByRole("button", { name: "Concluir" }).click();
    await expect(e.page.getByTestId("shell")).toBeVisible();
  } finally {
    await derrubar(e);
  }
});
