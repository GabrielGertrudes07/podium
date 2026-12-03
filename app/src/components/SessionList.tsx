import { tituloOuPadrao } from "@/lib/titulo";
import { Carregando, Skeleton } from "./Skeleton";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Session } from "@contrato/types";
import { cn } from "@/lib/cn";
import { Avatar } from "./Avatar";
import { ContaDaSessao } from "./ContaDaSessao";
import { perfilDe, usePerfis } from "@/lib/perfis";
import { rotuloModeloEsforco } from "@/lib/modelos";
import { rotuloMovendo } from "@/lib/acoesSessao";
import { formatUsd } from "@/lib/format";
import { accountsInUse, custoTotal, executorasVivas, dicaSegundoPlano, esperandoSegundoPlano, acompanhando, filhasRodando, groupRoots, motivoParada, ROTULO_SEGUNDO_PLANO, rotuloAcompanhando, statusExibido, type SessionMap } from "@/lib/sessions";
import { gravarOrdem, lerOrdem, mover, moverPasso } from "@/lib/ordem";
import { OrquestradoraIcon } from "./OrquestradoraIcon";
import { seloOrquestrando } from "@/lib/orquestracaoAuto";
import { Badge, Button } from "./ui";
import { StatusDot } from "./StatusDot";
import { useListaAnimada } from "@/hooks/useListaAnimada";
import { useFlip } from "@/hooks/useFlip";
import { motivoSemConexao, useConexao } from "@/lib/conexao";
import { SessionMenu } from "./SessionMenu";
import { LinhaMemo } from "./LinhaMemo";
import { TituloEditavel } from "./TituloEditavel";

/** Tooltip do custo (plano 16, item G): a soma vem do daemon; aqui só se separa o que é próprio do que é das executoras. */
export function costTip(s: Session): string {
  const extra = custoTotal(s) - s.cost_usd;
  if (extra < 0.005) return `Gasto ${formatUsd(s.cost_usd)}`;
  return `própria ${formatUsd(s.cost_usd)} + executoras ${formatUsd(extra)}`;
}

const LS_CONTA = "podium.filtro.conta";

// Filtros lembrados só neste cliente (localStorage); o daemon não guarda preferência de tela.
function lembrado<T extends string>(chave: string, valido: (v: string) => boolean, padrao: T): T {
  try {
    const v = localStorage.getItem(chave);
    return v !== null && valido(v) ? (v as T) : padrao;
  } catch {
    return padrao;
  }
}

interface Props {
  map: SessionMap;
  selectedId: string | null;
  onSelect: (id: string) => void;
  /** Plano 14 (modo foco): Enter num cartão seleciona a sessão e leva o teclado ao terminal dela. */
  onFocarTerminal?: (id: string) => void;
  /** Marca/desmarca orquestradora (menu de contexto); sem a prop, a sessão não tem menu. */
  onSetOrchestrator?: (s: Session, on: boolean) => void;
  /** Plano 19: renomear (duplo clique no título ou menu), encerrar e copiar o id. Cada ação ausente some do menu. */
  onRename?: (s: Session, titulo: string) => void;
  onEnd?: (s: Session) => void;
  onCopyId?: (s: Session) => void;
  /** Plano 38: abrir o PR, abrir a pasta no editor (só no app) e mover de conta. */
  onAbrirPR?: (s: Session) => void;
  onAbrirEditor?: (s: Session) => void;
  onMover?: (s: Session) => void;
  /** Plano 43: marcar como não lida e o conjunto das paradas ainda não vistas (ponto no cartão). */
  onNaoLida?: (s: Session) => void;
  naoLidas?: ReadonlySet<string>;
  /** Plano 175: sessões que esperam o dono (ponto discreto no cartão). */
  esperando?: ReadonlySet<string>;
  /** Plano 41: fork da sessão (mesma pasta ou worktree novo). */
  onFork?: (s: Session, worktree: boolean) => void;
  /** Plano 13: nova sessão em branco na pasta (e com as escolhas) desta. */
  onNovaNestaPasta?: (s: Session) => void;
  /** Plano 47: "Nova sessão" mora aqui, acima dos filtros (saiu do cabeçalho). */
  onNova?: () => void;
  /** Plano 63: primeira carga das sessões em andamento — esqueleto em vez de "Nenhuma sessão aberta.". */
  carregando?: boolean;
}

/** Coluna esquerda: sessões raiz por área, com filtro de área e de conta. */
/** Campo compacto dos filtros: 40 px de altura, sem quebrar linha. */
const CAMPO = "h-10 truncate rounded-full bg-superficie-2 px-3 text-[13px] font-medium text-foreground";

export function SessionList({ map, selectedId, onSelect, onFocarTerminal, onSetOrchestrator, onRename, onEnd, onCopyId, onAbrirPR, onAbrirEditor, onMover, onNaoLida, onFork, onNovaNestaPasta, naoLidas, esperando, onNova, carregando = false }: Props) {
  const perfis = usePerfis();
  const temMenu = !!(onSetOrchestrator || onRename || onEnd || onCopyId || onAbrirPR || onAbrirEditor || onMover || onNaoLida || onFork || onNovaNestaPasta);
  const conexao = useConexao();
  const [editandoId, setEditandoId] = useState<string | null>(null);
  const editou = useRef<string | null>(null);
  const [menu, setMenu] = useState<{ id: string; x: number; y: number } | null>(null);
  const gatilho = useRef<HTMLElement | null>(null);
  const fechar = useCallback(() => {
    setMenu(null);
    gatilho.current?.focus(); // o foco volta à sessão que abriu o menu
  }, []);
  // Terminou a edição pelo teclado (nada mais tomou o foco): o foco volta ao cartão em vez de se perder.
  useEffect(() => {
    if (editandoId !== null) {
      editou.current = editandoId;
      return;
    }
    const id = editou.current;
    editou.current = null;
    if (id && document.activeElement === document.body) document.querySelector<HTMLElement>(`button[data-session-id="${id}"]`)?.focus();
  }, [editandoId]);
  const [filtroAberto, setFiltroAberto] = useState(false);
  const [conta, setConta] = useState<string>(() => lembrado(LS_CONTA, () => true, ""));
  const contas = useMemo(() => accountsInUse(map), [map]);
  // Ordem manual (plano 17): ids salvos só neste cliente; vazia = ordem padrão.
  const [ordem, setOrdem] = useState<string[]>(lerOrdem);
  const groups = useMemo(() => groupRoots(map, conta, ordem), [map, conta, ordem]);
  // Grupos sem filtro: base para reordenar sem perder a posição dos cartões ocultos pelo filtro.
  const todos = useMemo(() => groupRoots(map, "", ordem), [map, ordem]);
  // Animações (plano 25, item A): entrada, saída (fantasma inerte até o fim) e FLIP da reordenação.
  const planas = useMemo(() => groups.flatMap((g) => g.sessions.map((s) => ({ s, area: g.area, label: g.label }))), [groups]);
  const animadas = useListaAnimada(planas, (x) => x.s.id);
  const secoes = useMemo(() => {
    const out: { area: string; label: string; itens: typeof animadas }[] = [];
    for (const a of animadas) {
      let sec = out.find((x) => x.area === a.item.area);
      if (!sec) out.push((sec = { area: a.item.area, label: a.item.label, itens: [] }));
      sec.itens.push(a);
    }
    return out;
  }, [animadas]);
  const primeiroId = secoes[0]?.itens[0]?.item.s.id; // alvo do tour de primeiro uso (plano 74): o primeiro cartão da lista
  const rolagem = useRef<HTMLDivElement>(null);
  useFlip(rolagem, animadas.map((a) => a.item.s.id).join("|"));
  const [arrasto, setArrasto] = useState<{ id: string; area: string } | null>(null);
  const [alvo, setAlvo] = useState<{ id: string; depois: boolean } | null>(null);
  const [anuncio, setAnuncio] = useState("");
  const focarApos = useRef<string | null>(null);

  // Mover um nó do DOM pode tirar o foco dele: depois de reordenar pelo teclado o cartão recebe o foco de volta.
  useEffect(() => {
    const id = focarApos.current;
    if (id === null) return;
    focarApos.current = null;
    document.querySelector<HTMLElement>(`[data-session-id="${id}"]`)?.focus();
  }, [ordem]);

  /** Grava a nova ordem completa de um grupo; os demais grupos entram como estão (some quem não existe mais). */
  function aplicar(areaGrupo: string, nova: string[]) {
    const ids = todos.flatMap((g) => (g.area === areaGrupo ? nova : g.sessions.map((s) => s.id)));
    setOrdem(ids);
    gravarOrdem(ids);
  }
  function soltar(id: string, areaGrupo: string, alvoId: string, depois: boolean) {
    const g = groups.find((x) => x.area === areaGrupo);
    const completa = todos.find((x) => x.area === areaGrupo)?.sessions.map((s) => s.id) ?? [];
    if (!g) return;
    const nova = mover(completa, g.sessions.map((s) => s.id), id, alvoId, depois);
    if (nova === completa) return;
    aplicar(areaGrupo, nova);
    const n = nova.filter((x) => g.sessions.some((s) => s.id === x));
    setAnuncio(`Sessão movida para a posição ${n.indexOf(id) + 1} de ${n.length}`);
  }
  function moverTeclado(id: string, areaGrupo: string, delta: -1 | 1) {
    const g = groups.find((x) => x.area === areaGrupo);
    const completa = todos.find((x) => x.area === areaGrupo)?.sessions.map((s) => s.id) ?? [];
    if (!g) return;
    const vis = g.sessions.map((s) => s.id);
    const nova = moverPasso(completa, vis, id, delta);
    if (nova === completa) {
      setAnuncio(delta < 0 ? "Já é a primeira da lista" : "Já é a última da lista");
      return;
    }
    focarApos.current = id;
    aplicar(areaGrupo, nova);
    const n = nova.filter((x) => vis.includes(x));
    setAnuncio(`Posição ${n.indexOf(id) + 1} de ${n.length}`);
  }
  function restaurar() {
    setOrdem([]);
    gravarOrdem([]);
    setAnuncio("Ordem restaurada ao padrão");
  }
  function fimDoArrasto() {
    setArrasto(null);
    setAlvo(null);
  }
  // Linhas memoizadas (plano 247) chamam sempre a versão mais nova destas funções, não a do render em que nasceram.
  const acoes = useRef({ onSelect, onFocarTerminal, onRename, soltar, moverTeclado });
  acoes.current = { onSelect, onFocarTerminal, onRename, soltar, moverTeclado };

  useEffect(() => {
    try {
      localStorage.setItem(LS_CONTA, conta);
    } catch {
      /* sem armazenamento: o filtro só não é lembrado */
    }
  }, [conta]);

  const filtrado = conta !== "";
  function limpar() {
    setConta("");
  }

  return (
    <aside
      aria-label="Sessões"
      data-tour="lista-sessoes"
      className="flex max-h-[34vh] w-full flex-none flex-col bg-superficie-0 md:max-h-none md:w-[var(--col-esq,320px)]"
    >
      <div className="flex items-center justify-between gap-2 px-4 pb-1.5 pt-3 text-[14px] font-medium text-muted-foreground">
        <span>Sessões</span>
        {(contas.length > 0 || conta !== "") && (
          <button
            type="button"
            aria-label="Filtros da lista"
            aria-expanded={filtroAberto || filtrado}
            title="Filtrar sessões por conta"
            onClick={() => setFiltroAberto((v) => !v)}
            className={cn("ml-auto grid h-7 w-7 place-items-center rounded-full hover:bg-superficie-3 hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring", filtrado && "text-foreground")}
          >
            <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M3 5h18l-7 8v6l-4-2v-4Z" /></svg>
          </button>
        )}
        {ordem.length > 0 && (
          <button
            type="button"
            onClick={restaurar}
            title="Volta os cartões à ordem padrão (mais recente primeiro)"
            className="rounded-md px-1.5 py-0.5 text-[12px] font-normal text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
          >
            Restaurar ordem
          </button>
        )}
      </div>
      <div role="status" aria-live="polite" data-testid="anuncio-ordem" className="sr-only">
        {anuncio}
      </div>
      {onNova && (
        <div className="mx-3 mb-2 flex-none">
          <Button variant="primary" data-tour="nova-sessao" onClick={onNova} disabled={conexao.semConexao} title={motivoSemConexao(conexao)} className="min-h-[44px] w-full">
            Nova sessão
          </Button>
        </div>
      )}
      {/* Filtro de conta numa linha só (~40 px); o texto trunca, nunca quebra. Plano 70: sem filtro por área. */}
      {(contas.length > 0 || conta !== "") && (
      <div data-testid="filtros" className={cn("mx-3 mb-2 flex h-10 flex-none items-center gap-1.5", !filtroAberto && !filtrado && "sr-only focus-within:not-sr-only")}>
          <select
            aria-label="Filtrar por conta"
            value={conta}
            onChange={(e) => setConta(e.target.value)}
            className={cn(CAMPO, "min-w-0 flex-1", conta !== "" && "bg-superficie-3 ring-1 ring-ring")}
          >
            <option value="">Todas as contas</option>
            {(conta !== "" && !contas.includes(conta) ? [conta, ...contas] : contas).map((c) => (
              <option key={c} value={c}>
                {c}
              </option>
            ))}
          </select>
      </div>
      )}
      <div ref={rolagem} className="scroll min-h-0 flex-1 px-2 pb-3">
        {carregando && secoes.length === 0 ? (
          <Carregando ativo rotulo="Carregando sessões…" className="flex flex-col gap-1 pt-3">
            {[0, 1, 2, 3].map((i) => (
              <div key={i} className="flex items-start gap-2.5 rounded-2xl px-3 py-2.5">
                <Skeleton className="mt-1 h-2.5 w-2.5 flex-none rounded-full" />
                <div className="min-w-0 flex-1">
                  <Skeleton className="h-4 w-3/5" />
                  <Skeleton className="mt-2 h-3 w-4/5" />
                </div>
              </div>
            ))}
          </Carregando>
        ) : secoes.length === 0 ? (
          <div className="p-4 text-muted-foreground">
            <p>
              {filtrado
                ? `Nenhuma sessão · conta ${conta}.`
                : "Nenhuma sessão aberta."}
            </p>
            {!filtrado && (
              <p data-testid="lista-vazia-dica" className="mt-1 text-[13px]">
                Uma sessão é uma conversa com o agente (Claude ou Codex) numa pasta do seu computador. Use «Nova sessão» para começar.
              </p>
            )}
            {filtrado && (
              <Button variant="outline" onClick={limpar} className="mt-2 min-h-[44px]">
                Limpar filtros
              </Button>
            )}
          </div>
        ) : (
          secoes.map((g) => (
            <section key={g.area} aria-label={g.label}>
              {g.itens.map(({ item: { s }, estado: anim }) => {
                const on = s.id === selectedId;
                const editando = editandoId === s.id;
                const alvoAqui = arrasto !== null && arrasto.area === g.area && alvo?.id === s.id && arrasto.id !== s.id;
                // Plano 247: a linha só renderiza de novo quando algo que ela mostra muda; um evento de OUTRA sessão não a toca.
                const deps = [s, anim, on, editando, alvoAqui, g.area, s.id === primeiroId, !!esperando?.has(s.id), !!naoLidas?.has(s.id), perfis, temMenu, arrasto, menu?.id === s.id, !!onRename, !!onFocarTerminal, !!onSetOrchestrator];
                return (
                  <LinhaMemo key={s.id} deps={deps} render={() => {
                const rodando = filhasRodando(s);
                const estado = statusExibido(s);
                const cartao = "mb-0.5 flex w-full items-start gap-2.5 rounded-xl px-3 py-2.5 pr-12 text-left transition-[background-color,transform] [transition-duration:var(--dur-media)] ease-[var(--ease-podium)] motion-reduce:transition-none md:pr-10";
                const comSelos = Boolean(s.orchestrator || seloOrquestrando(s) || s.orphan);
                const custo = custoTotal(s);
                const valorCusto =
                  custo >= 0.005 ? (
                    <span data-testid="custo-cartao" aria-label={`Custo: ${formatUsd(custo)}`} className="ml-auto flex-none text-[12px] tabular-nums text-muted-foreground">
                      {formatUsd(custo)}
                    </span>
                  ) : null;
                const detalhe = "mt-0.5 flex min-w-0 items-center gap-x-2 text-[13px] text-muted-foreground";
                const corpo = (
                  <>
                    <span className="min-w-0 flex-1">
                      {/* Plano 172: UMA linha por item (título + ponto de status só quando importa). Plano 262: modelo · esforço, conta e custo (à direita) aparecem em TODAS as
                          linhas, selecionada ou não; os selos vão numa linha própria. */}
                      <span className="flex min-w-0 items-center gap-2">
                        {s.orchestrator && <OrquestradoraIcon decorativo className="h-3.5 w-3.5 flex-none text-muted-foreground" />}
                        <TituloEditavel
                          valor={s.title}
                          editando={editando}
                          onEditar={() => onRename && setEditandoId(s.id)}
                          onSalvar={(t) => {
                            setEditandoId(null);
                            acoes.current.onRename?.(s, t);
                          }}
                          onCancelar={() => setEditandoId(null)}
                          className="min-w-0 flex-1 truncate text-[15px] font-medium leading-snug"
                        />
                        {esperando?.has(s.id) && <span data-testid="ponto-espera" title="Espera você" aria-label="Espera você" className="h-2 w-2 flex-none rounded-full bg-muted-foreground" />}
                        {naoLidas?.has(s.id) && <span data-testid="ponto-nao-lida" title="Não lida" aria-label="Não lida" className="h-2 w-2 flex-none rounded-full bg-primary" />}
                        <StatusDot
                          status={estado}
                          withText={false}
                          semPonto={estado === "parada" || estado === "encerrada"}
                          rotulo={rotuloMovendo(s) || (esperandoSegundoPlano(s) ? ROTULO_SEGUNDO_PLANO : estado === "ativa" && rodando > 0 ? `ativa · ${rodando} rodando` : acompanhando(s) > 0 ? rotuloAcompanhando(acompanhando(s)) : undefined)}
                          motivo={estado === "parada" ? motivoParada(s) : undefined}
                          dica={dicaSegundoPlano(s, new Date())}
                        />
                      </span>
                      <span data-testid="linha-modelo-estado" className={detalhe}>
                        {rotuloModeloEsforco(s) && (
                          <span data-testid="modelo-cartao" title={`${s.model} · esforço ${s.effort}`} className="min-w-0 truncate">
                            {rotuloModeloEsforco(s)}
                          </span>
                        )}
                        {!s.account && <ContaDaSessao account="" testid="conta-cartao" className="flex-none text-[12px]" />}
                        {s.account && (
                          <span data-testid="avatar-cartao" className="inline-flex flex-none" title={perfilDe(perfis, s.account).nome || s.account}>
                            <Avatar perfil={perfilDe(perfis, s.account)} nome={s.account} tamanho={14} />
                          </span>
                        )}
                        {!comSelos && valorCusto}
                      </span>
                      {comSelos && (
                        <span className={cn(detalhe, "gap-1.5")}>
                          {s.orchestrator && (
                            <Badge data-testid="selo-papel" className="flex-none gap-1" title="Esta sessão divide o trabalho e abre outras sessões (as executoras, na coluna da direita).">
                              <OrquestradoraIcon decorativo className="h-3 w-3" />
                              Orquestradora
                            </Badge>
                          )}
                          {seloOrquestrando(s) && (
                            <Badge data-testid="selo-orquestrando" className="flex-none" title={`Auto: ${seloOrquestrando(s)}. A sessão virou orquestradora sozinha, sem você marcar.`}>
                              Auto<span className="sr-only">: virou orquestradora sozinha. {seloOrquestrando(s)}</span>
                            </Badge>
                          )}
                          {s.orphan && (
                            <Badge data-testid="selo-orfa" className="flex-none" title="Órfã: a orquestradora que abriu esta sessão foi encerrada; ela segue viva e trabalhando.">
                              Órfã<span className="sr-only">: a orquestradora que a abriu foi encerrada; a sessão segue viva.</span>
                            </Badge>
                          )}
                          {valorCusto}
                        </span>
                      )}
                    </span>
                  </>
                );
                return (
                  <div
                    key={s.id}
                    data-flip={s.id}
                    className={cn("group relative", anim === "entra" && "anim-entra", anim === "sai" && "anim-sai")}
                    {...(anim === "sai" ? { inert: true, "aria-hidden": true } : {})}
                  >
                    {alvoAqui && (
                      <span
                        aria-hidden
                        data-testid="linha-insercao"
                        className={cn("anim-fade pointer-events-none absolute inset-x-2 z-10 h-0.5 rounded-full bg-primary", alvo?.depois ? "-bottom-px" : "-top-px")}
                      />
                    )}
                    {editando ? (
                      <div data-session-id={s.id} data-tour={s.id === primeiroId ? "cartao-sessao" : undefined} className={cn(cartao, "bg-superficie-3 ring-1 ring-ring")}>
                        {corpo}
                      </div>
                    ) : (
                  <button
                    type="button"
                    data-session-id={s.id}
                    data-tour={s.id === primeiroId ? "cartao-sessao" : undefined}
                    aria-current={on ? "true" : undefined}
                    title={costTip(s)}
                    draggable
                    onDragStart={(e) => {
                      e.dataTransfer.effectAllowed = "move";
                      e.dataTransfer.setData("application/x-podium-sessao", s.id);
                      setArrasto({ id: s.id, area: g.area });
                    }}
                    onDragOver={(e) => {
                      // só reordena dentro do próprio grupo; em outro grupo o cursor mostra "não pode soltar"
                      if (!arrasto || arrasto.area !== g.area) return;
                      e.preventDefault();
                      e.dataTransfer.dropEffect = "move";
                      const r = e.currentTarget.getBoundingClientRect();
                      const depois = e.clientY > r.top + r.height / 2;
                      setAlvo((a) => (a?.id === s.id && a.depois === depois ? a : { id: s.id, depois }));
                    }}
                    onDrop={(e) => {
                      if (!arrasto || arrasto.area !== g.area) return;
                      e.preventDefault();
                      const r = e.currentTarget.getBoundingClientRect();
                      acoes.current.soltar(arrasto.id, g.area, s.id, e.clientY > r.top + r.height / 2);
                      fimDoArrasto();
                    }}
                    onDragEnd={fimDoArrasto} // soltar fora ou Esc: termina sem mudar nada
                    onClick={() => acoes.current.onSelect(s.id)}
                    onDoubleClick={(e) => {
                      // Duplo clique abre a sessão em tela inteira; no título ele renomeia (plano 19), então ali não conta.
                      if (!onFocarTerminal || editando || (e.target instanceof Element && e.target.closest("[data-titulo], input"))) return;
                      acoes.current.onSelect(s.id);
                      acoes.current.onFocarTerminal?.(s.id);
                    }}
                    onContextMenu={(e) => {
                      if (!temMenu) return;
                      e.preventDefault();
                      gatilho.current = e.currentTarget;
                      const r = e.currentTarget.getBoundingClientRect();
                      // pelo teclado o evento vem sem coordenadas: abre junto ao item
                      setMenu({ id: s.id, x: e.clientX || r.left + 24, y: e.clientY || r.bottom - 8 });
                    }}
                    onKeyDown={(e) => {
                      if (e.key === "Escape" && arrasto) {
                        fimDoArrasto();
                        return;
                      }
                      if (e.altKey && !e.metaKey && !e.ctrlKey && !e.shiftKey && (e.key === "ArrowUp" || e.key === "ArrowDown")) {
                        e.preventDefault();
                        acoes.current.moverTeclado(s.id, g.area, e.key === "ArrowUp" ? -1 : 1);
                        return;
                      }
                      if (onFocarTerminal && e.key === "Enter" && !e.metaKey && !e.ctrlKey && !e.altKey && !e.shiftKey) {
                        e.preventDefault(); // sem isto o Enter dispararia só o clique
                        acoes.current.onSelect(s.id);
                        acoes.current.onFocarTerminal?.(s.id);
                        return;
                      }
                      if (!temMenu || !(e.key === "ContextMenu" || (e.shiftKey && e.key === "F10"))) return;
                      e.preventDefault();
                      gatilho.current = e.currentTarget;
                      const r = e.currentTarget.getBoundingClientRect();
                      setMenu({ id: s.id, x: r.left + 24, y: r.bottom - 8 });
                    }}
                    className={cn(
                      cartao,
                      "cursor-grab active:cursor-grabbing",
                      on ? "bg-superficie-3 shadow-[inset_0_0_0_1px_hsl(var(--foreground)/0.1)]" : "hover:bg-superficie-3/70",
                      arrasto?.id === s.id && "scale-[1.02] opacity-50",
                    )}
                  >
                    {corpo}
                  </button>
                    )}
                    {temMenu && !editando && (
                      <button
                        type="button"
                        data-menu-gatilho
                        aria-label={`Ações de ${tituloOuPadrao(s.title)}`}
                        aria-haspopup="menu"
                        aria-expanded={menu?.id === s.id}
                        onClick={(e) => {
                          if (menu?.id === s.id) return fechar();
                          gatilho.current = e.currentTarget;
                          const r = e.currentTarget.getBoundingClientRect();
                          setMenu({ id: s.id, x: r.right - 264, y: r.bottom + 4 });
                        }}
                        className={cn(
                          "absolute right-1 top-1 grid h-11 w-11 place-items-center rounded-full text-[18px] leading-none text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:opacity-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:h-8 md:w-8",
                          !on && menu?.id !== s.id && "md:opacity-0 md:group-hover:opacity-100",
                        )}
                      >
                        <span aria-hidden="true">⋯</span>
                      </button>
                    )}
                  </div>
                );
                  }} />
                );
              })}
            </section>
          ))
        )}
      </div>
      {menu && map[menu.id] && temMenu && (
        <SessionMenu
          session={map[menu.id]}
          x={menu.x}
          y={menu.y}
          onClose={fechar}
          onChoose={onSetOrchestrator && ((on) => onSetOrchestrator(map[menu.id], on))}
          executorasVivas={executorasVivas(map, map[menu.id])}
          onRename={onRename && (() => setEditandoId(menu.id))}
          onEnd={onEnd && (() => onEnd(map[menu.id]))}
          onCopyId={onCopyId && (() => onCopyId(map[menu.id]))}
          onAbrirPR={onAbrirPR && (() => onAbrirPR(map[menu.id]))}
          onAbrirEditor={onAbrirEditor && (() => onAbrirEditor(map[menu.id]))}
          onMover={onMover && (() => onMover(map[menu.id]))}
          onNaoLida={onNaoLida && (() => onNaoLida(map[menu.id]))}
          onFork={onFork && ((wt) => onFork(map[menu.id], wt))}
          onNovaNestaPasta={onNovaNestaPasta && (() => onNovaNestaPasta(map[menu.id]))}
        />
      )}
    </aside>
  );
}
