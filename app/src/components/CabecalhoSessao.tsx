import { useLayoutEffect, useRef, type ReactNode } from "react";
import type { Session } from "@contrato/types";
import { rotuloMovendo } from "@/lib/acoesSessao";
import { cn } from "@/lib/cn";
import { detalhesDaSessao } from "@/lib/detalhes";
import { acompanhando, dicaSegundoPlano, esperandoSegundoPlano, motivoParada, ROTULO_SEGUNDO_PLANO, rotuloAcompanhando, STATUS_TEXT } from "@/lib/sessions";
import { ContextMeter } from "./ContextMeter";
import { FaixaRolavel } from "./FaixaRolavel";
import { StatusDot } from "./StatusDot";
import { TituloEditavel } from "./TituloEditavel";

export type AbaSessao = "conversa" | "terminal" | "custo" | "chat" | "linha";

const ROTULO_ABA: Record<AbaSessao, string> = { conversa: "Conversa", terminal: "Terminal", custo: "Custo", linha: "Linha do tempo", chat: "Chat" };

interface Props {
  session: Session;
  abas: readonly AbaSessao[];
  abaAtual: AbaSessao;
  onAba: (a: AbaSessao) => void;
  editando: boolean;
  onEditar: () => void;
  onSalvar: (titulo: string) => void;
  onCancelar: () => void;
  /** Plano 42: "Retomada automática n/3 após <erro>" ("" = sem selo). */
  retomada?: string;
  /** Botão ⋯ (menu de ações), que o App controla. */
  acoes: ReactNode;
  /** Plano 110: estimativa do próximo turno (ProximoTurno); opcional. */
  proximoTurno?: ReactNode;
}


/**
 * Cabeçalho da sessão (plano 65, enxuto; plano 79: só o essencial). Linha 1: status em texto + título (o foco) … modelo ·
 * esforço e o botão Ações. Linha 2: abas à esquerda e o contexto compacto à direita. Conta, pasta, branch e gasto saem
 * da vista: ficam no hover do título e nos Detalhes do menu Ações. Sem selos de filhas paradas, "main" ou "sem commit".
 * Só o título pode ganhar reticências (com tooltip).
 */
export function CabecalhoSessao({ session: s, abas, abaAtual, onAba, editando, onEditar, onSalvar, onCancelar, acoes, retomada, proximoTurno }: Props) {
  // Indicador deslizante das abas (plano 25, item C): anda por transform; a largura só muda quando troca de aba.
  const lista = useRef<HTMLDivElement>(null);
  const indicador = useRef<HTMLSpanElement>(null);
  const primeiraMedida = useRef(true);
  useLayoutEffect(() => {
    const medir = () => {
      const ind = indicador.current;
      const aba = lista.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]');
      if (!ind || !aba) return;
      if (primeiraMedida.current) ind.style.transition = "none"; // posição inicial sem deslizar desde o canto
      ind.style.width = `${aba.offsetWidth}px`;
      ind.style.transform = `translateX(${aba.offsetLeft}px)`;
      if (primeiraMedida.current) {
        void ind.offsetWidth;
        ind.style.transition = "";
        primeiraMedida.current = false;
      }
    };
    medir();
    window.addEventListener("resize", medir);
    return () => window.removeEventListener("resize", medir);
  }, [abaAtual, abas]);
  const dicaTitulo = detalhesDaSessao(s).map((d) => `${d.rotulo}: ${d.valor}`).join("\n");
  const segundoPlano = esperandoSegundoPlano(s);
  const seguindo = acompanhando(s); // plano 91.11: orquestradora parada com executoras vivas está acompanhando, não largada
  const rotuloStatus = rotuloMovendo(s) || (segundoPlano ? ROTULO_SEGUNDO_PLANO : seguindo > 0 ? rotuloAcompanhando(seguindo) : STATUS_TEXT[s.status]);
  const motivo = motivoParada(s);
  const dicaSeg = dicaSegundoPlano(s, new Date());
  const dicaStatus = dicaSeg ? `${rotuloStatus}: ${dicaSeg}` : motivo ? `${rotuloStatus} (parou: ${motivo})` : rotuloStatus;
  return (
    <div data-testid="cabecalho-sessao" data-tour="cabecalho-sessao" className="px-5 pb-1 pt-3">
      <div data-testid="cabecalho-linha-1" className="flex items-center gap-3">
        <span data-testid="cabecalho-status" title={dicaStatus} className="flex-none">
          <StatusDot status={segundoPlano || seguindo > 0 ? "ativa" : s.status} rotulo={rotuloStatus} motivo={motivo} dica={dicaStatus} semCorte />
        </span>
        <div data-testid="cabecalho-titulo" title={dicaTitulo} className="min-w-0 flex-1">
          <TituloEditavel valor={s.title} editando={editando} onEditar={onEditar} onSalvar={onSalvar} onCancelar={onCancelar} className="text-[15px] font-semibold" />
        </div>
        {acoes}
      </div>
      <div data-testid="cabecalho-abas" className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1">
        <FaixaRolavel faixaRef={lista} role="tablist" aria-label="Painel da sessão" externoClassName="flex-none" className="scroll-x relative flex gap-1 rounded-full bg-superficie-2 p-1">
          <span
            ref={indicador}
            data-testid="aba-indicador"
            aria-hidden="true"
            className="pointer-events-none absolute bottom-1 left-0 top-1 rounded-full bg-superficie-3 transition-transform [transition-duration:var(--dur-media)] ease-[var(--ease-podium)] motion-reduce:transition-none"
          />
          {abas.map((t) => (
            <button
              key={t}
              type="button"
              role="tab"
              aria-selected={abaAtual === t}
              onClick={() => onAba(t)}
              className={cn(
                "relative z-10 min-h-[44px] flex-none whitespace-nowrap rounded-full px-3 py-1 text-[12px] font-medium text-muted-foreground transition-colors [transition-duration:var(--dur-media)] motion-reduce:transition-none md:min-h-[32px]",
                abaAtual === t && "text-foreground",
              )}
            >
              {ROTULO_ABA[t]}
            </button>
          ))}
        </FaixaRolavel>
        {proximoTurno && <span className="ml-auto opacity-60 transition-opacity hover:opacity-100 focus-within:opacity-100">{proximoTurno}</span>}
        <ContextMeter tokens={s.context_tokens} model={s.model} className={proximoTurno ? "" : "ml-auto"} />
      </div>
      {retomada && (
        <p data-testid="selo-retomada-auto" className="mt-1.5 text-[11px] text-aviso-texto">
          {retomada}
        </p>
      )}
    </div>
  );
}
