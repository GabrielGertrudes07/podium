// Tema: preferência do dono (claro/escuro/sistema) em `data-theme`; "sistema" remove o atributo
// e deixa o prefers-color-scheme decidir (tokens.css). Paleta do xterm por tema.
import type { ITheme } from "@xterm/xterm";

export type ThemeChoice = "sistema" | "escuro" | "claro";
const KEY = "podium.theme";

export function readTheme(): ThemeChoice {
  try {
    const v = localStorage.getItem(KEY);
    if (v === "escuro" || v === "claro") return v;
  } catch {
    /* sem storage */
  }
  return "sistema";
}

export function applyTheme(choice: ThemeChoice, root: HTMLElement = document.documentElement) {
  if (choice === "sistema") root.removeAttribute("data-theme");
  else root.setAttribute("data-theme", choice === "escuro" ? "dark" : "light");
  try {
    localStorage.setItem(KEY, choice);
  } catch {
    /* sem storage */
  }
}

export function nextTheme(c: ThemeChoice): ThemeChoice {
  return c === "sistema" ? "escuro" : c === "escuro" ? "claro" : "sistema";
}

/** Tema efetivo (resolve "sistema" pelo media query). */
export function effectiveTheme(root: HTMLElement = document.documentElement): "dark" | "light" {
  const a = root.getAttribute("data-theme");
  if (a === "dark" || a === "light") return a;
  return window.matchMedia?.("(prefers-color-scheme: light)").matches ? "light" : "dark";
}

/** "240 10% 5%" (HSL do DESIGN.md) → "#0c0c0e". */
export function hslToHex(hsl: string): string {
  const [h, s, l] = hsl.replace(/%/g, "").split(/\s+/).map(Number);
  const sat = s / 100;
  const lig = l / 100;
  const a = sat * Math.min(lig, 1 - lig);
  const f = (n: number) => {
    const k = (n + h / 30) % 12;
    const c = lig - a * Math.max(-1, Math.min(k - 3, 9 - k, 1));
    return Math.round(c * 255)
      .toString(16)
      .padStart(2, "0");
  };
  return `#${f(0)}${f(8)}${f(4)}`;
}

// Fonte única: os mesmos valores HSL de tokens.css / DESIGN.md (xterm precisa de cor literal).
export const TERMINAL_TOKENS = {
  dark: { background: "240 2% 12%", foreground: "240 3% 95%", primary: "248 90% 78%" },
  light: { background: "0 0% 100%", foreground: "240 4% 9%", primary: "248 62% 56%" },
} as const;

// Plano 49: o Claude Code (temas "ansi") pinta a linha do prompt do usuário com `ansi:blackBright` (escuro) ou
// `ansi:white` (claro) e o texto "subtle" com blackBright. No xterm padrão, brightBlack é #666 e white é #e5e5e5; sobre
// o fundo branco a faixa saía escura com texto claro. Paleta do tema claro: white vira cinza claro de faixa (texto
// escuro legível, AA), brightBlack vira cinza médio que ainda lê como texto sobre o branco e segura texto branco.
// O tema escuro NÃO muda (paleta padrão do xterm).
export const ANSI_CLARO = {
  black: "#1f2328",
  red: "#c4241f",
  green: "#1a7f37",
  yellow: "#8a5a00",
  blue: "#0b5fcc",
  magenta: "#9a2fa8",
  cyan: "#0e7490",
  white: "#e6e6ec", // faixa do prompt no tema "light-ansi"
  brightBlack: "#6b6b76", // faixa no "dark-ansi" e texto cinza
  brightRed: "#d6403a",
  brightGreen: "#2d9a4b",
  brightYellow: "#a06a00",
  brightBlue: "#2f7be0",
  brightMagenta: "#b44cc2",
  brightCyan: "#1b8aa8",
  brightWhite: "#f4f4f8",
} as const;

export function terminalTheme(mode: "dark" | "light"): ITheme {
  const t = TERMINAL_TOKENS[mode];
  return {
    ...(mode === "light" ? ANSI_CLARO : {}),
    background: hslToHex(t.background),
    foreground: hslToHex(t.foreground),
    cursor: hslToHex(t.primary),
    selectionBackground: hslToHex(t.primary) + "55",
  };
}
