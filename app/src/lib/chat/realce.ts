// Realce de código do chat (plano 67B): highlight.js carregado sob demanda (só quando aparece um bloco de código), com um
// punhado de linguagens. A saída do highlight.js já vem com o texto escapado; linguagem desconhecida fica sem cor.
type Hljs = typeof import("highlight.js/lib/core").default;

let carregando: Promise<Hljs> | null = null;

const ALIAS: Record<string, string> = { sh: "bash", shell: "bash", zsh: "bash", console: "bash", js: "javascript", jsx: "javascript", ts: "typescript", tsx: "typescript", py: "python", golang: "go", yml: "yaml", html: "xml", svg: "xml", md: "markdown" };

export function linguagemNormalizada(l: string): string {
  const k = l.trim().toLowerCase();
  return ALIAS[k] ?? k;
}

function carregar(): Promise<Hljs> {
  carregando ??= (async () => {
    const [{ default: hljs }, go, ts, js, json, bash, py, sql, css, xml, yaml, md, diff] = await Promise.all([
      import("highlight.js/lib/core"),
      import("highlight.js/lib/languages/go"),
      import("highlight.js/lib/languages/typescript"),
      import("highlight.js/lib/languages/javascript"),
      import("highlight.js/lib/languages/json"),
      import("highlight.js/lib/languages/bash"),
      import("highlight.js/lib/languages/python"),
      import("highlight.js/lib/languages/sql"),
      import("highlight.js/lib/languages/css"),
      import("highlight.js/lib/languages/xml"),
      import("highlight.js/lib/languages/yaml"),
      import("highlight.js/lib/languages/markdown"),
      import("highlight.js/lib/languages/diff"),
    ]);
    hljs.registerLanguage("go", go.default);
    hljs.registerLanguage("typescript", ts.default);
    hljs.registerLanguage("javascript", js.default);
    hljs.registerLanguage("json", json.default);
    hljs.registerLanguage("bash", bash.default);
    hljs.registerLanguage("python", py.default);
    hljs.registerLanguage("sql", sql.default);
    hljs.registerLanguage("css", css.default);
    hljs.registerLanguage("xml", xml.default);
    hljs.registerLanguage("yaml", yaml.default);
    hljs.registerLanguage("markdown", md.default);
    hljs.registerLanguage("diff", diff.default);
    return hljs;
  })();
  return carregando;
}

/** HTML realçado (seguro: o highlight.js escapa o texto) ou null se a linguagem não é conhecida. */
export async function realcar(codigo: string, linguagem: string): Promise<string | null> {
  if (!linguagem || codigo.length > 60_000) return null;
  try {
    const hljs = await carregar();
    const l = linguagemNormalizada(linguagem);
    if (!hljs.getLanguage(l)) return null;
    return hljs.highlight(codigo, { language: l, ignoreIllegals: true }).value;
  } catch {
    return null;
  }
}
