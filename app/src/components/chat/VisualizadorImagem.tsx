// Plano 42: clicar numa imagem do chat abre a foto ampliada. Overlay modal (role=dialog) com a imagem ajustada à tela
// (object-contain); fecha com Esc, clique fora ou X; foco preso e devolvido à miniatura (useDialog); ← → navegam quando a
// mensagem tem mais de uma imagem. A imagem é a mesma data URI completa que o daemon devolve no evento do chat.
import { useEffect, useRef, useState } from "react";
import { cn } from "@/lib/cn";
import { useDialog } from "@/hooks/useDialog";
import { useSaida } from "@/hooks/useSaida";

export interface ImagemAmpliavel {
  src: string;
  alt: string;
}

interface Props {
  imagens: ImagemAmpliavel[];
  inicial: number;
  onClose: () => void;
}

const BOTAO =
  "grid h-11 w-11 place-items-center rounded-full bg-black/55 text-white hover:bg-black/75 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary";

export function VisualizadorImagem({ imagens, inicial, onClose }: Props) {
  const caixa = useRef<HTMLDivElement>(null);
  const fecharBtn = useRef<HTMLButtonElement>(null);
  const total = imagens.length;
  const [atual, setAtual] = useState(() => Math.min(Math.max(inicial, 0), Math.max(total - 1, 0)));
  const [falhou, setFalhou] = useState<Set<number>>(() => new Set());
  const { saindo, fechar } = useSaida(onClose);
  useDialog(caixa, fechar, false, fecharBtn);

  const varias = total > 1;
  useEffect(() => {
    if (!varias) return;
    const tecla = (e: KeyboardEvent) => {
      if (e.key === "ArrowRight") {
        e.preventDefault();
        setAtual((i) => (i + 1) % total);
      } else if (e.key === "ArrowLeft") {
        e.preventDefault();
        setAtual((i) => (i - 1 + total) % total);
      }
    };
    window.addEventListener("keydown", tecla);
    return () => window.removeEventListener("keydown", tecla);
  }, [varias, total]);

  const img = imagens[atual];
  if (!img) return null;
  const erro = falhou.has(atual);
  return (
    <div
      data-testid="visualizador-fundo"
      className={cn("fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4 sm:p-10", saindo ? "anim-fade-sai" : "anim-fade")}
      onMouseDown={(e) => e.target === e.currentTarget && fechar()}
    >
      <div
        ref={caixa}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-label={varias ? `${img.alt} (${atual + 1} de ${total})` : img.alt}
        className={cn("pointer-events-none flex h-full w-full items-center justify-center outline-none", saindo ? "anim-pop-sai" : "anim-pop")}
      >
        {erro ? (
          <p data-testid="visualizador-erro" role="alert" className="pointer-events-auto rounded-[14px] bg-card px-5 py-4 text-[13px] text-foreground">
            Não foi possível carregar esta imagem.
          </p>
        ) : (
          <img
            key={atual}
            data-testid="visualizador-imagem"
            src={img.src}
            alt={img.alt}
            onError={() => setFalhou((s) => new Set(s).add(atual))}
            className="pointer-events-auto max-h-full max-w-full rounded-[10px] object-contain shadow-lg"
          />
        )}
        <button ref={fecharBtn} type="button" aria-label="Fechar imagem" onClick={fechar} className={cn(BOTAO, "pointer-events-auto absolute right-3 top-3")}>
          <svg aria-hidden="true" viewBox="0 0 20 20" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round">
            <path d="M5 5l10 10M15 5 5 15" />
          </svg>
        </button>
        {varias && (
          <>
            <button type="button" aria-label="Imagem anterior" onClick={() => setAtual((i) => (i - 1 + total) % total)} className={cn(BOTAO, "pointer-events-auto absolute left-3 top-1/2 -translate-y-1/2")}>
              <svg aria-hidden="true" viewBox="0 0 20 20" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
                <path d="M12.5 4.5 7 10l5.5 5.5" />
              </svg>
            </button>
            <button type="button" aria-label="Próxima imagem" onClick={() => setAtual((i) => (i + 1) % total)} className={cn(BOTAO, "pointer-events-auto absolute right-3 top-1/2 -translate-y-1/2")}>
              <svg aria-hidden="true" viewBox="0 0 20 20" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
                <path d="M7.5 4.5 13 10l-5.5 5.5" />
              </svg>
            </button>
            <span data-testid="visualizador-contador" aria-hidden="true" className="pointer-events-none absolute bottom-3 left-1/2 -translate-x-1/2 rounded-full bg-black/55 px-3 py-1 text-[12px] text-white">
              {atual + 1} / {total}
            </span>
          </>
        )}
      </div>
    </div>
  );
}

/** Miniatura clicável (botão: Enter/Espaço abrem) que abre o visualizador; usada no chat e nas prévias do compositor. */
export function MiniaturaAmpliavel({ imagens, indice, className, imgClassName }: { imagens: ImagemAmpliavel[]; indice: number; className?: string; imgClassName?: string }) {
  const [aberto, setAberto] = useState(false);
  const img = imagens[indice];
  if (!img) return null;
  return (
    <>
      <button
        type="button"
        aria-label={`Ampliar ${img.alt}`}
        aria-haspopup="dialog"
        onClick={() => setAberto(true)}
        className={cn("cursor-zoom-in rounded-[14px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary", className)}
      >
        <img src={img.src} alt={img.alt} className={imgClassName} />
      </button>
      {aberto && <VisualizadorImagem imagens={imagens} inicial={indice} onClose={() => setAberto(false)} />}
    </>
  );
}
