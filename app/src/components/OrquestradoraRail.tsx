import { tituloOuPadrao } from "@/lib/titulo";
import { useEffect, useRef } from "react";
import type { Session } from "@contrato/types";
import { fadeIn } from "@/lib/motion";
import { esperandoSegundoPlano, ROTULO_SEGUNDO_PLANO } from "@/lib/sessions";
import { StatusDot } from "./StatusDot";

interface Props {
  parent: Session;
  onBack: () => void;
}

/** Com uma executora expandida, a orquestradora vira esta tira vertical (volta ao clicar ou com Esc). */
export function OrquestradoraRail({ parent, onBack }: Props) {
  const ref = useRef<HTMLButtonElement>(null);
  useEffect(() => fadeIn(ref.current, { x: -8 }), []);
  return (
    <aside aria-label="Orquestradora" className="flex h-12 w-full flex-none md:h-auto md:w-16">
      <button
        ref={ref}
        type="button"
        data-testid="rail-orquestradora"
        onClick={onBack}
        aria-label={`Voltar para a orquestradora ${tituloOuPadrao(parent.title)}`}
        className="flex min-h-[44px] w-full items-center justify-center gap-2 rounded-[28px] border border-border bg-card px-3 hover:bg-muted md:flex-col md:px-0 md:py-4"
      >
        <StatusDot status={esperandoSegundoPlano(parent) ? "ativa" : parent.status} rotulo={esperandoSegundoPlano(parent) ? ROTULO_SEGUNDO_PLANO : undefined} />
        <span className="max-w-[60vw] truncate text-[13px] font-medium md:max-h-full md:max-w-none md:[transform:rotate(180deg)] md:[writing-mode:vertical-rl]">
          {tituloOuPadrao(parent.title)} <span className="text-muted-foreground">· voltar</span>
        </span>
      </button>
    </aside>
  );
}
