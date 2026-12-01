#!/usr/bin/env node
// Medição de tecla→eco e de "troca de sessão" pelo WebSocket do daemon (plano de otimização 01, frente 0).
//
// LIMITAÇÃO (leia antes de citar um número): isto NÃO mede o app. Mede só o trecho
//   cliente WebSocket → daemon → PTY → saída do processo → daemon → cliente WebSocket.
// Fica de fora tudo o que acontece no Electron: o xterm.js escrevendo no DOM, o layout, o quadro pintado
// e o intervalo até o pixel mudar. O limite do plano (critério C: eco p95 > 50 ms, troca > 300 ms) é no app,
// então este script só prova "o daemon não é o gargalo" quando dá baixo; quando dá alto, aponta o daemon.
// Para o pedaço do renderer, o dono precisa medir no app real.
//
// SEGURANÇA: o script NÃO cria sessão e NÃO escolhe sessão sozinho. Escreve teclas no PTY, então:
//   --sessao <id>   só com uma sessão DESCARTÁVEL que o dono criou para isso (de preferência um shell/cat,
//                   sem agente decidindo nada). Envia uma letra e um backspace por amostra; em uma TUI de
//                   agente a letra aparece e some do campo de entrada, mas NÃO use em sessão com trabalho em curso.
//   --troca <id>    só lê: abre o stream, não envia byte nenhum, e mede quanto o daemon leva para entregar o
//                   scrollback (replay de até 256 KiB) — é o que acontece ao trocar de sessão. Seguro em qualquer sessão.
//
//   node scripts/medir-eco.mjs --troca <id> [--amostras 10]
//   node scripts/medir-eco.mjs --sessao <id-descartavel> [--amostras 50] [--intervalo 200]
//
// Token: <PODIUM_DATA_DIR|~/Library/Application Support/Podium>/token (nunca impresso). Só 127.0.0.1:7420.
import { readFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";

const arg = (n, d) => { const i = process.argv.indexOf("--" + n); return i > 0 ? process.argv[i + 1] : d; };
const sessao = arg("sessao"), troca = arg("troca");
const amostras = Number(arg("amostras", troca ? 10 : 50));
const intervalo = Number(arg("intervalo", 200));
if (!sessao === !troca) { console.error("use exatamente um: --sessao <id-descartavel> (escreve teclas) ou --troca <id> (só lê). Veja o cabeçalho."); process.exit(2); }
if (!Number.isInteger(amostras) || amostras < 1 || amostras > 1000) { console.error("--amostras deve ser 1..1000"); process.exit(2); }

let token;
try { token = readFileSync(join(process.env.PODIUM_DATA_DIR || join(homedir(), "Library/Application Support/Podium"), "token"), "utf8").trim(); }
catch (e) { console.error("não consegui ler o token:", e.code); process.exit(1); }

const id = encodeURIComponent(sessao || troca);
const abrir = () => new Promise((ok, falha) => {
  const ws = new WebSocket(`ws://127.0.0.1:7420/v1/sessions/${id}/stream`, ["podium.v1", "podium.token." + token]);
  ws.binaryType = "arraybuffer";
  ws.onopen = () => ok(ws);
  ws.onerror = () => falha(new Error("não conectou (sessão inexistente, encerrada ou daemon fora do ar?)"));
});
const dorme = (ms) => new Promise((r) => setTimeout(r, ms));
const pct = (v, p) => { const s = [...v].sort((a, b) => a - b); return s.length ? s[Math.min(s.length - 1, Math.round(p / 100 * (s.length - 1)))] : NaN; };
const linha = (nome, v) => console.log(`${nome}: n=${v.length} | p50 ${pct(v, 50).toFixed(1)} ms | p95 ${pct(v, 95).toFixed(1)} ms | máx ${Math.max(...v).toFixed(1)} ms`);

async function medirTroca() {
  const t1 = [], t2 = [], bytes = [];
  for (let i = 0; i < amostras; i++) {
    const t0 = performance.now(); let primeiro = 0, ultimo = 0, n = 0;
    const ws = await abrir();
    ws.onmessage = (e) => { if (typeof e.data === "string") return; const t = performance.now(); primeiro ||= t; ultimo = t; n += e.data.byteLength; };
    // o replay termina quando ficam 150 ms sem byte novo
    while (!ultimo || performance.now() - ultimo < 150) { await dorme(25); if (performance.now() - t0 > 5000) break; }
    ws.close();
    if (primeiro) { t1.push(primeiro - t0); t2.push(ultimo - t0); bytes.push(n); }
    await dorme(100);
  }
  if (!t1.length) { console.log("a sessão não entregou nenhum byte (scrollback vazio?): nada medido"); return; }
  linha("conexão → 1º byte do replay", t1); linha("conexão → fim do replay    ", t2);
  console.log(`replay: ${Math.round(pct(bytes, 50) / 1024)} KiB (mediana). Não inclui o xterm.js escrever isso na tela.`);
}

async function medirEco() {
  const ws = await abrir(); const enc = new TextEncoder(); const dec = new TextDecoder();
  let espera = null, alvo = "";
  ws.onmessage = (e) => { if (typeof e.data === "string" || !espera) return; if (dec.decode(e.data).includes(alvo)) { const f = espera; espera = null; f(performance.now()); } };
  await dorme(1500); // deixa o replay inicial passar
  const v = []; let perdidas = 0;
  for (let i = 0; i < amostras; i++) {
    const c = String.fromCharCode(97 + (i % 26)); const t0 = performance.now();
    const t = await new Promise((ok) => { alvo = c; espera = ok; ws.send(enc.encode(c)); setTimeout(() => { if (espera === ok) { espera = null; ok(null); } }, 2000); });
    if (t === null) perdidas++; else v.push(t - t0);
    ws.send(enc.encode("\x7f")); await dorme(intervalo); // apaga a letra
  }
  ws.close();
  if (!v.length) { console.log(`nenhum eco recebido em ${amostras} teclas (a sessão ecoa? é um shell/cat?)`); return; }
  linha("tecla → eco no cliente WebSocket", v);
  console.log(`${perdidas} sem eco em 2 s. Sem carga de saída pesada: o critério C pede o p95 COM saída pesada de agente no app; rode de novo com outra sessão imprimindo (ex.: yes | head -c 5M) para a variante carregada.`);
}

try { await (troca ? medirTroca() : medirEco()); } catch (e) { console.error(e.message); process.exit(1); }
