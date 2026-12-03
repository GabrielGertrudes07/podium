import { useEffect, useRef, type RefObject } from "react";

/** Pilha de diálogos abertos (plano 228, B8): só o de cima trata Esc e Tab; o outro espera ele fechar. */
const pilha: symbol[] = [];

/**
 * Comportamento de diálogo modal: foco entra no primeiro alvo, Tab não sai da caixa, Esc fecha (salvo `bloqueado`)
 * e o foco volta a quem abriu. `onClose` vem do pai e muda a cada render: fica em ref para o foco e o listener
 * não serem refeitos (isso roubava o foco do campo que o dono estava digitando).
 */
export function useDialog(caixa: RefObject<HTMLElement | null>, onClose: () => void, bloqueado = false, primeiroAlvo?: RefObject<HTMLElement | null>) {
  const fechar = useRef(onClose);
  fechar.current = onClose;
  const travado = useRef(bloqueado);
  travado.current = bloqueado;

  useEffect(() => {
    const id = Symbol("dialogo");
    pilha.push(id);
    const abriu = document.activeElement as HTMLElement | null;
    (primeiroAlvo?.current ?? caixa.current?.querySelector<HTMLElement>("button:not([disabled]), input, select, textarea"))?.focus();
    const tecla = (e: KeyboardEvent) => {
      if (pilha[pilha.length - 1] !== id) return; // há outro diálogo por cima: a tecla é dele
      if (e.defaultPrevented) return; // um campo interno (autocompletar da pasta) já tratou a tecla
      if (e.key === "Escape" && !travado.current) {
        e.stopPropagation();
        fechar.current();
        return;
      }
      if (e.key !== "Tab" || !caixa.current) return;
      const alvos = [...caixa.current.querySelectorAll<HTMLElement>("button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled])")];
      if (alvos.length === 0) return;
      const ini = alvos[0];
      const fim = alvos[alvos.length - 1];
      if (e.shiftKey && document.activeElement === ini) {
        e.preventDefault();
        fim.focus();
      } else if (!e.shiftKey && document.activeElement === fim) {
        e.preventDefault();
        ini.focus();
      }
    };
    window.addEventListener("keydown", tecla);
    return () => {
      window.removeEventListener("keydown", tecla);
      const pos = pilha.indexOf(id);
      if (pos >= 0) pilha.splice(pos, 1);
      abriu?.focus?.();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
}
