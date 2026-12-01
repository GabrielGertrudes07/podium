// Plano 88 (G): ditado local e gratuito. O áudio gravado na tela (WAV 16 kHz mono) vira texto pelo whisper.cpp que já está no Mac
// (`whisper-cli` + um modelo ggml), sem rede e sem serviço pago: o áudio nunca sai da máquina. Puro e injetável (sem Electron):
// quem chama passa `existe`, `escreverTemp`, `apagar` e `executar` para testar sem microfone nem binário.
const path = require("node:path");

const MAX_WAV = 40 * 1024 * 1024; // ~20 min de áudio 16 kHz mono 16 bits
const TEMPO_MAX_MS = 120_000;
const MODELOS = ["ggml-small.bin", "ggml-base.bin", "ggml-tiny.bin"]; // do mais preciso ao mais leve ("for-tests" não conta)
const BINARIOS = ["/opt/homebrew/bin/whisper-cli", "/usr/local/bin/whisper-cli"];

/** Onde estão o binário e o modelo. Variáveis PODIUM_WHISPER_BIN/PODIUM_WHISPER_MODEL vencem; senão Homebrew e a pasta de dados. */
function localizar({ env = {}, existe, pastaVoz }) {
  const bin = [env.PODIUM_WHISPER_BIN, ...BINARIOS].filter(Boolean).find((p) => path.isAbsolute(p) && existe(p));
  const modelos = [env.PODIUM_WHISPER_MODEL, ...MODELOS.map((m) => path.join(pastaVoz, m))].filter(Boolean);
  const modelo = modelos.find((p) => path.isAbsolute(p) && existe(p));
  if (!bin) return { ok: false, motivo: "falta_whisper", ajuda: "Instale o reconhecimento de voz local: brew install whisper-cpp" };
  if (!modelo) return { ok: false, motivo: "falta_modelo", ajuda: `Baixe um modelo (ex.: ggml-small.bin, ~470 MB) para ${pastaVoz}` };
  return { ok: true, bin, modelo };
}

function ehWav(b) {
  return Buffer.isBuffer(b) && b.length > 44 && b.toString("ascii", 0, 4) === "RIFF" && b.toString("ascii", 8, 12) === "WAVE";
}

/** Tira marcas como [BLANK_AUDIO] e junta as linhas em um texto só. */
function limparTexto(saida) {
  return String(saida)
    .replace(/\[[A-Z_ ]+\]|\([^)]*\)/g, " ")
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean)
    .join(" ")
    .replace(/\s+/g, " ")
    .trim();
}

/**
 * Transcreve o WAV. Devolve { ok: true, texto } ou { ok: false, erro }. Valida o corpo antes de gravar qualquer coisa e apaga o
 * arquivo temporário sempre. Nunca devolve caminho nem a saída crua do processo.
 */
async function transcrever({ wav, local, escreverTemp, apagar, executar, idioma = "pt" }) {
  if (!ehWav(wav)) return { ok: false, erro: "O áudio gravado não está num formato que eu entenda." };
  if (wav.length > MAX_WAV) return { ok: false, erro: "A gravação ficou longa demais. Grave trechos de até uns 15 minutos." };
  if (!local.ok) return { ok: false, erro: local.ajuda };
  const arquivo = escreverTemp(wav);
  try {
    const r = await executar(local.bin, ["-m", local.modelo, "-l", idioma, "-nt", "-np", "-f", arquivo], TEMPO_MAX_MS);
    if (r.code !== 0) return { ok: false, erro: "O reconhecimento de voz falhou. Tente de novo." };
    const texto = limparTexto(r.stdout);
    return texto ? { ok: true, texto } : { ok: false, erro: "Não ouvi nada. Fale mais perto do microfone e tente de novo." };
  } catch (e) {
    return { ok: false, erro: e && e.timeout ? "O reconhecimento demorou demais. Grave um trecho menor." : "O reconhecimento de voz não abriu." };
  } finally {
    apagar(arquivo);
  }
}

module.exports = { MAX_WAV, localizar, ehWav, limparTexto, transcrever };
