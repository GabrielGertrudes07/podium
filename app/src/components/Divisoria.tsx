import { useRef } from "react";
import { PASSO } from "@/lib/layout";

interface Props {
  /** Qual coluna lateral esta alça controla: "esq" cresce arrastando para a direita; "dir", para a esquerda. */
  lado: "esq" | "dir";
  rotulo: string;
  valor: number;
  min: number;
  max: number;
  onMudar: (px: number, persistir: boolean) => void;
  onReset: () => void;
}

/** Alça entre duas colunas: arrasto com o mouse, setas ±16 px com foco, duplo clique volta ao padrão. Some abaixo de md (celular). */
export function Divisoria({ lado, rotulo, valor, min, max, onMudar, onReset }: Props) {
  const arraste = useRef<{ x: number; valor: number; ultimo: number } | null>(null);
  const sinal = lado === "esq" ? 1 : -1;

  return (
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label={rotulo}
      aria-valuenow={valor}
      aria-valuemin={min}
      aria-valuemax={max}
      tabIndex={0}
      data-testid={`divisoria-${lado}`}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        e.currentTarget.setPointerCapture?.(e.pointerId);
        arraste.current = { x: e.clientX, valor, ultimo: valor };
        document.body.style.userSelect = "none";
      }}
      onPointerMove={(e) => {
        const a = arraste.current;
        if (!a) return;
        a.ultimo = a.valor + sinal * (e.clientX - a.x);
        onMudar(a.ultimo, false);
      }}
      onPointerUp={(e) => {
        const a = arraste.current;
        if (!a) return;
        arraste.current = null;
        document.body.style.userSelect = "";
        e.currentTarget.releasePointerCapture?.(e.pointerId);
        onMudar(a.ultimo, true);
      }}
      onPointerCancel={() => {
        arraste.current = null;
        document.body.style.userSelect = "";
      }}
      onDoubleClick={onReset}
      onKeyDown={(e) => {
        // a seta aponta para onde a divisória anda; a lateral da direita cresce quando ela vai para a esquerda
        const dir = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
        if (dir === 0) return;
        e.preventDefault();
        onMudar(valor + sinal * dir * PASSO, true);
      }}
      className="group hidden w-3 flex-none cursor-col-resize touch-none items-stretch justify-center focus-visible:outline-none md:flex"
    >
      <span
        aria-hidden="true"
        className="w-px bg-border transition-colors group-hover:w-[2px] group-hover:bg-primary/60 group-focus-visible:w-[2px] group-focus-visible:bg-primary motion-reduce:transition-none"
      />
    </div>
  );
}
