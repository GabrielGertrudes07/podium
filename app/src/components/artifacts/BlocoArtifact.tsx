// Como um artifact aparece NA conversa (plano 67d): pequeno = cartão com a prévia inline (iframe isolado, imagem, markdown);
// grande, ou que já foi ao painel = chip que abre o painel; versão nova de um já mostrado = linha "atualizado (vN)".
// Nada aqui muda de altura depois de pronto (a conversa não pula): o cartão tem altura fixa e rola por dentro.
import { useCallback, useEffect, useRef, useState, type MouseEvent, type RefObject } from "react";
import type { ChatArtifactEvent } from "@contrato/types";
import { formaNaConversa } from "@/lib/artifacts/registro";
import { useArtifacts, useSessaoDoChat } from "./ArtifactsProvider";
import { ALTURA_MINIATURA, VistaArtifact } from "./VistaArtifact";

const ROTULO: Record<ChatArtifactEvent["type"], string> = { html: "Página", md: "Documento", svg: "Imagem vetorial", image: "Imagem" };

const FORMATO: Record<ChatArtifactEvent["type"], string> = { html: "HTML", md: "MD", svg: "SVG", image: "IMG" };

/** "plano-presidente-brasil.md" → "plano presidente brasil" (o nome amigável do cartão, sem extensão). */
export function tituloAmigavel(titulo: string): string {
  const sem = titulo.replace(/\.(md|html?|svg|png|jpe?g|gif|webp)$/i, "");
  const limpo = sem.replace(/[-_]+/g, " ").trim();
  return limpo ? limpo.charAt(0).toUpperCase() + limpo.slice(1) : titulo;
}

function IconeDoc({ imagem }: { imagem: boolean }) {
  return (
    <span aria-hidden="true" className="flex h-10 w-10 flex-none items-center justify-center rounded-[10px] border border-border bg-muted text-[18px]">
      {imagem ? "🖼️" : "📄"}
    </span>
  );
}

/** True só enquanto o elemento está (ou quase está) na tela: fora dela o iframe é desmontado, e histórico longo não pesa. */
function useVisivel(ref: RefObject<HTMLElement | null>, ativo: boolean): boolean {
  const [visivel, setVisivel] = useState(false);
  useEffect(() => {
    const el = ref.current;
    if (!ativo || !el || typeof IntersectionObserver === "undefined") return;
    const obs = new IntersectionObserver((es) => setVisivel(es[es.length - 1]?.isIntersecting ?? false), { rootMargin: "200px 0px" });
    obs.observe(el);
    return () => obs.disconnect();
  }, [ref, ativo]);
  return visivel;
}

interface Props {
  ev: ChatArtifactEvent;
  /** Primeira vez que este artifact aparece na conversa (os seguintes viram "atualização" ou chip). */
  primeiraVez: boolean;
}

export function BlocoArtifact({ ev, primeiraVez }: Props) {
  const arts = useArtifacts();
  const sessao = useSessaoDoChat();
  const reg = sessao ? arts.registroDe(sessao.sessionId, ev.id) : undefined;
  const forma = formaNaConversa(reg, ev, primeiraVez);
  const abrir = sessao ? () => arts.abrir(sessao.sessionId, ev.id, ev.version) : undefined;

  const imagem = ev.type === "image" || ev.type === "svg";
  const rotuloCartao = (sufixo?: string) => `${ROTULO[ev.type]} · ${FORMATO[ev.type]} · v${ev.version}${sufixo ?? ""}`;
  const focoCls = "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary";

  // Conveniência de mouse: o botão do cabeçalho é o único alvo de teclado. Link, botão, iframe ou seleção de texto não abrem o painel.
  const cliqueNoCartao = (e: MouseEvent<HTMLElement>) => {
    if ((e.target as HTMLElement).closest("a, button, iframe")) return;
    if (!(window.getSelection()?.isCollapsed ?? true)) return;
    abrir?.();
  };

  const [semMiniatura, setSemMiniatura] = useState(false);
  const aoErro = useCallback(() => setSemMiniatura(true), []);
  const areaRef = useRef<HTMLDivElement>(null);
  const comMiniatura = !!sessao && forma === "chip" && ev.size_class === "panel" && !semMiniatura;
  const visivel = useVisivel(areaRef, comMiniatura);

  if (comMiniatura && sessao) {
    // Versão do evento (não a última): o rótulo "vN" e a miniatura contam a mesma versão; versão nova chega como cartão novo.
    return (
      <figure data-testid="artifact-cartao-miniatura" onClick={cliqueNoCartao} className="cursor-pointer overflow-hidden rounded-[16px] border border-border bg-card/60 transition-colors hover:bg-muted/50 motion-reduce:transition-none">
        <button type="button" onClick={(e) => { e.stopPropagation(); abrir?.(); }} title={ev.title} className={`flex min-h-[44px] w-full items-center gap-3 px-3 py-2.5 text-left ${focoCls}`}>
          <IconeDoc imagem={imagem} />
          <span className="min-w-0 flex-1">
            <span className="block truncate text-[14px] font-medium">{tituloAmigavel(ev.title)}</span>
            <span className="block text-[12px] text-muted-foreground">{rotuloCartao()}</span>
          </span>
        </button>
        <div ref={areaRef} data-testid="artifact-miniatura" aria-hidden="true" style={{ height: ALTURA_MINIATURA }} className="relative overflow-hidden border-t border-border bg-muted/30">
          {visivel && <VistaArtifact cfg={sessao.cfg} sessionId={sessao.sessionId} art={ev} versao={ev.version} modo="miniatura" aoErro={aoErro} />}
          <div className="pointer-events-none absolute inset-x-0 bottom-0 h-12 bg-gradient-to-t from-card to-transparent" />
        </div>
      </figure>
    );
  }

  if (forma === "cartao" && sessao) {
    return (
      <figure data-testid="artifact-cartao" onClick={cliqueNoCartao} className="cursor-pointer overflow-hidden rounded-[16px] border border-border bg-card/60 transition-colors hover:bg-muted/50 motion-reduce:transition-none">
        <button type="button" onClick={(e) => { e.stopPropagation(); abrir?.(); }} title={ev.title} className={`flex min-h-[44px] w-full items-center gap-3 px-3 py-2.5 text-left ${focoCls}`}>
          <IconeDoc imagem={imagem} />
          <span className="min-w-0 flex-1">
            <span className="block truncate text-[14px] font-medium">{tituloAmigavel(ev.title)}</span>
            <span className="block text-[12px] text-muted-foreground">{rotuloCartao()}</span>
          </span>
        </button>
        <div className="border-t border-border">
          <VistaArtifact cfg={sessao.cfg} sessionId={sessao.sessionId} art={ev} versao={ev.version} modo="inline" />
        </div>
      </figure>
    );
  }

  const nome = tituloAmigavel(ev.title);
  const conteudo = (
    <>
      <IconeDoc imagem={imagem} />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[14px] font-medium">{forma === "atualizacao" ? `${nome} atualizado` : nome}</span>
        <span className="block text-[12px] text-muted-foreground">{rotuloCartao()}</span>
      </span>
    </>
  );
  const cls = "flex w-full items-center gap-3 rounded-[16px] border border-border bg-card/60 px-3 py-2.5 text-left";
  return abrir ? (
    <button type="button" data-testid="artifact-chip" title={ev.title} onClick={abrir} className={`${cls} min-h-[44px] transition-colors hover:bg-muted/50 motion-reduce:transition-none ${focoCls}`}>
      {conteudo}
    </button>
  ) : (
    <div data-testid="artifact-chip" className={cls}>{conteudo}</div>
  );
}
