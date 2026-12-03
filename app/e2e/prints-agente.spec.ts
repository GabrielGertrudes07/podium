// Plano 263: prints do detalhe de um agente (antes × depois). Só roda com PODIUM_PRINT_AGENTE_DIR (não faz parte do e2e normal).
// Sem janela visível: Electron oculto (PODIUM_E2E) e captura da própria página. O agente nasce pela API do daemon fake (script com echo).
import { _electron as electron, expect, test } from "@playwright/test";
import { execFileSync, spawn } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { semTour } from "./sem-tour";

const appDir = resolve(import.meta.dirname, "..");
const daemonDir = resolve(appDir, "../daemon");
const saida = process.env.PODIUM_PRINT_AGENTE_DIR ?? "";
const prefixo = process.env.PODIUM_PRINT_AGENTE_PREFIXO ?? "";

test.skip(!saida, "defina PODIUM_PRINT_AGENTE_DIR para gerar os prints");

test("prints do detalhe do agente", async () => {
  mkdirSync(saida, { recursive: true });
  const tmp = mkdtempSync(join(tmpdir(), "podium-print-agente-"));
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
  const pasta = join(tmp, "radar");
  mkdirSync(pasta);
  const daemon = spawn(bin, ["--fake"], { env: { ...process.env, PODIUM_FAKE_SAI_COM_PAI: "1", PODIUM_ADDR: addr, PODIUM_DATA_DIR: dados }, stdio: "ignore" });
  for (let i = 0; i < 50; i++) {
    try {
      if ((await fetch(`http://${addr}/healthz`)).ok) break;
    } catch {
      /* subindo */
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  const token = readFileSync(join(dados, "fake", "token"), "utf8").trim();
  const api = async (metodo: string, rota: string, corpo?: unknown, extra: Record<string, string> = {}) => {
    const r = await fetch(`http://${addr}${rota}`, { method: metodo, headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json", ...extra }, body: corpo ? JSON.stringify(corpo) : undefined });
    if (!r.ok) throw new Error(`${metodo} ${rota}: ${r.status} ${await r.text()}`);
    return r.json() as Promise<Record<string, unknown>>;
  };
  const f = await api("POST", "/v1/funcionarios", {
    nome: "Radar de oportunidades",
    papel: "Procura editais e oportunidades novas",
    tipo: "script",
    comando_coleta: `printf '# 3 editais novos\\n\\n- Prefeitura de Itajaí: suporte de TI\\n- SESC SC: eventos\\n- UFSC: licenças de software\\n'`,
    pasta,
    agenda_cron: "0 21 * * *",
  });
  await api("POST", `/v1/funcionarios/${f.id}/estado`, { estado: "ativo" }).catch(() => undefined);
  await api("POST", `/v1/funcionarios/${f.id}/executar`, {}, { "Idempotency-Key": "print-263-1" });
  await new Promise((r) => setTimeout(r, 1500));

  const app = await electron.launch({ args: [appDir, `--user-data-dir=${join(tmp, "userdata")}`], env: { ...process.env, PODIUM_ADDR: addr, PODIUM_DATA_DIR: dados, PODIUM_FAKE: "1" } });
  try {
    const page = await semTour(await app.firstWindow());
    await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0]?.setSize(1440, 1000));
    await expect(page.getByTestId("shell")).toBeVisible({ timeout: 20_000 });
    await page.evaluate(() => document.documentElement.setAttribute("data-theme", "dark"));
    await page.getByRole("navigation", { name: "Telas" }).getByRole("button", { name: /^Agentes/ }).first().click();
    await page.getByRole("button", { name: "Radar de oportunidades" }).first().click();
    await expect(page.getByRole("region", { name: "Histórico" })).toBeVisible();
    await page.waitForTimeout(1000);
    await page.screenshot({ path: join(saida, `${prefixo}agente-detalhe.png`), fullPage: true });
    const tecnicos = page.getByText("Detalhes técnicos");
    if (await tecnicos.count()) {
      await tecnicos.first().click();
      await page.getByRole("region", { name: "Histórico" }).getByRole("button", { expanded: false }).first().click().catch(() => undefined);
      await page.waitForTimeout(600);
      await page.screenshot({ path: join(saida, `${prefixo}agente-detalhe-aberto.png`), fullPage: true });
    }
  } finally {
    await app.close();
    await new Promise<void>((ok) => {
      daemon.once("exit", () => ok());
      daemon.kill("SIGTERM");
    });
    rmSync(tmp, { recursive: true, force: true });
  }
});
