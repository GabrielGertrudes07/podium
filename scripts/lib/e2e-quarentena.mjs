#!/usr/bin/env node
// Plano 56: lê o relatório JSON do Playwright e a quarentena (scripts/e2e-quarentena.txt).
// Uso: node e2e-quarentena.mjs <relatorio.json> <quarentena.txt>
// Uso completo: ... <relatorio.json> <quarentena.txt> [saída do playwright]
// Saída 0: nenhuma falha fora da quarentena E execução íntegra. Saída 1: falha fora da quarentena, relatório ilegível,
// erro geral (spec que não carrega, afterAll, interrupção), 0 testes executados ou playwright com saída ≠ 0 sem falha atribuível.
// Sempre lista: testes em quarentena que falharam e testes que "não rodaram" (skipped).
import { readFileSync, existsSync } from "node:fs";

const [, , jsonPath, quarPath, rcPlaywright = "0"] = process.argv;
let rel;
try {
  rel = JSON.parse(readFileSync(jsonPath, "utf8"));
} catch (e) {
  console.error(`e2e: relatório ilegível (${jsonPath}): ${e.message}`);
  process.exit(1);
}

// formato da quarentena: spec | teste | motivo | data | plano dono   (linhas com # e vazias são ignoradas)
const quarentena = [];
if (quarPath && existsSync(quarPath)) {
  for (const linha of readFileSync(quarPath, "utf8").split("\n")) {
    const t = linha.trim();
    if (!t || t.startsWith("#")) continue;
    const [spec, teste, motivo = "", data = "", plano = ""] = t.split("|").map((x) => x.trim());
    if (spec && teste) quarentena.push({ spec, teste, motivo, data, plano });
  }
}

const falhas = [];
const naoRodaram = [];
(function percorrer(suite) {
  for (const s of suite.specs ?? []) {
    for (const t of s.tests ?? []) {
      const item = { spec: s.file, titulo: s.title };
      if (t.status === "unexpected") falhas.push(item);
      else if (t.status === "skipped") naoRodaram.push(item);
    }
  }
  for (const f of suite.suites ?? []) percorrer(f);
})({ suites: rel.suites ?? [] });

const naQuarentena = (f) => quarentena.find((q) => f.spec.endsWith(q.spec) && f.titulo.includes(q.teste));
const emQuarentena = falhas.filter((f) => naQuarentena(f));
const fora = falhas.filter((f) => !naQuarentena(f));

for (const f of emQuarentena) {
  const q = naQuarentena(f);
  console.log(`e2e QUARENTENA (falhou, não barra): ${f.spec} › ${f.titulo} — ${q.motivo} (${q.data}, ${q.plano})`);
}
if (naoRodaram.length) {
  console.log(`e2e: ${naoRodaram.length} teste(s) NÃO RODARAM:`);
  for (const n of naoRodaram) console.log(`  - ${n.spec} › ${n.titulo}`);
}
for (const f of fora) console.log(`e2e FALHOU fora da quarentena: ${f.spec} › ${f.titulo}`);
const st = rel.stats ?? {};
console.log(`e2e resumo: ${st.expected ?? "?"} passaram, ${st.unexpected ?? "?"} falharam, ${st.flaky ?? 0} instáveis, ${st.skipped ?? "?"} não rodaram; ${emQuarentena.length} em quarentena`);
// execução íntegra: erro geral, 0 testes executados e saída ≠ 0 sem falha atribuível nunca viram "completo"
let quebrada = false;
for (const e of rel.errors ?? []) {
  console.log(`e2e ERRO GERAL do playwright: ${String(e.message ?? JSON.stringify(e)).split("\n")[0]}`);
  quebrada = true;
}
if ((st.expected ?? 0) + (st.flaky ?? 0) + (st.unexpected ?? 0) === 0) {
  console.log("e2e: 0 testes executados (spec não carregou ou nada foi selecionado)");
  quebrada = true;
}
if (rcPlaywright !== "0" && falhas.length === 0) {
  console.log(`e2e: playwright saiu com ${rcPlaywright} sem nenhuma falha de teste atribuível`);
  quebrada = true;
}
process.exit(fora.length > 0 || quebrada ? 1 : 0);
