// Animações curtas (120 a 250 ms), só transform e opacity. Quem pede menos movimento (sistema ou ajuste do app) não vê movimento
// (DESIGN.md, plano 25). Duração e easing vivem em variáveis CSS (tokens.css); o JS só lê.
import gsap from "gsap";

/** Plano 47: sem chave "Animações". O app segue o prefers-reduced-motion do sistema (escolha registrada no plano);
 * o atributo `data-animacoes` ("ligadas"/"reduzidas") sobrou só como gancho de teste. */
const KEY_ANTIGA = "podium.animacoes";

/** Na abertura do app: descarta o ajuste que a chave antiga lembrava (valor velho no localStorage é ignorado). */
export function iniciarAnimacoes(root: HTMLElement = document.documentElement) {
  root.removeAttribute("data-animacoes");
  try {
    localStorage.removeItem(KEY_ANTIGA);
  } catch {
    /* sem storage */
  }
}

export function reduceMotion(): boolean {
  if (typeof document !== "undefined") {
    const ajuste = document.documentElement.getAttribute("data-animacoes");
    if (ajuste === "reduzidas") return true;
    if (ajuste === "ligadas") return false;
  }
  return typeof window !== "undefined" && typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

/** Lê uma duração (ms) das variáveis CSS; `padrao` vale onde não há CSS (testes) e é o mesmo valor de tokens.css. */
export function duracaoMs(variavel: "--dur-rapida" | "--dur-media" | "--dur-lenta" | "--dur-saida", padrao: number): number {
  if (typeof document === "undefined" || typeof getComputedStyle !== "function") return padrao;
  const n = parseFloat(getComputedStyle(document.documentElement).getPropertyValue(variavel));
  return Number.isFinite(n) && n > 0 ? n : padrao;
}

export const DUR_SAIDA_PADRAO = 140;
export const duracaoSaida = () => duracaoMs("--dur-saida", DUR_SAIDA_PADRAO);

/** Entrada suave de um elemento (opacidade e leve deslocamento). Sem animação com movimento reduzido. */
export function fadeIn(el: Element | null, opts: { x?: number; y?: number; duration?: number } = {}): void {
  if (!el || reduceMotion()) return;
  const duration = Math.min(0.3, Math.max(0.15, opts.duration ?? 0.22));
  gsap.fromTo(el, { opacity: 0, x: opts.x ?? 0, y: opts.y ?? 0 }, { opacity: 1, x: 0, y: 0, duration, ease: "power2.out", clearProps: "opacity,transform" });
}
