// Benchmark reproduzível do renderer do terminal (plano 24, item A/C).
// Abre o Chrome do sistema (mesmo Chromium do Electron), cria um xterm com as mesmas opções do
// TerminalView e despeja saída pesada de agente (redesenho de TUI com cores, ~3 KB por mensagem),
// medindo: tempo para drenar, quadros/s, atraso do laço de eventos (proxy da latência da tecla) e
// latência tecla→eco (write → pintura) durante o despejo.
//
// Uso: node bench/terminal-render.mjs [--cpu=1,4] [--modos=solto,quadro] [--mensagens=2000] [--json]
//   solto  = term.write a cada mensagem (como o TerminalView fazia antes do plano 24)
//   quadro = acumula as mensagens e escreve uma vez por requestAnimationFrame
//   solto+webgl / quadro+webgl = o mesmo com @xterm/addon-webgl (renderer por GPU em vez do DOM)
//   vazio = controle: página sem xterm, 3 s (se já é lenta, o problema é a máquina)
//   ocioso = sem saída nenhuma, 3 s: mede só o atraso do laço de eventos e os quadros (quanto a máquina atrapalha)
//   replay = uma escrita única de 256 KiB (o scrollback que o daemon reenvia ao abrir/trocar de sessão)
import { chromium } from "@playwright/test";
import { existsSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import os from "node:os";

const arg = (n, d) => (process.argv.find((a) => a.startsWith(`--${n}=`)) ?? `--${n}=${d}`).split("=")[1];
const cpus = arg("cpu", "1,4").split(",").map(Number);
const modos = arg("modos", "solto,quadro").split(",");
const mensagens = Number(arg("mensagens", 2000));
const json = process.argv.includes("--json");
const reps = Number(arg("reps", 1));

const dir = resolve(import.meta.dirname, "..");
const xtermJs = readFileSync(resolve(dir, "node_modules/@xterm/xterm/lib/xterm.js"), "utf8");
const xtermCss = readFileSync(resolve(dir, "node_modules/@xterm/xterm/css/xterm.css"), "utf8");
const fitJs = readFileSync(resolve(dir, "node_modules/@xterm/addon-fit/lib/addon-fit.js"), "utf8");
// O addon WebGL não é dependência do app (não provado necessário): para comparar, `pnpm add -D @xterm/addon-webgl@0.19.0` só localmente.
const webglJs = existsSync(resolve(dir, "node_modules/@xterm/addon-webgl/lib/addon-webgl.js"))
  ? readFileSync(resolve(dir, "node_modules/@xterm/addon-webgl/lib/addon-webgl.js"), "utf8")
  : "";

const pagina = `<!doctype html><meta charset=utf-8><style>${xtermCss} body{margin:0;background:#111} #t{width:1000px;height:640px}</style><div id=t></div>`;

async function medir(browser, { modo, cpu }) {
  const ctx = await browser.newContext({ viewport: { width: 1100, height: 700 } });
  const page = await ctx.newPage();
  await page.setContent(pagina);
  await page.addScriptTag({ content: xtermJs });
  await page.addScriptTag({ content: fitJs });
  if (webglJs) await page.addScriptTag({ content: webglJs });
  const cdp = await ctx.newCDPSession(page);
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: cpu });
  await cdp.send("Performance.enable");
  const metr = async () => Object.fromEntries((await cdp.send("Performance.getMetrics")).metrics.map((m) => [m.name, m.value]));
  const m0 = await metr();
  const r = await page.evaluate(
    async ({ modo, mensagens }) => {
      if (modo === "vazio") {
        // controle: página sem xterm nenhum, 3 s. Se isto já é lento, o culpado é a máquina, não o terminal.
        const lags = [];
        let u = performance.now();
        let q = 0;
        let run = true;
        const iv = setInterval(() => {
          const n = performance.now();
          lags.push(n - u - 5);
          u = n;
        }, 5);
        const raf = () => (q++, run && requestAnimationFrame(raf));
        requestAnimationFrame(raf);
        await new Promise((ok) => setTimeout(ok, 3000));
        run = false;
        clearInterval(iv);
        lags.sort((a, b) => a - b);
        return { fps: +(q / 3).toFixed(1), lagP95: +lags[Math.floor(lags.length * 0.95)].toFixed(1), lagMax: +lags[lags.length - 1].toFixed(1) };
      }
      const semBlink = modo.includes("semblink");
      const semSonda = modo.includes("semsonda");
      const ocioso = modo.startsWith("ocioso"); // sem saída: só mede o atraso do laço de eventos e dos quadros (carga da máquina)
      if (ocioso) {
        modo = "solto";
        mensagens = 0;
      }
      const replay = modo === "replay";
      if (replay) {
        modo = "solto";
        mensagens = 1;
      }
      const term = new Terminal({ fontFamily: "monospace", fontSize: 13, cursorBlink: !semBlink, scrollback: 5000 });
      const fit = new FitAddon.FitAddon();
      term.loadAddon(fit);
      term.open(document.getElementById("t"));
      let webgl = "dom";
      if (modo.includes("webgl")) {
        try {
          const w = new WebglAddon.WebglAddon();
          term.loadAddon(w);
          webgl = "webgl";
        } catch (e) {
          webgl = "falhou: " + e;
        }
      }
      fit.fit();
      // mensagem típica de TUI de agente: sobe N linhas, apaga e redesenha com cores
      const enc = new TextEncoder();
      const linha = (i, k) => `\x1b[38;5;${(i * 7 + k) % 255}mlinha ${i} \x1b[1;32mok\x1b[0m ${"abcdefghij".repeat(7)} \x1b[2mtempo ${k}ms\x1b[0m\x1b[K\r\n`;
      const msg = (k) => {
        let s = "\x1b[30A";
        for (let i = 0; i < 30; i++) s += linha(i, k);
        return enc.encode(s);
      };
      const bytes = replay ? 256 << 10 : msg(0).length;
      const gerar = (k) => {
        if (!replay) return msg(k);
        const um = msg(0);
        const o = new Uint8Array(256 << 10);
        for (let i = 0; i < o.length; i += um.length) o.set(um.subarray(0, Math.min(um.length, o.length - i)), i);
        return o;
      };
      const lags = [];
      let ult = performance.now();
      const iv = setInterval(() => {
        const n = performance.now();
        lags.push(n - ult - 5);
        ult = n;
      }, 5);
      let quadros = 0;
      let rodando = true;
      const raf = () => {
        quadros++;
        if (rodando) requestAnimationFrame(raf);
      };
      requestAnimationFrame(raf);

      let pend = [];
      let agendado = false;
      let escritos = 0;
      const escrever = (d) => term.write(d, () => escritos++);
      const sink = (d) => {
        if (modo === "solto") return escrever(d);
        pend.push(d);
        if (!agendado) {
          agendado = true;
          requestAnimationFrame(() => {
            agendado = false;
            const total = pend.reduce((a, c) => a + c.length, 0);
            const junto = new Uint8Array(total);
            let o = 0;
            for (const c of pend) (junto.set(c, o), (o += c.length));
            pend = [];
            escrever(junto);
          });
        }
      };

      // ecos tecla→pintura durante o despejo
      const ecos = [];
      const eco = () =>
        new Promise((ok) => {
          const t0 = performance.now();
          term.write("x", () => requestAnimationFrame(() => (ecos.push(performance.now() - t0), ok())));
        });
      const sonda = semSonda ? 0 : setInterval(eco, 100);

      // entrega as mensagens como tarefas separadas (cada uma vira um onmessage do WebSocket)
      const mc = new MessageChannel();
      let enviadas = 0;
      const t0 = performance.now();
      await new Promise((ok) => {
        if (mensagens === 0) return setTimeout(ok, 3000);
        mc.port1.onmessage = () => {
          sink(gerar(enviadas));
          if (++enviadas < mensagens) mc.port2.postMessage(0);
          else ok();
        };
        mc.port2.postMessage(0);
      });
      const tEntrega = performance.now() - t0;
      // espera o terminal terminar de processar tudo
      await new Promise((ok) => {
        const v = () => (pend.length === 0 && !agendado ? term.write("", ok) : setTimeout(v, 5));
        v();
      });
      const tDreno = performance.now() - t0;
      clearInterval(sonda);
      clearInterval(iv);
      rodando = false;
      const p = (a, q) => (a.length ? [...a].sort((x, y) => x - y)[Math.min(a.length - 1, Math.floor(a.length * q))] : 0);
      return {
        bytesPorMsg: bytes,
        entregaMs: Math.round(tEntrega),
        drenoMs: Math.round(tDreno),
        mbPorS: +((bytes * mensagens) / 1048576 / (tDreno / 1000)).toFixed(2),
        fps: +(quadros / (tDreno / 1000)).toFixed(1),
        lagP95: +p(lags, 0.95).toFixed(1),
        lagMax: +Math.max(0, ...lags).toFixed(1),
        ecoP50: +p(ecos, 0.5).toFixed(1),
        ecoP95: +p(ecos, 0.95).toFixed(1),
        ecos: ecos.length,
        renderer: webgl,
      };
    },
    { modo, mensagens },
  );
  const m1 = await metr();
  r.cpuMs = Math.round((m1.TaskDuration - m0.TaskDuration) * 1000); // tempo de CPU do renderer (menos sensível à carga que o relógio)
  await ctx.close();
  return r;
}

const browser = await chromium.launch({ channel: "chrome", headless: true, args: ["--enable-gpu", "--use-angle=metal"] });
const mediana = (a) => [...a].sort((x, y) => x - y)[Math.floor(a.length / 2)];
const linhas = [];
for (const cpu of cpus)
  for (const modo of modos) {
    const rs = [];
    for (let i = 0; i < reps; i++) rs.push(await medir(browser, { modo, cpu }));
    const linha = { cpu, modo, reps };
    for (const k of Object.keys(rs[0])) linha[k] = typeof rs[0][k] === "number" ? mediana(rs.map((r) => r[k])) : rs[0][k];
    linhas.push(linha);
  }
await browser.close();
const [l1, l5, l15] = os.loadavg();
if (json) console.log(JSON.stringify({ load: [l1, l5, l15], mensagens, linhas }));
else {
  console.log(`load médio ${l1.toFixed(1)}/${l5.toFixed(1)}/${l15.toFixed(1)}; ${os.cpus().length} núcleos; ${mensagens} mensagens`);
  console.table(linhas);
}
