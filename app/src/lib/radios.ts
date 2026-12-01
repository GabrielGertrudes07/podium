import type { KeyboardEvent } from "react";

/** Setas movem a escolha dentro de um grupo de rádios (foco e seleção andam juntos, como no padrão ARIA). */
export function setasNoGrupo(e: KeyboardEvent<HTMLElement>) {
  if (!["ArrowDown", "ArrowUp", "ArrowLeft", "ArrowRight"].includes(e.key)) return;
  const radios = [...e.currentTarget.querySelectorAll<HTMLElement>('[role="radio"]:not([disabled])')];
  const i = radios.indexOf(document.activeElement as HTMLElement);
  if (i < 0) return;
  e.preventDefault();
  const d = e.key === "ArrowDown" || e.key === "ArrowRight" ? 1 : -1;
  const alvo = radios[(i + d + radios.length) % radios.length];
  alvo.focus();
  alvo.click();
}
