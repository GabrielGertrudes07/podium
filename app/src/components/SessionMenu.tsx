import { tituloOuPadrao } from "@/lib/titulo";
import { useEffect, useRef } from "react";
import { useSaida } from "@/hooks/useSaida";
import type { Session } from "@contrato/types";
import { cn } from "@/lib/cn";
import { detalhesDaSessao } from "@/lib/detalhes";

interface Props {
  session: Session;
  x: number;
  y: number;
  /** Marcar (true) ou desmarcar (false) a orquestradora. */
  onChoose?: (on: boolean) => void;
  /** Plano 71: executoras vivas da orquestradora. Com 1 ou mais, "Voltar a normal" fica desabilitado, com a explicação visível. */
  executorasVivas?: number;
  onRename?: () => void;
  /** "Encerrar" (vai ao Histórico). */
  onEnd?: () => void;
  /** "Retomar", só para sessão encerrada. */
  onResume?: () => void;
  onCopyId?: () => void;
  /** Plano 65: copiar o caminho da pasta (item da seção Detalhes). */
  onCopyPasta?: () => void;
  /** Plano 38: abrir o PR no navegador (só aparece com PR), abrir a pasta no editor (só no app) e mover de conta. */
  onAbrirPR?: () => void;
  onAbrirEditor?: () => void;
  /** Plano 269: abrir o diff da sessão (saiu da faixa de git). */
  onVerDiff?: () => void;
  onMover?: () => void;
  /** Plano 43: marcar como não lida (só sessão parada). */
  onNaoLida?: () => void;
  /** Plano 41: duplicar a conversa numa sessão nova (só Claude): na mesma pasta (f) ou num worktree novo (F). */
  onFork?: (worktree: boolean) => void;
  /** Plano 13: nova sessão em branco na mesma pasta, com as mesmas escolhas desta. */
  onNovaNestaPasta?: () => void;
  /** Plano 281: abre o Renovar (nova sessão com resumo); saiu do aviso de cache frio. */
  onNovaComResumo?: () => void;
  /** Plano 268: terminal da sessão de chat (a aba Terminal saiu do cabeçalho). */
  onAbrirTerminal?: () => void;
  /** Plano 268: "Meus pedidos" (o chip do cabeçalho saiu); só na orquestradora. */
  onPedidos?: () => void;
  onClose: () => void;
}

/** Menu de ações de uma sessão (botão ⋯, botão direito, tecla de menu ou Shift+F10). Só mostra o que o pai sabe fazer. */
export function SessionMenu({ session, x, y, onChoose, executorasVivas = 0, onRename, onEnd, onResume, onCopyId, onCopyPasta, onAbrirPR, onAbrirEditor, onVerDiff, onMover, onNaoLida, onFork, onNovaNestaPasta, onNovaComResumo, onAbrirTerminal, onPedidos, onClose }: Props) {
  const menu = useRef<HTMLDivElement>(null);
  const { saindo, fechar: sair } = useSaida(onClose); // dispensa (Esc, Tab, clique fora) sai animada; escolher um item fecha direto
  const encerrada = session.status === "encerrada";
  const on = !session.orchestrator;
  const podeOrquestrar = !!onChoose && !encerrada && (!session.parent_id || session.orphan);

  useEffect(() => {
    menu.current?.querySelector<HTMLElement>('[role="menuitem"]')?.focus();
    const fora = (e: Event) => {
      // o botão que abriu o menu cuida do próprio clique (fecha, se já estava aberto)
      if (e.target instanceof Element && e.target.closest("[data-menu-gatilho][aria-expanded=true]")) return;
      if (!(e.target instanceof Node) || !menu.current?.contains(e.target)) sair();
    };
    document.addEventListener("mousedown", fora);
    window.addEventListener("blur", onClose);
    window.addEventListener("resize", onClose);
    return () => {
      document.removeEventListener("mousedown", fora);
      window.removeEventListener("blur", onClose);
      window.removeEventListener("resize", onClose);
    };
  }, [onClose, sair]);

  /** Ação primeiro, depois fecha: quem abriu o menu recupera o foco e a ação pode tomá-lo em seguida (campo, diálogo). */
  const rodar = (acao: () => void) => () => {
    acao();
    onClose();
  };

  // Cada item pertence a um grupo; entre grupos vai um separador: editar | conversa e fork | conta e editor | copiar | perigo.
  const itens: Item[] = [];
  if (onRename) itens.push({ chave: "renomear", grupo: 0, icone: "renomear", rotulo: "Renomear", acao: rodar(onRename) });
  if (onResume && encerrada) itens.push({ chave: "retomar", grupo: 0, icone: "retomar", rotulo: "Retomar", acao: rodar(onResume) });
  if (podeOrquestrar) {
    const travada = !on && executorasVivas > 0;
    itens.push({
      desabilitado: travada ? textoVoltarBloqueado(executorasVivas) : undefined,
      chave: "orquestradora",
      grupo: 1,
      icone: "orquestradora",
      rotulo: on ? "Tornar orquestradora" : "Voltar a normal",
      acao: travada ? () => {} : rodar(() => onChoose?.(on)),
    });
  }
  if (onFork && session.agent === "claude") {
    itens.push({ chave: "fork", grupo: 1, icone: "fork", rotulo: "Fork (duplicar a conversa)", atalho: "F", acao: rodar(() => onFork(false)) });
    itens.push({ chave: "fork-worktree", grupo: 1, icone: "worktree", rotulo: "Fork em worktree", atalho: "⇧F", acao: rodar(() => onFork(true)) });
  }
  if (onNovaNestaPasta && session.folder) itens.push({ chave: "nova-pasta", grupo: 1, icone: "nova", rotulo: "Nova sessão nesta pasta", acao: rodar(onNovaNestaPasta) });
  if (onNovaComResumo && !encerrada) itens.push({ chave: "nova-resumo", grupo: 1, icone: "nova", rotulo: "Nova sessão com resumo", acao: rodar(onNovaComResumo) });
  if (onNaoLida && session.status === "parada" && session.stopped_reason !== "background") itens.push({ chave: "nao-lida", grupo: 1, icone: "naoLida", rotulo: "Marcar como não lida", atalho: "M", acao: rodar(onNaoLida) });
  if (onAbrirTerminal) itens.push({ chave: "terminal", grupo: 2, icone: "editor", rotulo: "Abrir terminal", acao: rodar(onAbrirTerminal) });
  if (onPedidos) itens.push({ chave: "pedidos", grupo: 2, icone: "editor", rotulo: "Meus pedidos", acao: rodar(onPedidos) });
  if (onAbrirPR && session.git?.pr) itens.push({ chave: "pr", grupo: 2, icone: "pr", rotulo: `Abrir PR #${session.git.pr.number}`, atalho: "P", acao: rodar(onAbrirPR) });
  if (onVerDiff && !encerrada && session.folder) itens.push({ chave: "diff", grupo: 2, icone: "editor", rotulo: "Ver diff", acao: rodar(onVerDiff) });
  if (onAbrirEditor) itens.push({ chave: "editor", grupo: 2, icone: "editor", rotulo: "Abrir no editor", atalho: "E", acao: rodar(onAbrirEditor) });
  if (onMover) itens.push({ chave: "mover", grupo: 2, icone: "conta", rotulo: "Mover para outra conta…", atalho: "@", acao: rodar(onMover) });
  if (onCopyId) itens.push({ chave: "id", grupo: 3, icone: "copiar", rotulo: "Copiar id", acao: rodar(onCopyId) });
  if (onCopyPasta && session.folder) itens.push({ chave: "copiar-pasta", grupo: 3, icone: "copiar", rotulo: "Copiar pasta", acao: rodar(onCopyPasta) });
  if (onEnd && !encerrada) itens.push({ chave: "encerrar", grupo: 4, icone: "encerrar", rotulo: "Encerrar", perigo: true, acao: rodar(onEnd) });
  const grupos = new Set(itens.map((i) => i.grupo)).size;
  const detalhes = detalhesDaSessao(session);
  const altura = itens.length * ALTURA_ITEM + itens.filter((i) => i.desabilitado).length * 44 + Math.max(0, grupos - 1) * 9 + 12 + (detalhes.length ? 24 + detalhes.length * 34 : 0);

  function andar(e: React.KeyboardEvent) {
    const alvos = [...(menu.current?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? [])];
    const i = alvos.indexOf(document.activeElement as HTMLElement);
    const ir = (n: number) => {
      e.preventDefault();
      alvos[(n + alvos.length) % alvos.length]?.focus();
    };
    if (e.key === "ArrowDown") ir(i + 1);
    else if (e.key === "ArrowUp") ir(i < 0 ? -1 : i - 1);
    else if (e.key === "Home") ir(0);
    else if (e.key === "End") ir(-1);
    else if (e.key === "Escape" || e.key === "Tab") {
      e.preventDefault();
      sair();
    }
  }

  return (
    <div
      ref={menu}
      role="menu"
      aria-label={`Ações de ${tituloOuPadrao(session.title)}`}
      style={{ left: Math.max(8, Math.min(x, window.innerWidth - LARGURA - 16)), top: Math.max(8, Math.min(y, window.innerHeight - altura - 16)), maxHeight: window.innerHeight - 16 }}
      className={cn("fixed z-50 w-[240px] max-w-[calc(100vw-1rem)] overflow-y-auto rounded-xl border border-border bg-card p-1 text-[13px] shadow-lg", saindo ? "anim-pop-sai" : "anim-pop")}
      onKeyDown={andar}
    >
      {itens.map((it, i) => (
        <div key={it.chave}>
          {i > 0 && itens[i - 1].grupo !== it.grupo && <div role="separator" className="mx-1 my-1 h-px bg-border" />}
          <button
            type="button"
            role="menuitem"
            onClick={it.desabilitado ? undefined : it.acao}
            aria-disabled={it.desabilitado ? true : undefined}
            aria-describedby={it.desabilitado ? `menu-motivo-${it.chave}` : undefined}
            className={cn(
              "flex min-h-8 w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left font-medium hover:bg-muted focus-visible:bg-muted focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-primary/40",
              it.perigo && "text-err",
              it.desabilitado && "cursor-not-allowed opacity-60 hover:bg-transparent",
            )}
          >
            <IconeMenu nome={it.icone} />
            <span className="min-w-0 flex-1 truncate">{it.rotulo}</span>
            {it.atalho && <kbd aria-hidden="true" className="flex-none rounded border border-border/70 px-1 text-[10px] font-normal leading-4 text-muted-foreground">{it.atalho}</kbd>}
          </button>
          {it.desabilitado && (
            <p id={`menu-motivo-${it.chave}`} className="mx-2 mb-1 text-[11px] font-normal leading-snug text-muted-foreground">
              {it.desabilitado}
            </p>
          )}
        </div>
      ))}
      {detalhes.length > 0 && (
        <>
          <section aria-label="Detalhes" data-testid="menu-detalhes" className="mx-1 mt-1 border-t border-border px-1 pb-1 pt-1.5 text-[11px]">
            <h3 className="mb-0.5 font-semibold uppercase tracking-wide text-muted-foreground">Detalhes</h3>
            <dl className="m-0">
              {detalhes.map((d) => (
                <div key={d.chave} data-detalhe={d.chave} className="flex gap-2 py-px">
                  <dt className="w-10 flex-none text-muted-foreground">{d.rotulo}</dt>
                  <dd title={d.valor} className="m-0 min-w-0 flex-1 truncate text-foreground">{d.valor}</dd>
                </div>
              ))}
            </dl>
          </section>
        </>
      )}
    </div>
  );
}

const LARGURA = 240;
const ALTURA_ITEM = 32;

interface Item {
  chave: string;
  grupo: number;
  icone: NomeIcone;
  rotulo: string;
  atalho?: string;
  acao: () => void;
  perigo?: boolean;
  /** Plano 71: item sem ação (aria-disabled) com este texto visível sob o rótulo. */
  desabilitado?: string;
}

/** Plano 71: por que "Voltar a normal" não vale com executoras vivas. */
export function textoVoltarBloqueado(n: number): string {
  return n === 1 ? "Encerre ou conclua a 1 executora viva antes de voltar a normal." : `Encerre ou conclua as ${n} executoras vivas antes de voltar a normal.`;
}

type NomeIcone = keyof typeof CAMINHOS;

/** Caminhos SVG (estilo Lucide, traço 2, os mesmos do cabeçalho do plano 46; sem dependência). */
const CAMINHOS = {
  renomear: (
    <>
      <path d="M12 20h9" />
      <path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z" />
    </>
  ),
  nova: <path d="M12 5v14M5 12h14" />,
  retomar: <path d="M6 4v16l14-8z" />,
  orquestradora: (
    <>
      <circle cx="12" cy="5" r="2.5" />
      <circle cx="5" cy="19" r="2.5" />
      <circle cx="19" cy="19" r="2.5" />
      <path d="M12 7.5V13M12 13l-5.5 3.7M12 13l5.5 3.7" />
    </>
  ),
  fork: (
    <>
      <circle cx="6" cy="5" r="2.5" />
      <circle cx="18" cy="5" r="2.5" />
      <circle cx="12" cy="19" r="2.5" />
      <path d="M6 7.5v1.5a3 3 0 0 0 3 3h6a3 3 0 0 0 3-3V7.5M12 12v4.5" />
    </>
  ),
  worktree: (
    <>
      <path d="M6 3v12" />
      <circle cx="6" cy="18" r="2.5" />
      <circle cx="18" cy="6" r="2.5" />
      <path d="M18 8.5a9 9 0 0 1-9 9" />
    </>
  ),
  naoLida: (
    <>
      <path d="M3 8l9 6 9-6" />
      <rect x="3" y="5" width="18" height="14" rx="2" />
    </>
  ),
  pr: (
    <>
      <circle cx="6" cy="6" r="2.5" />
      <circle cx="6" cy="18" r="2.5" />
      <circle cx="18" cy="18" r="2.5" />
      <path d="M6 8.5v7M18 15.5V10a3 3 0 0 0-3-3h-3m0 0 2.5-2.5M12 7l2.5 2.5" />
    </>
  ),
  editor: (
    <>
      <path d="m16 18 6-6-6-6" />
      <path d="m8 6-6 6 6 6" />
    </>
  ),
  conta: (
    <>
      <path d="M7 10h14l-4-4" />
      <path d="M17 14H3l4 4" />
    </>
  ),
  copiar: (
    <>
      <rect x="9" y="9" width="12" height="12" rx="2" />
      <path d="M5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1" />
    </>
  ),
  encerrar: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M9 9h6v6H9z" />
    </>
  ),
} as const;

function IconeMenu({ nome }: { nome: NomeIcone }) {
  return (
    <svg data-icone={nome} viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="flex-none">
      {CAMINHOS[nome]}
    </svg>
  );
}
