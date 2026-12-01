// Bloco de código do chat (plano 67B): realce sob demanda e botão Copiar. Durante o streaming não realça (re-colorir a cada
// pedaço custa caro e pisca); realça quando a mensagem fecha.
import { useEffect, useState } from "react";
import { cn } from "@/lib/cn";
import { realcar } from "@/lib/chat/realce";

export function Codigo({ codigo, linguagem, realcarAgora = true }: { codigo: string; linguagem: string; realcarAgora?: boolean }) {
  const [html, setHtml] = useState<string | null>(null);
  const [copiado, setCopiado] = useState(false);
  useEffect(() => {
    if (!realcarAgora || !linguagem) return;
    let vivo = true;
    void realcar(codigo, linguagem).then((h) => vivo && setHtml(h));
    return () => {
      vivo = false;
    };
  }, [codigo, linguagem, realcarAgora]);
  useEffect(() => {
    if (!copiado) return;
    const t = setTimeout(() => setCopiado(false), 1500);
    return () => clearTimeout(t);
  }, [copiado]);
  const copiar = async () => {
    try {
      await navigator.clipboard.writeText(codigo);
      setCopiado(true);
    } catch {
      /* sem permissão da área de transferência: o botão só não confirma */
    }
  };
  return (
    <div data-testid="bloco-codigo" className="cx-codigo my-3 overflow-hidden rounded-[14px] border border-border bg-background">
      <div className="flex items-center justify-between gap-2 border-b border-border px-3 py-1 text-[11.5px] text-muted-foreground">
        <span>{linguagem || "texto"}</span>
        <button
          type="button"
          onClick={() => void copiar()}
          aria-label={copiado ? "Código copiado" : "Copiar código"}
          className={cn("min-h-[28px] rounded-full px-2.5 hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary", copiado && "text-run")}
        >
          {copiado ? "Copiado" : "Copiar"}
        </button>
      </div>
      <pre className="m-0 overflow-x-auto px-3 py-2.5 font-mono text-[12.5px] leading-[1.6]">
        {html !== null ? <code className={`hljs language-${linguagem}`} dangerouslySetInnerHTML={{ __html: html }} /> : <code>{codigo}</code>}
      </pre>
    </div>
  );
}
