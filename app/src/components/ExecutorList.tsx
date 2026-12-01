import { tituloOuPadrao } from "@/lib/titulo";
import { useCallback, useEffect, useRef, useState } from "react";
import type { Session } from "@contrato/types";
import { cn } from "@/lib/cn";
import { formatUsd } from "@/lib/format";
import { dicaSegundoPlano, esperandoSegundoPlano, filhasParadas, motivoEncerrada, motivoParada, ROTULO_SEGUNDO_PLANO, rotuloFilhasParadas, tempoParado } from "@/lib/sessions";
import { AgentIcon } from "./AgentIcon";
import { ContaDaSessao } from "./ContaDaSessao";
import { rotuloModeloEsforco } from "@/lib/modelos";
import { detalhesDaSessao } from "@/lib/detalhes";
import { GitBadges } from "./GitBadges";
import { SessionMenu } from "./SessionMenu";
import { StatusDot } from "./StatusDot";
import { TituloEditavel } from "./TituloEditavel";

interface Props {
  parent: Session | null;
  executors: Session[];
  selectedId: string | null;
  onSelect: (id: string) => void;
  /** Relógio injetável (testes); o tempo parado só avança quando a lista renderiza de novo. */
  agora?: Date;
  /**
   * Plano 64: as mesmas ações do menu da lista de sessões, agora em cada card (⋯, botão direito, tecla de menu).
   * Cada uma recebe a executora do card; nenhuma toca a mãe nem as irmãs. Sem nenhuma, o card não tem menu.
   */
  onRename?: (s: Session, titulo: string) => void;
  onEnd?: (s: Session) => void;
  onResume?: (s: Session) => void;
  onCopyId?: (s: Session) => void;
  onAbrirPR?: (s: Session) => void;
  onAbrirEditor?: (s: Session) => void;
  onMover?: (s: Session) => void;
  onNaoLida?: (s: Session) => void;
  onFork?: (s: Session, worktree: boolean) => void;
  /** Plano 84: última etapa que cada executora reportou (id da filha → texto de reportar_status). Sem etapa, o card não mostra a linha. */
  etapas?: Record<string, string>;
}

/**
 * Plano 84 (R2-6): a coluna de executoras só existe quando há o que mostrar: a sessão é orquestradora ou já tem filha.
 * Sessão normal sem filhas (ou nenhuma sessão aberta) fica sem coluna; ela volta sozinha quando a sessão vira orquestradora
 * ou ganha uma filha. O App usa a mesma função para recolher a coluna e a alça de largura.
 */
export function temExecutoras(parent: Session | null, executors: Session[]): boolean {
  return !!parent && (parent.orchestrator || executors.length > 0);
}

/** "2 rodando, 1 esperando você, 3 paradas": por extenso, só o que não é zero (plano 23, item C). */
export function contadorExecutoras(executors: Session[]): string {
  const n = (st: Session["status"]) => executors.filter((e) => e.status === st).length;
  const fundo = executors.filter(esperandoSegundoPlano).length; // plano 62: esperando segundo plano é trabalho, não parada
  const run = n("ativa") + fundo;
  const wait = n("precisa_voce");
  const stopped = n("parada") - fundo;
  return [run > 0 ? `${run} rodando` : "", wait > 0 ? `${wait} esperando você` : "", stopped > 0 ? `${stopped} ${stopped === 1 ? "parada" : "paradas"}` : ""]
    .filter(Boolean)
    .join(", ");
}

/** Coluna direita: executoras da orquestradora escolhida (só estrutura; árvore e ações vêm nas fases 04/05). */
export function ExecutorList({ parent, executors, selectedId, onSelect, agora, onRename, onEnd, onResume, onCopyId, onAbrirPR, onAbrirEditor, onMover, onNaoLida, onFork, etapas }: Props) {
  const hoje = agora ?? new Date();
  const temMenu = !!(onRename || onEnd || onResume || onCopyId || onAbrirPR || onAbrirEditor || onMover || onNaoLida || onFork);
  const [menu, setMenu] = useState<{ id: string; x: number; y: number } | null>(null);
  const [editandoId, setEditandoId] = useState<string | null>(null);
  const gatilho = useRef<HTMLElement | null>(null);
  const editou = useRef<string | null>(null);
  const fechar = useCallback(() => {
    setMenu(null);
    gatilho.current?.focus(); // o foco volta ao card (ou ao ⋯) que abriu o menu
  }, []);
  // Terminou a edição pelo teclado (nada mais tomou o foco): o foco volta ao card em vez de se perder.
  useEffect(() => {
    if (editandoId !== null) {
      editou.current = editandoId;
      return;
    }
    const id = editou.current;
    editou.current = null;
    if (id && document.activeElement === document.body) document.querySelector<HTMLElement>(`button[data-session-id="${id}"]`)?.focus();
  }, [editandoId]);
  // A executora some da lista (encerrou, trocou de mãe) com o menu ou o campo abertos: não deixa menu de uma sessão que não está mais aqui.
  useEffect(() => {
    if (menu && !executors.some((e) => e.id === menu.id)) setMenu(null);
    if (editandoId && !executors.some((e) => e.id === editandoId)) setEditandoId(null);
  }, [executors, menu, editandoId]);
  const doMenu = menu ? executors.find((e) => e.id === menu.id) : undefined;
  const seloParadas = parent ? rotuloFilhasParadas(filhasParadas(parent)) : "";
  const resumo = contadorExecutoras(executors);
  if (!temExecutoras(parent, executors)) return null;
  return (
    <aside
      aria-label="Executoras"
      data-tour="executoras"
      className="flex max-h-[40vh] w-full flex-none flex-col bg-background md:max-h-none md:w-[var(--col-dir,280px)]"
    >
      <div className="px-4 pb-2 pt-4">
        <span className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">Executoras</span>
        {(resumo || seloParadas) && (
          <div data-testid="executoras-resumo" className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-muted-foreground">
            {resumo && (
              <span data-testid="contador-executoras" className="whitespace-nowrap">
                {resumo}
              </span>
            )}
            {seloParadas && (
              <span
                data-testid="selo-executoras-paradas"
                className="whitespace-nowrap rounded-full border border-wait/50 px-2 py-0.5 text-wait-text"
                title="Filhas que pararam e não avisaram que concluíram"
              >
                {seloParadas}
              </span>
            )}
          </div>
        )}
      </div>
      <div className="scroll min-h-0 flex-1 px-3 pb-3">
        {executors.length === 0 ? (
          <div className="rounded-3xl bg-muted p-4 text-muted-foreground">Nenhuma executora ainda.</div>
        ) : (
          executors.map((e) => {
            const editando = editandoId === e.id;
            const etapa = etapas?.[e.id] ?? "";
            // O contorno é do wrapper (o card e o "Detalhes" são irmãos: um disclosure não cabe dentro de um botão).
            const moldura = cn(
              "relative mb-2 rounded-3xl border transition-colors",
              e.id === selectedId
                ? "border-primary bg-muted"
                : e.status === "precisa_voce"
                  ? "border-wait/60 bg-card hover:bg-muted/60"
                  : "border-border bg-card hover:bg-muted/60",
            );
            const cartao = cn("block w-full rounded-3xl p-3.5 text-left", temMenu && "pr-12 md:pr-10");
            const valorCusto =
              e.cost_usd >= 0.005 ? (
                <span data-testid="custo-executora" aria-label={`Custo: ${formatUsd(e.cost_usd)}`} className="ml-auto flex-none pl-2 text-[11px] tabular-nums text-muted-foreground">
                  {formatUsd(e.cost_usd)}
                </span>
              ) : null;
            // O valor vai no canto inferior direito, na última linha visível: etapa > encerrada > detalhe de parada/segundo plano > status.
            const textoParada = esperandoSegundoPlano(e)
              ? [e.stopped_detail, tempoParado(e, hoje)].filter(Boolean).join(" · ")
              : e.status === "parada" && (tempoParado(e, hoje) !== "" || motivoParada(e) !== "")
                ? [tempoParado(e, hoje) !== "" ? `parada ${tempoParado(e, hoje)}` : "", motivoParada(e)].filter(Boolean).join(" · ")
                : "";
            const textoEncerrada = motivoEncerrada(e);
            const custoNaEtapa = !!etapa;
            const custoNaEncerrada = !etapa && textoEncerrada !== "";
            const custoNoDetalhe = !etapa && !custoNaEncerrada && (esperandoSegundoPlano(e) || textoParada !== "");
            const custoNoStatus = !etapa && !custoNaEncerrada && !custoNoDetalhe;
            const corpo = (
              <>
                <div className="flex items-start justify-between gap-2">
                  {editando ? (
                    <span className="min-w-0 flex-1">
                      <TituloEditavel
                        valor={e.title}
                        editando
                        onEditar={() => {}}
                        onSalvar={(t) => {
                          setEditandoId(null);
                          onRename?.(e, t);
                        }}
                        onCancelar={() => setEditandoId(null)}
                        className="font-medium"
                      />
                    </span>
                  ) : (
                    <span title={e.title} className="line-clamp-2 min-w-0 break-words font-medium">
                      {e.title}
                    </span>
                  )}
                </div>
                <div className="mt-1.5 flex items-center gap-1.5 text-[11px] text-muted-foreground">
                  <span data-testid="status-executora" className="flex-none whitespace-nowrap">
                    {esperandoSegundoPlano(e) ? (
                      <StatusDot status="ativa" rotulo={ROTULO_SEGUNDO_PLANO} dica={dicaSegundoPlano(e, hoje)} semCorte />
                    ) : (
                      <StatusDot status={e.status} semCorte />
                    )}
                  </span>
                  <AgentIcon agent={e.agent} className="h-3.5 w-3.5 flex-none" />
                  <span data-testid="modelo-executora" className="truncate" title={e.model}>
                    {rotuloModeloEsforco(e)}
                  </span>
                  {custoNoStatus && valorCusto}
                </div>
                <div className="mt-1 flex min-w-0 text-[11px]">
                  <ContaDaSessao account={e.account} testid="conta-executora" />
                  {parent && e.status !== "encerrada" && e.account !== parent.account && (
                    <span
                      data-testid="selo-conta-diferente"
                      className="ml-1.5 flex-none whitespace-nowrap rounded-full border border-wait/50 px-1.5 text-wait-text"
                      title={`Esta executora está numa conta diferente da orquestradora (${parent.account || "conta padrão"}). Se ela parou por limite, a orquestradora pode movê-la de conta.`}
                    >
                      conta diferente da mãe
                    </span>
                  )}
                </div>
                {(esperandoSegundoPlano(e) || textoParada !== "") && (
                  <div className="mt-1 flex items-baseline text-[11px] text-muted-foreground">
                    <span className="min-w-0 flex-1 truncate" title={textoParada}>
                      {textoParada}
                    </span>
                    {custoNoDetalhe && valorCusto}
                  </div>
                )}
                {textoEncerrada !== "" && (
                  <div className="mt-1 flex items-baseline text-[11px] text-muted-foreground">
                    <span className="min-w-0 flex-1 truncate" title={textoEncerrada}>
                      {textoEncerrada}
                    </span>
                    {custoNaEncerrada && valorCusto}
                  </div>
                )}
                {etapa && (
                  <p data-testid="etapa-executora" title={etapa} className="mt-1.5 line-clamp-2 break-words text-[12px] leading-snug text-foreground">
                    {etapa}
                  </p>
                )}
                {custoNaEtapa && <div className="mt-1 flex">{valorCusto}</div>}
              </>
            );
            return (
              <div key={e.id} data-testid="card-executora" className={moldura}>
                {editando ? (
                  <div data-session-id={e.id} className={cartao}>
                    {corpo}
                  </div>
                ) : (
                  <button
                    type="button"
                    data-session-id={e.id}
                    aria-current={e.id === selectedId ? "true" : undefined}
                    onClick={() => onSelect(e.id)}
                    onContextMenu={(ev) => {
                      if (!temMenu) return;
                      ev.preventDefault();
                      gatilho.current = ev.currentTarget;
                      const r = ev.currentTarget.getBoundingClientRect();
                      // pelo teclado o evento vem sem coordenadas: abre junto ao item
                      setMenu({ id: e.id, x: ev.clientX || r.left + 24, y: ev.clientY || r.bottom - 8 });
                    }}
                    onKeyDown={(ev) => {
                      if (!temMenu || !(ev.key === "ContextMenu" || (ev.shiftKey && ev.key === "F10"))) return;
                      ev.preventDefault();
                      gatilho.current = ev.currentTarget;
                      const r = ev.currentTarget.getBoundingClientRect();
                      setMenu({ id: e.id, x: r.left + 24, y: r.bottom - 8 });
                    }}
                    className={cartao}
                  >
                    {corpo}
                  </button>
                )}
                {temMenu && !editando && (
                  <button
                    type="button"
                    data-menu-gatilho
                    aria-label={`Ações de ${tituloOuPadrao(e.title)}`}
                    aria-haspopup="menu"
                    aria-expanded={menu?.id === e.id}
                    onClick={(ev) => {
                      if (menu?.id === e.id) return fechar();
                      gatilho.current = ev.currentTarget;
                      const r = ev.currentTarget.getBoundingClientRect();
                      setMenu({ id: e.id, x: r.right - 264, y: r.bottom + 4 });
                    }}
                    className="absolute right-1.5 top-1.5 grid h-11 w-11 place-items-center rounded-full text-[18px] leading-none text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:h-8 md:w-8"
                  >
                    <span aria-hidden="true">⋯</span>
                  </button>
                )}
                <DetalhesDaExecutora s={e} etapa={etapa} onAbrirPR={onAbrirPR && (() => onAbrirPR(e))} />
              </div>
            );
          })
        )}
      </div>
      {menu && doMenu && temMenu && (
        <SessionMenu
          session={doMenu}
          x={menu.x}
          y={menu.y}
          onClose={fechar}
          onRename={onRename && (() => setEditandoId(doMenu.id))}
          onEnd={onEnd && (() => onEnd(doMenu))}
          onResume={onResume && (() => onResume(doMenu))}
          onCopyId={onCopyId && (() => onCopyId(doMenu))}
          onAbrirPR={onAbrirPR && (() => onAbrirPR(doMenu))}
          onAbrirEditor={onAbrirEditor && (() => onAbrirEditor(doMenu))}
          onMover={onMover && (() => onMover(doMenu))}
          onNaoLida={onNaoLida && (() => onNaoLida(doMenu))}
          onFork={onFork && ((wt) => onFork(doMenu, wt))}
        />
      )}
    </aside>
  );
}

/**
 * Plano 84 (item A): o que não é essencial para quem começa (branch, worktree, PR, gasto, conta, pasta, id e a etapa inteira)
 * fica atrás de "Detalhes", fechado. Irmão do botão do card, não filho: botão dentro de botão não é HTML válido.
 */
function DetalhesDaExecutora({ s, etapa, onAbrirPR }: { s: Session; etapa: string; onAbrirPR?: () => void }) {
  const linhas: { rotulo: string; valor: string }[] = [];
  if (etapa) linhas.push({ rotulo: "Etapa", valor: etapa });
  for (const d of detalhesDaSessao(s)) linhas.push({ rotulo: d.rotulo, valor: d.valor });
  if (s.git?.worktree?.path) linhas.push({ rotulo: "Worktree", valor: s.git.worktree.path });
  linhas.push({ rotulo: "ID", valor: s.id });
  return (
    <details data-testid="detalhes-executora" className="group border-t border-border/60 px-3.5">
      <summary className="flex min-h-[44px] cursor-pointer list-none items-center gap-1.5 text-[12px] text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[32px] [&::-webkit-details-marker]:hidden">
        <span aria-hidden="true" className="inline-block transition-transform group-open:rotate-90">▸</span>
        Detalhes
      </summary>
      <div className="pb-3 text-[11.5px]">
        <dl>
          {linhas.map((l) => (
            <div key={l.rotulo} className="mb-1 flex gap-2">
              <dt className="w-[68px] flex-none text-muted-foreground">{l.rotulo}</dt>
              <dd className="min-w-0 flex-1 break-all">{l.valor}</dd>
            </div>
          ))}
        </dl>
        <GitBadges git={s.git} compacto omitir={["branch", "sujo", "wt"]} className="mt-1.5" onAbrirPR={onAbrirPR} />
      </div>
    </details>
  );
}
