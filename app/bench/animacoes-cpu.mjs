// Plano 25: CPU do renderer em repouso com as animações reduzidas (sem movimento) × ligadas, no Electron real contra `podiumd --fake`.
// Uso: pnpm build && node bench/animacoes-cpu.mjs   (uma rodada por modo; imprime % de CPU do renderer e do processo da GPU)
import { _electron as electron } from "@playwright/test";
import { execFileSync, spawn } from "node:child_process";
import { mkdtempSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";

const appDir = resolve(import.meta.dirname, "..");
const daemonDir = resolve(appDir, "../daemon");
const SEGUNDOS = Number(process.env.SEGUNDOS ?? 20);

const porta = await new Promise((ok) => {
  const s = createServer();
  s.listen(0, "127.0.0.1", () => {
    const p = s.address().port;
    s.close(() => ok(p));
  });
});
const tmp = mkdtempSync(join(tmpdir(), "podium-bench-"));
const bin = join(tmp, "podiumd");
execFileSync("go", ["build", "-o", bin, "./cmd/podiumd"], { cwd: daemonDir });
const addr = `127.0.0.1:${porta}`;
const daemon = spawn(bin, ["--fake"], { env: { ...process.env, PODIUM_ADDR: addr, PODIUM_DATA_DIR: tmp }, stdio: "ignore" });
await new Promise((r) => setTimeout(r, 2000));

const app = await electron.launch({
  args: [appDir, `--user-data-dir=${join(tmp, "userdata")}`],
  env: { ...process.env, PODIUM_ADDR: addr, PODIUM_DATA_DIR: tmp, PODIUM_FAKE: "1" },
});
const page = await app.firstWindow();
await page.waitForSelector("[data-session-id]");
const resultados = {};
for (const modo of ["reduzidas", "ligadas", "reduzidas", "ligadas"]) {
  await page.evaluate((m) => document.documentElement.setAttribute("data-animacoes", m), modo);
  await page.waitForTimeout(2000);
  const amostras = [];
  for (let i = 0; i < SEGUNDOS; i++) {
    await page.waitForTimeout(1000);
    const m = await app.evaluate(({ app }) => app.getAppMetrics().map((x) => ({ type: x.type, cpu: x.cpu.percentCPUUsage })));
    amostras.push(m);
  }
  const media = (tipo) => {
    const v = amostras.flatMap((a) => a.filter((x) => x.type === tipo).map((x) => x.cpu));
    return v.length ? (v.reduce((s, x) => s + x, 0) / amostras.length).toFixed(2) : "n/d";
  };
  (resultados[modo] ??= []).push({ renderer: media("Tab"), gpu: media("GPU") });
}
console.log(JSON.stringify(resultados, null, 1));
await app.close();
daemon.kill("SIGTERM");
