// Ações do plano 38 que só a casca Electron sabe fazer: abrir o PR no navegador e a pasta da sessão no editor.
// Puro e injetável (sem Electron aqui) para testar: quem chama passa `existe` e `executar`.
const path = require("node:path");

/** Editores aceitos. O cliente só escolhe a chave; o comando nunca vem de fora (lista fechada, sem shell). */
const EDITORES = {
  code: { rotulo: "Visual Studio Code", cli: "code", app: "Visual Studio Code" },
  cursor: { rotulo: "Cursor", cli: "cursor", app: "Cursor" },
  windsurf: { rotulo: "Windsurf", cli: "windsurf", app: "Windsurf" },
  zed: { rotulo: "Zed", cli: "zed", app: "Zed" },
  subl: { rotulo: "Sublime Text", cli: "subl", app: "Sublime Text" },
  antigravity: { rotulo: "Antigravity", cli: "antigravity", app: "Antigravity" },
};
const EDITOR_PADRAO = "code";

const PR_PATH = /^\/[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+\/pull\/[0-9]+\/?$/;

/** Plano 56: endereços que "Primeiros passos" pode abrir (Ajustes do macOS e páginas de instalação). Lista fechada, igual à do daemon. */
const AJUSTES_PERMITIDOS = new Set([
  "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles",
  "x-apple.systempreferences:com.apple.LoginItems-Settings.extension",
  "https://docs.claude.com/en/docs/claude-code/setup",
  "https://github.com/openai/codex",
]);

/** O endereço, se estiver exatamente na lista fechada; "" caso contrário. */
function urlAjusteValida(url) {
  return typeof url === "string" && AJUSTES_PERMITIDOS.has(url) ? url : "";
}

/** Plano 26: URL de login de um conector (OAuth, vem do daemon): só https, sem usuário/senha embutidos nem porta fora do padrão. "" se não for. */
function urlLoginValida(url) {
  if (typeof url !== "string" || url.length === 0 || url.length > 4000) return "";
  let u;
  try {
    u = new URL(url);
  } catch {
    return "";
  }
  if (u.protocol !== "https:" || !u.hostname || u.port !== "" || u.username || u.password) return "";
  return u.href;
}

/** URL de PR do GitHub (https://github.com/<dono>/<repo>/pull/<n>) normalizada, ou "" se não for exatamente isso. */
function urlDePRValida(url) {
  if (typeof url !== "string" || url.length === 0 || url.length > 300) return "";
  let u;
  try {
    u = new URL(url);
  } catch {
    return "";
  }
  if (u.protocol !== "https:" || u.hostname !== "github.com" || u.port !== "" || u.username || u.password) return "";
  if (!PR_PATH.test(u.pathname)) return "";
  return `https://github.com${u.pathname.replace(/\/$/, "")}`;
}

/** "~" e "~/x" viram o home; o resto fica como está. */
function expandeHome(p, home) {
  if (p === "~") return home;
  if (p.startsWith("~/")) return path.join(home, p.slice(2));
  return p;
}

/**
 * Plano 194: editores instalados nesta máquina (binário no PATH ou app em /Applications ou ~/Applications). Nada fixo à máquina
 * de ninguém: `existe(caminho)` e o PATH vêm de fora para testar com pastas falsas. Devolve os ids na ordem de EDITORES.
 */
function detectarEditores({ existe, path: pathEnv, home }) {
  const dirs = String(pathEnv || "").split(path.delimiter).filter(Boolean);
  const apps = ["/Applications", home ? path.join(home, "Applications") : ""].filter(Boolean);
  return Object.keys(EDITORES).filter((id) => {
    const e = EDITORES[id];
    return dirs.some((d) => existe(path.join(d, e.cli))) || apps.some((d) => existe(path.join(d, `${e.app}.app`)));
  });
}

/** Tentativas, em ordem: a CLI do editor (se estiver no PATH) e depois `open -a <App>` (o app aberto pelo Dock quase nunca tem a CLI no PATH). */
function tentativas(editorId, pasta) {
  const e = EDITORES[editorId];
  return [
    { via: e.cli, cmd: e.cli, args: [pasta] },
    { via: `open -a ${e.app}`, cmd: "open", args: ["-a", e.app, pasta] },
  ];
}

/**
 * Abre `pasta` no editor. `existe(pasta)` e `executar(cmd, args)` (promessa; rejeita se não achou o comando ou saiu com erro)
 * vêm de fora. Nunca monta string de shell: o caminho vai como argumento.
 * @returns {Promise<{ok: true, via: string} | {ok: false, erro: string}>}
 */
async function abrirNoEditor({ editor, pasta, existe, executar }) {
  const id = editor == null || editor === "" ? EDITOR_PADRAO : editor;
  if (typeof id !== "string" || !Object.prototype.hasOwnProperty.call(EDITORES, id)) return { ok: false, erro: "Editor desconhecido. Escolha outro nas configurações." };
  if (typeof pasta !== "string" || !path.isAbsolute(pasta)) return { ok: false, erro: "A sessão não tem uma pasta válida para abrir." };
  if (!existe(pasta)) return { ok: false, erro: `A pasta ${pasta} não existe mais.` };
  for (const t of tentativas(id, pasta)) {
    try {
      await executar(t.cmd, t.args);
      return { ok: true, via: t.via };
    } catch {
      /* próxima tentativa */
    }
  }
  return { ok: false, erro: `Não consegui abrir no ${EDITORES[id].rotulo}. Confira se ele está instalado (ou escolha outro editor).` };
}

/** Plano 67d: tamanho máximo da prévia que o app grava para abrir no navegador (o daemon já limita o artifact a 5 MB + assets embutidos). */
const ARTIFACT_MAX = 16 * 1024 * 1024;

/**
 * Prepara a prévia para virar arquivo: nome seguro (só letras, números, ponto, hífen e sublinhado, sempre .html) e conteúdo
 * em texto. A pasta e o caminho final são do processo principal (nunca da tela).
 * @returns {{ok: true, nome: string, html: string} | {ok: false, erro: string}}
 */
function prepararArtifact(titulo, html) {
  if (typeof html !== "string" || html.length === 0) return { ok: false, erro: "Não há conteúdo para abrir." };
  if (Buffer.byteLength(html, "utf8") > ARTIFACT_MAX) return { ok: false, erro: "A prévia é grande demais para abrir no navegador." };
  const base = (typeof titulo === "string" ? titulo : "")
    .normalize("NFKD")
    .replace(/[\u0300-\u036f]/g, "")
    .replace(/\.[A-Za-z0-9]{1,5}$/, "")
    .replace(/[^A-Za-z0-9_-]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 60);
  return { ok: true, nome: `${base || "previa"}.html`, html };
}

/**
 * Plano 67d: navegação de um SUBframe (o iframe do artifact). O app não deixa o conteúdo gerado por agente navegar para lugar
 * nenhum (link, formulário, `location =`): só o carregamento do próprio documento da prévia (podium-previa://) e do about:srcdoc/blank
 * do iframe passam. Só o frame principal navega por conta própria (ele tem a sua trava, isTrusted).
 */
function navegacaoDeSubframeNegada(ehFramePrincipal, url, permitidas) {
  if (ehFramePrincipal !== false) return false;
  if (typeof url === "string" && permitidas && permitidas.has(origemDaPreviaApp(url))) return false;
  return !(typeof url === "string" && /^(podium-previa:\/\/|about:(srcdoc|blank)$)/.test(url));
}

/**
 * Plano 180: prévia do app do worktree. O daemon sobe o app em 127.0.0.1:porta; o iframe do painel o carrega. Só esse formato
 * (loopback, porta de 4 ou 5 dígitos, sem caminho) é aceito; devolve a origem normalizada ou "" se inválido.
 */
function origemDaPreviaApp(url) {
  const m = typeof url === "string" ? /^http:\/\/127\.0\.0\.1:(\d{4,5})(\/.*)?$/.exec(url) : null;
  if (!m || Number(m[1]) > 65535) return "";
  return `http://127.0.0.1:${m[1]}`;
}

module.exports = { EDITORES, EDITOR_PADRAO, urlDePRValida, urlAjusteValida, urlLoginValida, expandeHome, tentativas, detectarEditores, abrirNoEditor, prepararArtifact, navegacaoDeSubframeNegada, origemDaPreviaApp, ARTIFACT_MAX };
