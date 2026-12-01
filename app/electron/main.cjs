// Processo principal fino: abre a janela, serve o bundle em app://podium (origem permitida no CORS do
// daemon) e guarda a config (endereço e token). Todo o código de tela está em src/ e não depende de Electron.
const { app, BrowserWindow, dialog, ipcMain, nativeImage, protocol, net, nativeTheme, shell, systemPreferences } = require("electron");
const { execFile } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");
const { pathToFileURL } = require("node:url");
const { resolveAsset } = require("./serve.cjs");
const { ESQUEMA: ESQUEMA_PREVIA, cabecalhosDaPrevia, lerUrlDaPrevia, urlDoDaemon } = require("./previa.cjs");
const { EXTENSOES_FOTO, lerFoto } = require("./foto.cjs");
const voz = require("./voz.cjs");
const { modoTeste, opcoesDaJanela } = require("./modo-teste.cjs");
const { abrirNoEditor, expandeHome, navegacaoDeSubframeNegada, prepararArtifact, urlAjusteValida, urlDePRValida, urlLoginValida } = require("./acoes.cjs");

const DEFAULT_ADDR = "http://127.0.0.1:7420";
const DIST = path.join(__dirname, "..", "dist");

protocol.registerSchemesAsPrivileged([
  { scheme: "app", privileges: { standard: true, secure: true, supportFetchAPI: true } },
  // Plano 67d: prévias de artifact HTML (conteúdo de agente) com CSP própria. Sem fetch, sem service worker, sem acesso a app://.
  { scheme: "podium-previa", privileges: { standard: true, secure: true } },
]);

function dataDir() {
  return process.env.PODIUM_DATA_DIR || path.join(app.getPath("home"), "Library", "Application Support", "Podium");
}

function configFile() {
  return path.join(app.getPath("userData"), "config.json");
}

function readFileTrim(p) {
  try {
    return fs.readFileSync(p, "utf8").trim();
  } catch {
    return "";
  }
}

/** Config salva > variáveis de ambiente > token local do daemon (modo --fake usa <data-dir>/fake/token). */
function loadConfig() {
  try {
    const c = JSON.parse(fs.readFileSync(configFile(), "utf8"));
    if (c && c.addr && c.token) return c;
  } catch {
    /* sem config salva */
  }
  const addr = process.env.PODIUM_ADDR ? normalizeAddr(process.env.PODIUM_ADDR) : DEFAULT_ADDR;
  const token =
    process.env.PODIUM_TOKEN ||
    readFileTrim(path.join(dataDir(), process.env.PODIUM_FAKE === "1" ? "fake/token" : "token"));
  return token ? { addr, token } : null;
}

function normalizeAddr(a) {
  const v = String(a).trim().replace(/\/+$/, "");
  return /^https?:\/\//.test(v) ? v : "http://" + v;
}

function saveConfig(cfg) {
  if (!cfg || typeof cfg.addr !== "string" || typeof cfg.token !== "string") throw new Error("config inválida");
  fs.mkdirSync(path.dirname(configFile()), { recursive: true });
  fs.writeFileSync(configFile(), JSON.stringify({ addr: normalizeAddr(cfg.addr), token: cfg.token }), { mode: 0o600 });
}

/** Pasta da sessão, lida do daemon (nunca um caminho vindo da tela): o id precisa existir lá. */
async function pastaDaSessao(id) {
  const cfg = loadConfig();
  if (!cfg) throw new Error("O app ainda não está conectado ao daemon.");
  let r;
  try {
    r = await fetch(`${cfg.addr}/v1/sessions/${encodeURIComponent(id)}`, {
      headers: { Authorization: `Bearer ${cfg.token}` },
      signal: AbortSignal.timeout(5000),
    });
  } catch {
    throw new Error("Não consegui falar com o daemon para achar a pasta da sessão.");
  }
  if (r.status === 404) throw new Error("A sessão não existe mais.");
  if (!r.ok) throw new Error(`O daemon recusou a consulta da sessão (HTTP ${r.status}).`);
  const s = await r.json();
  return expandeHome(String(s.folder ?? ""), app.getPath("home"));
}

/** Executa sem shell: comando e argumentos separados; rejeita se o comando não existe ou sai com erro. */
function executar(cmd, args) {
  return new Promise((resolve, reject) => {
    execFile(cmd, args, { timeout: 10_000 }, (err) => (err ? reject(err) : resolve()));
  });
}

const DEV_URL = process.env.PODIUM_DEV_URL;

/** Só o nosso bundle (app://podium) ou, em desenvolvimento, o servidor do Vite. */
function isTrusted(url) {
  try {
    const u = new URL(url);
    if (u.protocol === "app:") return u.hostname === "podium";
    return !!DEV_URL && u.origin === new URL(DEV_URL).origin;
  } catch {
    return false;
  }
}

function fromTrustedFrame(e) {
  return !!e.senderFrame && isTrusted(e.senderFrame.url);
}

function createWindow() {
  // Plano 56: em modo teste (e2e) a janela nasce oculta; nada chama show()/focus() em lugar nenhum deste arquivo.
  const win = new BrowserWindow(opcoesDaJanela({
    width: 1360,
    height: 860,
    minWidth: 1000,
    minHeight: 600,
    title: "Podium",
    backgroundColor: nativeTheme.shouldUseDarkColors ? "#0c0c0e" : "#eeeef2",
    webPreferences: {
      preload: path.join(__dirname, "preload.cjs"),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true,
    },
  }, process.env));
  // Nenhuma página externa abre janela nem recebe a janela: o preload expõe o token a quem estiver nela.
  win.webContents.setWindowOpenHandler(() => ({ action: "deny" }));
  win.webContents.on("will-navigate", (e, url) => {
    if (!isTrusted(url)) e.preventDefault();
  });
  // Plano 67d: o iframe do artifact (conteúdo de agente, sandbox sem same-origin) não navega para lugar nenhum: link, formulário e
  // `location =` são cancelados. `window.open` já é negado acima. O frame principal segue só com a trava isTrusted.
  win.webContents.on("will-frame-navigate", (e) => {
    if (navegacaoDeSubframeNegada(e.isMainFrame, e.url)) e.preventDefault();
  });
  win.loadURL(DEV_URL || "app://podium/index.html");
  return win;
}

// Plano 56: e2e sem Dock (no macOS o ícone saltando também chama a atenção). Antes do ready, para nem aparecer.
if (modoTeste(process.env)) app.dock?.hide();

app.whenReady().then(() => {
  // Serve dist/ em app://podium com proteção contra path traversal.
  protocol.handle("app", (req) => {
    const r = resolveAsset(DIST, req.url);
    if (r.status !== 200) return new Response("negado", { status: r.status });
    return net.fetch(pathToFileURL(r.file).toString());
  });
  // Plano 67d: a prévia HTML de um artifact. O processo principal busca no daemon (com o token, que nunca vai para a prévia) e
  // responde com a CSP da prévia. O daemon valida caminho, tamanho e tipo e embute os arquivos relativos como data URI.
  protocol.handle(ESQUEMA_PREVIA, async (req) => {
    const texto = (status, msg) => new Response(`<!doctype html><meta charset="utf-8"><p style="font:14px sans-serif;padding:16px">${msg}</p>`, { status, headers: cabecalhosDaPrevia() });
    if (req.method !== "GET") return texto(405, "Pedido não permitido.");
    const p = lerUrlDaPrevia(req.url);
    if (!p) return texto(400, "Endereço de prévia inválido.");
    const cfg = loadConfig();
    if (!cfg) return texto(503, "O app ainda não está conectado ao daemon.");
    let r;
    try {
      r = await fetch(urlDoDaemon(cfg.addr, p), { headers: { Authorization: `Bearer ${cfg.token}` }, signal: AbortSignal.timeout(15_000) });
    } catch {
      return texto(502, "Não consegui falar com o daemon.");
    }
    if (!r.ok) return texto(r.status === 404 ? 404 : 502, "Não consegui abrir a prévia.");
    if (r.headers.get("X-Artifact-Type") !== "html") return texto(415, "Só prévias HTML abrem aqui.");
    return new Response(await r.text(), { status: 200, headers: cabecalhosDaPrevia() });
  });
  // Plano 77: reabre o app para carregar o bundle novo. `app.exit(0)` (e não `quit`) para não esperar o fechamento da janela.
  ipcMain.handle("podium:relaunch", (e) => {
    if (!fromTrustedFrame(e)) throw new Error("origem não autorizada");
    app.relaunch();
    app.exit(0);
  });
  // Plano 77: o protocolo app:// lê do disco a cada pedido (net.fetch de file://), então o fetch de version.json já vê o bundle novo;
  // este IPC existe como conferência independente do protocolo (lê o arquivo do bundle direto).
  ipcMain.handle("podium:versao-no-disco", (e) => {
    if (!fromTrustedFrame(e)) throw new Error("origem não autorizada");
    try {
      const v = JSON.parse(require("node:fs").readFileSync(path.join(DIST, "version.json"), "utf8"));
      return typeof v.build === "string" ? v.build : null;
    } catch {
      return null;
    }
  });
  ipcMain.handle("podium:get-config", (e) => {
    if (!fromTrustedFrame(e)) throw new Error("origem não autorizada");
    return loadConfig();
  });
  ipcMain.handle("podium:set-config", (e, cfg) => {
    if (!fromTrustedFrame(e)) throw new Error("origem não autorizada");
    return saveConfig(cfg);
  });
  // Plano 38: abrir o PR no navegador padrão (só https://github.com/<dono>/<repo>/pull/<n>) e a pasta da sessão no editor.
  ipcMain.handle("podium:abrir-pr", async (e, url) => {
    if (!fromTrustedFrame(e)) throw new Error("origem não autorizada");
    const u = urlDePRValida(url);
    if (!u) return { ok: false, erro: "O endereço do PR não é de github.com." };
    try {
      await shell.openExternal(u);
      return { ok: true };
    } catch {
      return { ok: false, erro: "Não consegui abrir o navegador." };
    }
  });
  // Plano 26: login de um conector (a URL vem do daemon): só https, no navegador padrão.
  ipcMain.handle("podium:abrir-login", async (e, url) => {
    if (!fromTrustedFrame(e)) throw new Error("origem não autorizada");
    const u = urlLoginValida(url);
    if (!u) return { ok: false, erro: "O endereço de login não é https." };
    try {
      await shell.openExternal(u);
      return { ok: true };
    } catch {
      return { ok: false, erro: "Não consegui abrir o navegador." };
    }
  });
  // Plano 56: Ajustes do macOS / páginas de instalação, só da lista fechada (o resto é recusado).
  ipcMain.handle("podium:abrir-ajuste", async (e, url) => {
    if (!fromTrustedFrame(e)) throw new Error("origem não autorizada");
    const u = urlAjusteValida(url);
    if (!u) return { ok: false, erro: "Endereço não permitido." };
    try {
      await shell.openExternal(u);
      return { ok: true };
    } catch {
      return { ok: false, erro: "Não consegui abrir." };
    }
  });
  // Plano 86 (foto de perfil): seletor nativo do macOS (Mídia › Fotos = biblioteca do iCloud) e leitura pelo próprio sistema
  // (entende HEIC do iPhone). Devolve só a imagem já reduzida; nunca o caminho nem outro conteúdo do arquivo.
  const lerImagem = (caminho) => lerFoto({ caminho, abrirImagem: (p) => nativeImage.createFromPath(p), tamanhoDoArquivo: (p) => fs.statSync(p).size });
  ipcMain.handle("podium:escolher-foto", async (e) => {
    if (!fromTrustedFrame(e)) throw new Error("origem não autorizada");
    const win = BrowserWindow.fromWebContents(e.sender);
    const r = await dialog.showOpenDialog(win, {
      title: "Escolha uma foto",
      message: "Suas fotos do iCloud ficam em Mídia › Fotos, na barra lateral.",
      properties: ["openFile"],
      filters: [{ name: "Imagens", extensions: EXTENSOES_FOTO }],
    });
    if (r.canceled || r.filePaths.length === 0) return { ok: false, cancelado: true };
    return lerImagem(r.filePaths[0]);
  });
  // Foto arrastada que o navegador não decodifica (HEIC): o caminho vem do SO (webUtils); caminho relativo e não imagem são recusados.
  ipcMain.handle("podium:ler-foto", async (e, caminho) => {
    if (!fromTrustedFrame(e)) throw new Error("origem não autorizada");
    return lerImagem(caminho);
  });
  // Plano 88 (G): ditado local (whisper.cpp). O estado diz o que falta instalar; a transcrição recebe o WAV e devolve só o texto.
  const pastaVoz = path.join(app.getPath("home"), "Library", "Application Support", "Podium", "voz");
  const vozLocal = () => voz.localizar({ env: process.env, existe: (p) => fs.existsSync(p), pastaVoz });
  ipcMain.handle("podium:voz-estado", async (e) => {
    if (!fromTrustedFrame(e)) throw new Error("origem não autorizada");
    const l = vozLocal();
    const mic = process.platform === "darwin" ? systemPreferences.getMediaAccessStatus("microphone") : "granted";
    return l.ok ? { ok: true, microfone: mic } : { ok: false, motivo: l.motivo, ajuda: l.ajuda, microfone: mic };
  });
  ipcMain.handle("podium:voz-microfone", async (e) => {
    if (!fromTrustedFrame(e)) throw new Error("origem não autorizada");
    if (process.platform !== "darwin") return true;
    return systemPreferences.askForMediaAccess("microphone");
  });
  ipcMain.handle("podium:voz-transcrever", async (e, bytes) => {
    if (!fromTrustedFrame(e)) throw new Error("origem não autorizada");
    const wav = Buffer.isBuffer(bytes) ? bytes : bytes instanceof Uint8Array ? Buffer.from(bytes) : null;
    return voz.transcrever({
      wav,
      local: vozLocal(),
      escreverTemp: (b) => {
        const f = path.join(os.tmpdir(), `podium-voz-${process.pid}-${Date.now()}.wav`);
        fs.writeFileSync(f, b, { mode: 0o600 });
        return f;
      },
      apagar: (f) => fs.rmSync(f, { force: true }),
      executar: (bin, args, limite) =>
        new Promise((ok, falha) => {
          const filho = require("node:child_process").spawn(bin, args, { stdio: ["ignore", "pipe", "ignore"] });
          let saida = "";
          const t = setTimeout(() => { filho.kill(); falha({ timeout: true }); }, limite);
          filho.stdout.on("data", (d) => { saida += d; });
          filho.on("error", (err) => { clearTimeout(t); falha(err); });
          filho.on("close", (code) => { clearTimeout(t); ok({ code, stdout: saida }); });
        }),
    });
  });
  ipcMain.handle("podium:abrir-no-editor", async (e, sessionId, editor) => {
    if (!fromTrustedFrame(e)) throw new Error("origem não autorizada");
    if (typeof sessionId !== "string" || !/^[A-Za-z0-9-]{1,64}$/.test(sessionId)) return { ok: false, erro: "Sessão inválida." };
    let pasta;
    try {
      pasta = await pastaDaSessao(sessionId);
    } catch (err) {
      return { ok: false, erro: err.message };
    }
    return abrirNoEditor({ editor, pasta, existe: (p) => fs.existsSync(p), executar });
  });
  // Plano 67d: "Abrir no navegador" numa prévia HTML/SVG. O app manda o HTML já com a CSP; o processo principal sanitiza o nome,
  // grava numa pasta temporária própria e abre o arquivo. Nunca recebe caminho da tela.
  ipcMain.handle("podium:abrir-artifact", async (e, titulo, html) => {
    if (!fromTrustedFrame(e)) throw new Error("origem não autorizada");
    const p = prepararArtifact(titulo, html);
    if (!p.ok) return p;
    try {
      const dir = fs.mkdtempSync(path.join(app.getPath("temp"), "podium-previa-"));
      const arquivo = path.join(dir, p.nome);
      fs.writeFileSync(arquivo, p.html, { mode: 0o600 });
      const erro = await shell.openPath(arquivo);
      return erro ? { ok: false, erro: "Não consegui abrir o navegador." } : { ok: true };
    } catch {
      return { ok: false, erro: "Não consegui gravar a prévia para abrir." };
    }
  });
  createWindow();
  app.on("activate", () => {
    if (BrowserWindow.getAllWindows().length === 0) createWindow();
  });
});

app.on("window-all-closed", () => {
  if (process.platform !== "darwin") app.quit();
});
