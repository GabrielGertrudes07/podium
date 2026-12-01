// Resolve uma URL app://podium/... para um arquivo dentro de dist/, sem sair dele. Função pura, testada em src/lib/serve.test.ts.
const path = require("node:path");

/** @returns {{ status: number, file?: string }} 200 com o caminho absoluto, ou 400/403. */
function resolveAsset(dist, rawUrl) {
  let url;
  try {
    url = new URL(rawUrl);
  } catch {
    return { status: 400 };
  }
  if (url.protocol !== "app:" || url.hostname !== "podium") return { status: 403 };
  let rel;
  try {
    rel = decodeURIComponent(url.pathname === "/" ? "/index.html" : url.pathname);
  } catch {
    return { status: 400 };
  }
  if (rel.includes("\0")) return { status: 400 };
  const root = path.resolve(dist);
  const file = path.resolve(root, "." + path.sep + rel);
  if (!file.startsWith(root + path.sep)) return { status: 403 };
  return { status: 200, file };
}

module.exports = { resolveAsset };
