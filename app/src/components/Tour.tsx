import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { cn } from "@/lib/cn";
import { reduceMotion } from "@/lib/motion";
import { acharAlvo, passosNaTela, posicaoBalao, type PassoTour, type Retangulo } from "@/lib/tour";
import { Button } from "./ui";

const FOLGA_DESTAQUE = 6; // o destaque abraça o elemento com um respiro

interface Props {
  passos: readonly PassoTour[];
  /** `pulou` = fechou antes do último passo (Pular ou Esc); `concluiu` = chegou ao fim. */
  onFechar: (motivo: "pulou" | "concluiu") => void;
}

/**
 * Tour de primeiro uso (plano 74): escurece a tela, destaca o elemento real do passo e mostra um balão com o que ele faz.
 * Teclado: Esc pula, setas e Enter avançam/voltam, Tab fica no balão. Os demais atalhos do app não valem enquanto o tour está aberto.
 * Sem movimento com `prefers-reduced-motion`. Passo sem elemento na tela é pulado (lista fixada na abertura).
 */
export function Tour({ passos, onFechar }: Props) {
  // Os passos que têm elemento na tela são fixados depois da montagem (o DOM da tela por baixo já existe), nunca durante o render.
  const [visiveis, setVisiveis] = useState<PassoTour[] | null>(null);
  useLayoutEffect(() => setVisiveis(passosNaTela(passos)), [passos]);
  const [i, setI] = useState(0);
  const [alvo, setAlvo] = useState<Retangulo | null>(null);
  const [pos, setPos] = useState<{ top: number; left: number } | null>(null);
  const balao = useRef<HTMLDivElement>(null);
  const proximo = useRef<HTMLButtonElement>(null);
  const id = useId();
  const lista = visiveis ?? [];
  const passo = lista[i];
  const ultimo = i === lista.length - 1;
  const parado = typeof document !== "undefined" && reduceMotion();

  // Sem nenhum alvo na tela não há o que mostrar: fecha em vez de deixar a tela escurecida.
  useEffect(() => {
    if (visiveis !== null && visiveis.length === 0) onFechar("pulou");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [visiveis]);

  const fechar = useCallback((motivo: "pulou" | "concluiu") => onFechar(motivo), [onFechar]);
  const avancar = useCallback(() => (ultimo ? fechar("concluiu") : setI((n) => n + 1)), [ultimo, fechar]);
  const voltar = useCallback(() => setI((n) => Math.max(0, n - 1)), []);

  // Mede o elemento do passo (e de novo ao redimensionar ou rolar) e posiciona o balão.
  const medir = useCallback(() => {
    if (!passo) return;
    const el = acharAlvo(passo.alvo);
    if (!el) {
      setAlvo(null);
      return;
    }
    const r = el.getBoundingClientRect();
    setAlvo({ top: r.top, left: r.left, width: r.width, height: r.height });
  }, [passo]);

  useLayoutEffect(() => {
    if (!passo) return;
    acharAlvo(passo.alvo)?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    medir();
    window.addEventListener("resize", medir);
    window.addEventListener("scroll", medir, true);
    return () => {
      window.removeEventListener("resize", medir);
      window.removeEventListener("scroll", medir, true);
    };
  }, [passo, medir]);

  useLayoutEffect(() => {
    if (!alvo || !balao.current) return;
    const b = balao.current.getBoundingClientRect();
    setPos(posicaoBalao(alvo, { width: b.width || 340, height: b.height || 200 }, { width: window.innerWidth, height: window.innerHeight }));
  }, [alvo, i]);

  // Foco no botão principal a cada passo; ao fechar, o foco volta a quem estava com ele.
  useEffect(() => {
    proximo.current?.focus();
  }, [passo]);
  useEffect(() => {
    const antes = document.activeElement as HTMLElement | null;
    return () => antes?.focus?.();
  }, []);

  // Teclado em captura: nada do que se digita chega aos atalhos do app por baixo.
  useEffect(() => {
    const tecla = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey || e.altKey) && e.key.toLowerCase() !== "k") return; // Cmd+R, Cmd+Q etc. seguem com o sistema; só a paleta (Cmd/Ctrl+K) é barrada
      if (e.key === "Escape") fechar("pulou");
      else if (e.key === "ArrowRight") avancar();
      else if (e.key === "ArrowLeft") voltar();
      else if (e.key === "Tab" && balao.current) {
        const alvos = [...balao.current.querySelectorAll<HTMLElement>("button:not([disabled])")];
        if (alvos.length === 0) return;
        const ini = alvos[0]!;
        const fim = alvos[alvos.length - 1]!;
        if (!balao.current.contains(document.activeElement)) {
          e.preventDefault();
          ini.focus();
        } else if (e.shiftKey && document.activeElement === ini) {
          e.preventDefault();
          fim.focus();
        } else if (!e.shiftKey && document.activeElement === fim) {
          e.preventDefault();
          ini.focus();
        }
      }
      e.stopPropagation(); // Enter e Espaço ativam o botão com foco (ação padrão do navegador), mas não chegam aos atalhos da lista
    };
    window.addEventListener("keydown", tecla, true);
    return () => window.removeEventListener("keydown", tecla, true);
  }, [fechar, avancar, voltar]);

  if (!passo) return null;
  const anima = !parado;
  return (
    <div data-testid="tour" className="fixed inset-0 z-[60]" onMouseDown={(e) => e.stopPropagation()}>
      {/* A camada transparente segura o clique: com o tour aberto, a interface por baixo não reage. */}
      <div aria-hidden="true" className="absolute inset-0" />
      {alvo ? (
        <div
          data-testid="tour-destaque"
          aria-hidden="true"
          className={cn("pointer-events-none fixed rounded-[24px] shadow-[0_0_0_9999px_rgba(0,0,0,0.6)] ring-2 ring-primary", anima && "transition-[top,left,width,height] [transition-duration:var(--dur-media)] ease-[var(--ease-podium)]")}
          style={{ top: alvo.top - FOLGA_DESTAQUE, left: alvo.left - FOLGA_DESTAQUE, width: alvo.width + 2 * FOLGA_DESTAQUE, height: alvo.height + 2 * FOLGA_DESTAQUE }}
        />
      ) : (
        <div aria-hidden="true" className="absolute inset-0 bg-black/60" />
      )}
      <div
        ref={balao}
        role="dialog"
        aria-modal="true"
        aria-labelledby={`${id}-t`}
        aria-describedby={`${id}-d`}
        data-testid="tour-balao"
        className={cn(
          "fixed flex w-[min(360px,calc(100vw-24px))] flex-col gap-2 rounded-[24px] border border-border bg-card p-4 text-[13px] shadow-lg",
          pos === null && "invisible",
          anima && "transition-[top,left] [transition-duration:var(--dur-media)] ease-[var(--ease-podium)]",
        )}
        style={pos ? { top: pos.top, left: pos.left } : { top: 0, left: 0 }}
      >
        <p className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground" aria-live="polite">
          Passo {i + 1} de {lista.length}
        </p>
        <h2 id={`${id}-t`} className="text-[15px] font-semibold leading-snug">
          {passo.titulo}
        </h2>
        <p id={`${id}-d`} className="text-muted-foreground">
          {passo.texto}
        </p>
        <div className="mt-1 flex items-center justify-between gap-2">
          {ultimo ? (
            <span />
          ) : (
            <Button variant="ghost" onClick={() => fechar("pulou")} className="min-h-[44px]">
              Pular tour
            </Button>
          )}
          <div className="flex items-center gap-2">
            {i > 0 && (
              <Button onClick={voltar} className="min-h-[44px]">
                Voltar
              </Button>
            )}
            <Button ref={proximo} variant="primary" onClick={avancar} className="min-h-[44px]">
              {ultimo ? "Concluir" : "Próximo"}
            </Button>
          </div>
        </div>
      </div>
    </div>
  );
}
