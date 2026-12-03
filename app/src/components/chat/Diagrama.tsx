// Diagrama do chat (plano 169): bloco ```mermaid fechado vira SVG no tema do app. Erro de sintaxe: volta o código normal com
// uma linha discreta. Ações: Ver código (alterna), Copiar; clicar no desenho amplia num modal com zoom simples.
import { useEffect, useRef, useState } from "react";
import { cn } from "@/lib/cn";
import { useDialog } from "@/hooks/useDialog";
import { desenharMermaid } from "@/lib/chat/mermaid";
import { Codigo } from "./Codigo";

const BTN = "min-h-[28px] rounded-full px-2.5 hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary";

function Ampliado({ svg, onClose }: { svg: string; onClose: () => void }) {
  const caixa = useRef<HTMLDivElement>(null);
  const fechar = useRef<HTMLButtonElement>(null);
  const [zoom, setZoom] = useState(1);
  useDialog(caixa, onClose, false, fechar);
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4 sm:p-10" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div ref={caixa} role="dialog" aria-modal="true" aria-label="Diagrama ampliado" className="flex max-h-full w-full max-w-5xl flex-col rounded-[14px] border border-border bg-card">
        <div className="flex items-center justify-end gap-1 border-b border-border px-3 py-1 text-[12px] text-muted-foreground">
          <button type="button" aria-label="Diminuir" className={BTN} onClick={() => setZoom((z) => Math.max(0.5, +(z - 0.25).toFixed(2)))}>−</button>
          <span data-testid="diagrama-zoom" className="w-12 text-center">{Math.round(zoom * 100)}%</span>
          <button type="button" aria-label="Aumentar" className={BTN} onClick={() => setZoom((z) => Math.min(4, +(z + 0.25).toFixed(2)))}>+</button>
          <button ref={fechar} type="button" aria-label="Fechar diagrama" className={BTN} onClick={onClose}>Fechar</button>
        </div>
        <div className="overflow-auto p-4">
          <div data-testid="diagrama-ampliado" style={{ width: `${zoom * 100}%`, minWidth: "min-content" }} className="mx-auto [&>svg]:h-auto [&>svg]:w-full" dangerouslySetInnerHTML={{ __html: svg }} />
        </div>
      </div>
    </div>
  );
}

export function Diagrama({ codigo }: { codigo: string }) {
  const [estado, setEstado] = useState<{ svg: string } | { erro: true } | null>(null);
  const [verCodigo, setVerCodigo] = useState(false);
  const [ampliar, setAmpliar] = useState(false);
  const [copiado, setCopiado] = useState(false);
  useEffect(() => {
    let vivo = true;
    setEstado(null);
    desenharMermaid(codigo).then(
      (svg) => vivo && setEstado({ svg }),
      () => vivo && setEstado({ erro: true }),
    );
    return () => {
      vivo = false;
    };
  }, [codigo]);
  useEffect(() => {
    if (!copiado) return;
    const t = setTimeout(() => setCopiado(false), 1500);
    return () => clearTimeout(t);
  }, [copiado]);

  if (estado && "erro" in estado) {
    return (
      <>
        <Codigo codigo={codigo} linguagem="mermaid" />
        <p data-testid="diagrama-erro" className="-mt-1 mb-3 text-[11.5px] text-muted-foreground">não consegui desenhar</p>
      </>
    );
  }
  if (!estado) {
    return <Codigo codigo={codigo} linguagem="mermaid" realcarAgora={false} />;
  }
  const copiar = async () => {
    try {
      await navigator.clipboard.writeText(codigo);
      setCopiado(true);
    } catch {
      /* sem permissão da área de transferência */
    }
  };
  return (
    <div data-testid="diagrama" className="my-3 overflow-hidden rounded-[14px] border border-border bg-card">
      <div className="flex items-center justify-between gap-2 border-b border-border px-3 py-1 text-[11.5px] text-muted-foreground">
        <span>diagrama</span>
        <span className="flex gap-1">
          <button type="button" aria-pressed={verCodigo} onClick={() => setVerCodigo((v) => !v)} className={cn(BTN, verCodigo && "text-foreground")}>
            {verCodigo ? "Ver diagrama" : "Ver código"}
          </button>
          <button type="button" aria-label={copiado ? "Código copiado" : "Copiar código"} onClick={() => void copiar()} className={cn(BTN, copiado && "text-run")}>
            {copiado ? "Copiado" : "Copiar"}
          </button>
        </span>
      </div>
      {verCodigo ? (
        <pre data-testid="diagrama-codigo" className="m-0 overflow-x-auto px-3 py-2.5 font-mono text-[12.5px] leading-[1.6]"><code>{codigo}</code></pre>
      ) : (
        <div
          role="img"
          aria-label="Diagrama (clique para ampliar)"
          tabIndex={0}
          data-testid="diagrama-svg"
          onClick={() => setAmpliar(true)}
          onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && (e.preventDefault(), setAmpliar(true))}
          className="w-full cursor-zoom-in overflow-x-auto p-3 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary [&>svg]:mx-auto [&>svg]:h-auto [&>svg]:max-w-none"
          dangerouslySetInnerHTML={{ __html: estado.svg }}
        />
      )}
      {ampliar && <Ampliado svg={estado.svg} onClose={() => setAmpliar(false)} />}
    </div>
  );
}
