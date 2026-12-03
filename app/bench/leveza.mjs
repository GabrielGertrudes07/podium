// Plano 235: medição de leveza do app (CPU, wakeups, RAM, quadros, commits do React) por cenário, no Electron real contra
// `podiumd --fake` numa pasta temporária. Nunca usa o daemon real nem a pasta real; a janela nunca aparece nem rouba foco:
// roda no modo teste (PODIUM_E2E=1 + PODIUM_FAKE=1: nasce oculta, some do Dock). Para os cenários "visível" a janela é mostrada
// SEM ativar (showInactive), com opacidade 0 e cliques atravessando (setIgnoreMouseEvents): o Chromium a trata como visível e
// pinta quadros de verdade, mas o dono não vê nada e o foco não muda.
//
// Uso: pnpm build && node bench/leveza.mjs [--seg=30] [--json=saida.json] [--cenarios=a,b,...] [--opacidade=0]
// Quadros/s não entram: beginFrameSubscription força quadros (deu 30/s até com a janela oculta). O proxy de "GPU acordada" é
// CPU e wakeups/s do processo GPU.
// Cenários: visivel-parado, visivel-parado-reduzidas, visivel-digitando, oito-sessoes, previas, segundo-plano, web-celular
import { _electron as electron, chromium } from "@playwright/test";
import { execFileSync, spawn } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";

const arg = (n, d) => (process.argv.find((a) => a.startsWith(`--${n}=`)) ?? `--${n}=${d}`).slice(n.length + 3);
const SEG = Number(arg("seg", 30));
const SAIDA = arg("json", "");
const OPACIDADE = Number(arg("opacidade", 0));
const TODOS = ["visivel-parado", "visivel-parado-reduzidas", "visivel-digitando", "oito-sessoes", "previas", "fecha-previa", "segundo-plano", "web-celular"];
const CENARIOS = arg("cenarios", TODOS.join(",")).split(",");
const ID_CHAT = "019357a0-0000-7000-8000-000000000c01";

const appDir = resolve(import.meta.dirname, "..");
const daemonDir = resolve(appDir, "../daemon");
const esperar = (ms) => new Promise((r) => setTimeout(r, ms));

const porta = await new Promise((ok) => {
  const s = createServer();
  s.listen(0, "127.0.0.1", () => {
    const p = s.address().port;
    s.close(() => ok(p));
  });
});
const tmp = mkdtempSync(join(tmpdir(), "podium-leveza-"));
const bin = join(tmp, "podiumd");
execFileSync("go", ["build", "-o", bin, "./cmd/podiumd"], { cwd: daemonDir });
const addr = `127.0.0.1:${porta}`;
const daemon = spawn(bin, ["--fake"], {
  env: { ...process.env, PODIUM_ADDR: addr, PODIUM_DATA_DIR: tmp, PODIUM_FAKE_CHAT: "1", PODIUM_WEB_DIR: join(appDir, "dist") },
  stdio: "ignore",
});
for (let i = 0; i < 100; i++) {
  try {
    if ((await fetch(`http://${addr}/healthz`)).ok) break;
  } catch {
    /* subindo */
  }
  await esperar(100);
}
const token = readFileSync(join(tmp, "fake", "token"), "utf8").trim();

/** CPU (segundos acumulados) e RSS (KB) de um PID pelo ps; time= vem como [[hh:]mm:]ss.cc */
function psCpuRss(pid) {
  try {
    const [t, rss] = execFileSync("ps", ["-o", "time=,rss=", "-p", String(pid)], { encoding: "utf8" }).trim().split(/\s+/);
    const seg = t.split(":").reduce((acc, x) => acc * 60 + Number(x), 0);
    return { cpu: seg, rss: Number(rss) };
  } catch {
    return null;
  }
}

// Contador de commits do React: o react-dom de produção chama o hook do DevTools a cada commit se ele existir antes do carregamento.
const HOOK = () => {
  window.__commits = 0;
  window.__REACT_DEVTOOLS_GLOBAL_HOOK__ = {
    supportsFiber: true,
    renderers: new Map(),
    inject() {
      return 1;
    },
    onCommitFiberRoot() {
      window.__commits++;
    },
    onCommitFiberUnmount() {},
    onPostCommitFiberRoot() {},
    checkDCE() {},
  };
};

const t0 = Date.now();
const app = await electron.launch({
  args: [appDir, `--user-data-dir=${join(tmp, "userdata")}`],
  env: { ...process.env, PODIUM_ADDR: addr, PODIUM_DATA_DIR: tmp, PODIUM_FAKE: "1", PODIUM_E2E: "1" },
});
const page = await app.firstWindow();
const tJanela = Date.now() - t0;
await page.waitForSelector("[data-session-id]", { timeout: 30_000 });
const tLista = Date.now() - t0;
// sem o tour de primeiro uso, e com o contador de commits instalado antes do React
await page.evaluate(() => localStorage.setItem("podium.tour", JSON.stringify({ visto: true })));
await page.addInitScript(HOOK);
const tRe0 = Date.now();
await page.reload();
await page.waitForSelector("[data-session-id]", { timeout: 30_000 });
const tRecarga = Date.now() - tRe0;
const pidDaemon = daemon.pid;

const janela = (fn, a) => app.evaluate(({ BrowserWindow }, [src, x]) => new Function("w", "x", src)(BrowserWindow.getAllWindows()[0], x), [fn, a]);
const mostrarInvisivel = () =>
  janela(`w.setOpacity(${OPACIDADE}); w.setIgnoreMouseEvents(true); w.webContents.setBackgroundThrottling(true); w.showInactive(); return w.isVisible();`);
const esconder = () => janela(`w.webContents.setBackgroundThrottling(true); w.hide(); return w.isVisible();`);

/** Amostra CPU/wakeups/memória por processo a cada 1 s durante `seg` s; `acao` roda em paralelo (carga do cenário). */
async function amostrar(nome, seg, acao) {
  const c0 = await page.evaluate(() => window.__commits ?? 0);
  const d0 = psCpuRss(pidDaemon);
  const amostras = [];
  let parar = false;
  const carga = acao ? acao(() => parar) : Promise.resolve();
  await app.evaluate(({ app }) => app.getAppMetrics()); // a primeira leitura zera a janela de CPU
  for (let i = 0; i < seg; i++) {
    await esperar(1000);
    amostras.push(
      await app.evaluate(({ app }) =>
        app.getAppMetrics().map((m) => ({ tipo: m.type, pid: m.pid, cpu: m.cpu.percentCPUUsage, wk: m.cpu.idleWakeupsPerSecond, mem: m.memory.workingSetSize })),
      ),
    );
  }
  parar = true;
  await carga;
  const d1 = psCpuRss(pidDaemon);
  const c1 = await page.evaluate(() => window.__commits ?? 0);
  const pag = await page.evaluate(() => ({
    vis: document.visibilityState,
    dom: document.getElementsByTagName("*").length,
    heap: Math.round((performance.memory?.usedJSHeapSize ?? 0) / 1048576),
    pulsando: document.querySelectorAll(".pulse, .anim-spin, .anim-skeleton, .animate-spin, .animate-pulse, .cx-pensando, .cx-cursor").length,
  }));
  const tipos = [...new Set(amostras.flat().map((m) => m.tipo))];
  const proc = {};
  for (const t of tipos) {
    // soma por tipo em cada amostra (pode haver mais de um processo do mesmo tipo)
    const porAmostra = amostras.map((a) => a.filter((m) => m.tipo === t));
    const cpu = porAmostra.map((a) => a.reduce((s, m) => s + m.cpu, 0));
    const wk = porAmostra.map((a) => a.reduce((s, m) => s + m.wk, 0));
    const mem = porAmostra.at(-1).reduce((s, m) => s + m.mem, 0);
    proc[t] = {
      cpu_media: +(cpu.reduce((s, x) => s + x, 0) / cpu.length).toFixed(2),
      cpu_pico: +Math.max(...cpu).toFixed(1),
      wakeups_s: Math.round(wk.reduce((s, x) => s + x, 0) / wk.length),
      ram_mb: Math.round(mem / 1024),
      n: porAmostra.at(-1).length,
    };
  }
  const r = {
    cenario: nome,
    seg,
    processos: proc,
    podiumd: d0 && d1 ? { cpu_media: +(((d1.cpu - d0.cpu) / seg) * 100).toFixed(2), ram_mb: Math.round(d1.rss / 1024) } : null,
    react_commits_s: +((c1 - c0) / seg).toFixed(2),
    pagina: pag,
  };
  console.error(`[${nome}] ${JSON.stringify(r)}`);
  return r;
}

const resultados = { abrir_ms: { janela: tJanela, lista: tLista, recarga: tRecarga }, cenarios: [] };
const sessoes = () => page.locator("[data-session-id]");

async function selecionarTerminal() {
  const ids = await sessoes().evaluateAll((els) => els.map((e) => e.getAttribute("data-session-id")));
  const alvo = ids.find((id) => id !== ID_CHAT) ?? ids[0];
  await page.locator(`[data-session-id="${alvo}"]`).first().click();
  await page.waitForSelector(".xterm-rows", { timeout: 15_000 }).catch(() => {});
  await esperar(4000); // o roteiro do fake termina (17 linhas a cada 150 ms)
}

try {
  await mostrarInvisivel();
  await selecionarTerminal();

  for (const c of CENARIOS) {
   try {
    await page.evaluate(() => document.documentElement.setAttribute("data-animacoes", "ligadas"));
    if (c === "visivel-parado") {
      await mostrarInvisivel();
      await esperar(2000);
      resultados.cenarios.push(await amostrar(c, SEG));
    } else if (c === "visivel-parado-reduzidas") {
      await mostrarInvisivel();
      await page.evaluate(() => document.documentElement.setAttribute("data-animacoes", "reduzidas"));
      await esperar(2000);
      resultados.cenarios.push(await amostrar(c, SEG));
    } else if (c === "visivel-digitando") {
      // carga contínua no terminal: o fake ecoa cada tecla (≈25 teclas/s, Enter a cada 40) — saída pequena e constante
      await mostrarInvisivel();
      await page.locator(".xterm").first().click();
      resultados.cenarios.push(
        await amostrar(c, SEG, async (parou) => {
          let i = 0;
          while (!parou()) {
            await page.keyboard.press(i++ % 40 === 39 ? "Enter" : "a");
            await esperar(40);
          }
        }),
      );
    } else if (c === "oito-sessoes") {
      // garante 8+ sessões vivas (cria pela API do fake) e alterna entre 8 a cada 3 s (cada troca reconecta o terminal e reenvia o scrollback)
      await mostrarInvisivel();
      const h = { Authorization: `Bearer ${token}`, "Content-Type": "application/json" };
      const lista = await (await fetch(`http://${addr}/v1/sessions`, { headers: h })).json();
      const vivas = (Array.isArray(lista) ? lista : (lista.items ?? lista.sessions ?? [])).filter((s) => s.status !== "encerrada");
      for (let i = vivas.length; i < 8; i++) {
        await fetch(`http://${addr}/v1/sessions`, {
          method: "POST",
          headers: h,
          body: JSON.stringify({ title: `bench ${i}`, folder: tmp, area: "pessoal", agent: "claude", model: "sonnet", effort: "medium", account: "pessoal", prompt: "" }),
        });
      }
      await esperar(1500);
      const ids = (await sessoes().evaluateAll((els) => els.map((e) => e.getAttribute("data-session-id")))).filter((id) => id !== ID_CHAT).slice(0, 8);
      const memAntes = await app.evaluate(({ app }) => app.getAppMetrics().filter((m) => m.type === "Tab").reduce((s, m) => s + m.memory.workingSetSize, 0));
      const r = await amostrar(c, SEG, async (parou) => {
        let i = 0;
        while (!parou()) {
          await page.locator(`[data-session-id="${ids[i++ % ids.length]}"]`).first().click().catch(() => {});
          await esperar(3000);
        }
      });
      // vazamento: 40 trocas seguidas, depois GC; compara o heap e o working set do renderer
      const heapAntes = await page.evaluate(() => performance.memory?.usedJSHeapSize ?? 0);
      for (let i = 0; i < 40; i++) {
        await page.locator(`[data-session-id="${ids[i % ids.length]}"]`).first().click().catch(() => {});
        await esperar(400);
      }
      await esperar(3000);
      const heapDepois = await page.evaluate(() => performance.memory?.usedJSHeapSize ?? 0);
      const memDepois = await app.evaluate(({ app }) => app.getAppMetrics().filter((m) => m.type === "Tab").reduce((s, m) => s + m.memory.workingSetSize, 0));
      r.sessoes_vivas = Math.max(8, vivas.length);
      r.vazamento = {
        heap_mb_antes_40_trocas: Math.round(heapAntes / 1048576),
        heap_mb_depois: Math.round(heapDepois / 1048576),
        renderer_mb_inicio_cenario: Math.round(memAntes / 1024),
        renderer_mb_depois_40_trocas: Math.round(memDepois / 1024),
      };
      resultados.cenarios.push(r);
      await selecionarTerminal();
    } else if (c === "previas") {
      // sessão de chat do fake: libera o roteiro, para, e pede "mostre as prévias" (o painel de artifact abre com um HTML de login)
      await mostrarInvisivel();
      await page.locator(`[data-session-id="${ID_CHAT}"]`).first().click();
      await page.getByTestId("compositor").waitFor({ timeout: 15_000 });
      await page.getByRole("button", { name: /permitir/i }).first().click({ timeout: 20_000 }).catch(() => {});
      await page.getByRole("button", { name: "Parar" }).click({ timeout: 15_000 }).catch(() => {});
      await page.getByRole("button", { name: "Enviar", exact: true }).waitFor({ timeout: 15_000 }).catch(() => {});
      const caixa = page.getByRole("textbox", { name: "Mensagem para a sessão" });
      await caixa.fill("mostre as prévias");
      await caixa.press("Enter");
      const aberto = await page.getByTestId("painel-artifact").waitFor({ timeout: 20_000 }).then(() => true, () => false);
      await esperar(4000);
      const r = await amostrar(c, SEG);
      r.painel_aberto = aberto;
      resultados.cenarios.push(r);
      await selecionarTerminal();
    } else if (c === "fecha-previa") {
      // plano 248: abre e fecha o painel de prévias 5 vezes; o renderer (processos Tab) deve voltar a ±20 MB do patamar anterior
      await mostrarInvisivel();
      await page.locator(`[data-session-id="${ID_CHAT}"]`).first().click();
      await page.getByTestId("compositor").waitFor({ timeout: 15_000 });
      await page.getByRole("button", { name: /permitir/i }).first().click({ timeout: 20_000 }).catch(() => {});
      await page.getByRole("button", { name: "Parar" }).click({ timeout: 15_000 }).catch(() => {});
      await page.getByRole("button", { name: "Enviar", exact: true }).waitFor({ timeout: 15_000 }).catch(() => {});
      const caixa = page.getByRole("textbox", { name: "Mensagem para a sessão" });
      await caixa.fill("mostre as prévias");
      await caixa.press("Enter");
      await page.getByTestId("painel-artifact").waitFor({ timeout: 20_000 });
      const tabsMb = () => app.evaluate(({ app }) => { const t = app.getAppMetrics().filter((m) => m.type === "Tab"); return { kb: t.reduce((s, m) => s + m.memory.workingSetSize, 0), n: t.length }; });
      await page.getByTestId("painel-artifact-fechar").click();
      await esperar(4000);
      const antes = await tabsMb();
      const ciclos = [];
      for (let i = 0; i < 5; i++) {
        await page.getByTestId("artifact-cartao").first().locator("button").first().click().catch(() => {});
        await page.getByTestId("painel-artifact").waitFor({ timeout: 10_000 }).catch(() => {});
        await esperar(3000);
        const aberto = await tabsMb();
        await page.getByTestId("painel-artifact-fechar").click().catch(() => {});
        await esperar(4000);
        const fechado = await tabsMb();
        ciclos.push({ aberto_mb: Math.round(aberto.kb / 1024), aberto_procs: aberto.n, fechado_mb: Math.round(fechado.kb / 1024), fechado_procs: fechado.n });
      }
      resultados.cenarios.push({ cenario: c, renderer_mb_antes: Math.round(antes.kb / 1024), procs_antes: antes.n, ciclos });
      await selecionarTerminal();
    } else if (c === "segundo-plano") {
      await esconder();
      await esperar(3000);
      const r = await amostrar(c, SEG);
      resultados.cenarios.push(r);
      await mostrarInvisivel();
    } else if (c === "web-celular") {
      // um cliente web (PWA) conectado ao mesmo daemon, em Chromium headless; a janela do Mac segue invisível e parada
      await mostrarInvisivel();
      const browser = await chromium.launch({ channel: "chrome", headless: true }); // Chrome do sistema (como o bench do terminal)
      const ctx = await browser.newContext({ viewport: { width: 390, height: 780 }, isMobile: true, hasTouch: true, deviceScaleFactor: 2 });
      await ctx.addInitScript(
        ([a, t]) => {
          localStorage.setItem("podium.tour", JSON.stringify({ visto: true }));
          localStorage.setItem("podium.config", JSON.stringify({ addr: a, token: t }));
        },
        [`http://${addr}`, token],
      );
      const cel = await ctx.newPage();
      await cel.goto(`http://${addr}/`);
      await cel.getByTestId("mobile-shell").waitFor({ timeout: 20_000 });
      // abre a primeira conversa viva: é onde o celular relê a transcrição por intervalo (MobileShell CHAT_POLL_MS)
      await cel.locator('ul[aria-label="Sessões"] button').first().click({ timeout: 10_000 }).catch(() => {});
      const conversa = await cel.getByTestId("chat-movel").waitFor({ timeout: 10_000 }).then(() => true, () => false);
      await esperar(3000);
      const pedidos = [];
      cel.on("request", (q) => pedidos.push(new URL(q.url()).pathname.replace(/[0-9a-f-]{36}/g, ":id")));
      const cdp = await ctx.newCDPSession(cel);
      await cdp.send("Performance.enable");
      const m0 = Object.fromEntries((await cdp.send("Performance.getMetrics")).metrics.map((m) => [m.name, m.value]));
      const r = await amostrar(c, SEG);
      const m1 = Object.fromEntries((await cdp.send("Performance.getMetrics")).metrics.map((m) => [m.name, m.value]));
      r.web = {
        cpu_principal_pct: +(((m1.TaskDuration - m0.TaskDuration) / SEG) * 100).toFixed(2),
        heap_mb: Math.round(m1.JSHeapUsedSize / 1048576),
        dom: m1.Nodes,
        conversa_aberta: conversa,
        requisicoes_min: +((pedidos.length / SEG) * 60).toFixed(1),
        rotas: Object.entries(pedidos.reduce((m, p) => ((m[p] = (m[p] ?? 0) + 1), m), {})),
      };
      resultados.cenarios.push(r);
      await browser.close();
    }
   } catch (e) {
     console.error(`[${c}] falhou: ${e.message.split("\n")[0]}`);
     resultados.cenarios.push({ cenario: c, erro: e.message.split("\n")[0] });
   }
  }
} finally {
  await app.close().catch(() => {});
  daemon.kill("SIGTERM"); // pelo PID do filho, nunca por nome
  await esperar(500);
  rmSync(tmp, { recursive: true, force: true });
}

console.log(JSON.stringify(resultados, null, 1));
if (SAIDA) writeFileSync(SAIDA, JSON.stringify(resultados, null, 1));
