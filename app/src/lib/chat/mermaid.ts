// Diagramas do chat (plano 169): o mermaid (~MB) só entra por import() dinâmico quando aparece um bloco ```mermaid fechado.
// securityLevel "strict" + sem htmlLabels: o texto do agente vira <text> SVG, nunca HTML; o SVG ainda passa por saneamento
// (sem <script>, <foreignObject>, on* e href javascript:) antes de ir para a tela.
let carga: Promise<typeof import("mermaid").default> | null = null;
let contador = 0;

function cor(nome: string, reserva: string): string {
  const v = getComputedStyle(document.documentElement).getPropertyValue(`--${nome}`).trim();
  return v ? `hsl(${v})` : reserva;
}

function mermaid() {
  carga ??= import("mermaid").then((m) => m.default);
  return carga;
}

export function sanearSvg(svg: string): string {
  const doc = new DOMParser().parseFromString(svg, "image/svg+xml");
  if (doc.querySelector("parsererror") || doc.documentElement.localName !== "svg") throw new Error("SVG inválido");
  doc.querySelectorAll("script, foreignObject, iframe, object, embed, style[href]").forEach((n) => n.remove());
  doc.querySelectorAll("*").forEach((el) => {
    for (const a of [...el.attributes]) {
      const nome = a.name.toLowerCase();
      if (nome.startsWith("on") || ((nome === "href" || nome === "xlink:href") && /^\s*(javascript|data):/i.test(a.value))) el.removeAttribute(a.name);
    }
  });
  return new XMLSerializer().serializeToString(doc.documentElement);
}

/** Desenha o código mermaid como SVG no tema do app. Lança se a sintaxe for inválida. */
export async function desenharMermaid(codigo: string): Promise<string> {
  const m = await mermaid();
  const fundo = cor("card", "#111");
  const texto = cor("foreground", "#eee");
  const borda = cor("border", "#333");
  const primaria = cor("primary", "#8b7cf6");
  m.initialize({
    startOnLoad: false,
    securityLevel: "strict",
    htmlLabels: false,
    flowchart: { htmlLabels: false, curve: "basis" },
    theme: "base",
    fontFamily: "inherit",
    themeVariables: {
      background: "transparent",
      primaryColor: fundo,
      primaryTextColor: texto,
      primaryBorderColor: primaria,
      lineColor: cor("muted-foreground", "#999"),
      secondaryColor: cor("muted", "#222"),
      tertiaryColor: fundo,
      textColor: texto,
      nodeBorder: primaria,
      clusterBkg: "transparent",
      clusterBorder: borda,
      edgeLabelBackground: fundo,
    },
  });
  const { svg } = await m.render(`diagrama-mermaid-${++contador}`, codigo);
  return sanearSvg(svg);
}
