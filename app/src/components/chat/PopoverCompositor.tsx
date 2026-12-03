// Plano 88: painel que abre acima do botão (seletor de modelo, menu "+"). Esc e clique fora fecham; abaixo de 640 px (celular) vira
// folha de baixo com fundo escurecido. Plano 274: no desktop o painel sempre cabe na janela (clamp nas bordas, flip vertical, rolagem). Quem usa só entrega o botão (`gatilho`) e o conteúdo; o foco volta ao botão ao fechar.
import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { cn } from "@/lib/cn";
import { useAjustePopover } from "@/hooks/useFlutuante";

interface Props {
  /** Texto do leitor de tela do painel. */
  nome: string;
  /** Recebe o estado e as props de acessibilidade que o botão precisa. */
  gatilho: (p: { aberto: boolean; alternar: () => void; id: string; ref: React.RefObject<HTMLButtonElement | null> }) => ReactNode;
  children: (fechar: () => void, info: { rolagem: boolean }) => ReactNode;
  celular?: boolean;
  /** Alinha o painel à direita do botão (seletor) em vez de à esquerda (menu +). */
  aDireita?: boolean;
  className?: string;
  /** Esc: devolve true se tratou (ex.: voltar de um submenu); aí o painel não fecha. */
  aoEsc?: () => boolean;
}

export function PopoverCompositor({ nome, gatilho, children, celular = false, aDireita = false, className, aoEsc }: Props) {
  const [aberto, setAberto] = useState(false);
  const raiz = useRef<HTMLDivElement>(null);
  const botao = useRef<HTMLButtonElement>(null);
  const painel = useRef<HTMLDivElement>(null);
  const id = useId();
  const ajuste = useAjustePopover(aberto && !celular, painel, botao, { alinhar: aDireita ? "fim" : "inicio", preferir: "acima" });
  const esc = useRef(aoEsc);
  esc.current = aoEsc;
  const fechar = () => {
    setAberto(false);
    botao.current?.focus();
  };

  useEffect(() => {
    if (!aberto) return;
    const fora = (e: MouseEvent | TouchEvent) => {
      if (raiz.current && !raiz.current.contains(e.target as Node)) setAberto(false);
    };
    const tecla = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        if (esc.current?.()) return;
        fechar();
      }
    };
    document.addEventListener("mousedown", fora);
    document.addEventListener("touchstart", fora);
    document.addEventListener("keydown", tecla, true);
    return () => {
      document.removeEventListener("mousedown", fora);
      document.removeEventListener("touchstart", fora);
      document.removeEventListener("keydown", tecla, true);
    };
  }, [aberto]);

  return (
    <div ref={raiz} className={cn("relative flex-none", className)}>
      {gatilho({ aberto, alternar: () => setAberto((v) => !v), id, ref: botao })}
      {aberto && (
        <>
          {celular && <div aria-hidden="true" data-testid="folha-fundo" className="fixed inset-0 z-40 bg-black/45" onClick={() => setAberto(false)} />}
          <div
            ref={painel}
            id={id}
            role="dialog"
            aria-label={nome}
            data-testid="popover-compositor"
            data-folha={celular ? "true" : undefined}
            data-popover-compositor=""
            data-rolagem={!celular && ajuste.rolagem ? "true" : undefined}
            style={celular ? undefined : { maxHeight: Number.isFinite(ajuste.alturaMax) ? ajuste.alturaMax : undefined, transform: ajuste.dx ? `translateX(${ajuste.dx}px)` : undefined }}
            className={cn(
              "z-50 border border-border bg-popover text-[13px] shadow-lg",
              celular
                ? "fixed inset-x-0 bottom-0 max-h-[75vh] overflow-y-auto rounded-t-[22px] px-3 pb-[max(1rem,env(safe-area-inset-bottom))] pt-3"
                : cn("absolute w-[300px] max-w-[calc(100vw-1rem)] rounded-[18px] p-1.5", ajuste.vertical === "acima" ? "bottom-full mb-2" : "top-full mt-2", ajuste.rolagem && "overflow-y-auto", aDireita ? "right-0" : "left-0"),
            )}
          >
            {children(fechar, { rolagem: !celular && ajuste.rolagem })}
          </div>
        </>
      )}
    </div>
  );
}
