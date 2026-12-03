import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import type { Decision, QueueItem } from "@contrato/types";
import type { FilaCarga } from "@/hooks/useQueue";
import { cn } from "@/lib/cn";
import {
  contaPorRisco,
  decidivel,
  decideLote,
  ehVirar,
  emLote,
  exigeConfirmacaoExtra,
  motivoTexto,
  RISCO,
  textoResumo,
  type FilaEstado,
  type ResumoLote,
} from "@/lib/queue";
import type { SessionMap } from "@/lib/sessions";
import { Modal } from "./Modal";
import { useListaAnimada } from "@/hooks/useListaAnimada";
import { Badge, Button } from "./ui";
import { CartaoVirarOrquestradora } from "./CartaoVirarOrquestradora";
import type { Api } from "@/lib/api";
import { PedidoDeCredencial } from "./chat/CartaoCredencial";
import { ehCredencial } from "@/lib/credencial";
import { motivoSemConexao, useConexao } from "@/lib/conexao";
import { Carregando, Skeleton } from "./Skeleton";

type DecideApi = { decideQueue(id: string, decision: Decision): Promise<QueueItem>; salvarCredencial?: Api["salvarCredencial"] };

interface Props {
  fila: FilaEstado;
  carga: FilaCarga;
  message: string;
  sessions: SessionMap;
  api: DecideApi;
  onDecided: (item: QueueItem) => void;
  onReload: () => void;
  onOpenSession: (id: string) => void;
}

const COR_RISCO = { baixo: "border-run/60 text-run", medio: "border-wait/60 text-wait-text", alto: "border-err/60 bg-err/10 text-err" } as const;

export function horaSP(iso: string): string {
  return new Intl.DateTimeFormat("pt-BR", { timeZone: "America/Sao_Paulo", hour: "2-digit", minute: "2-digit" }).format(new Date(iso));
}

export function RiscoBadge({ risk }: { risk: QueueItem["risk"] }) {
  const r = RISCO[risk];
  return (
    <Badge title={r.explicacao} className={cn("font-semibold", COR_RISCO[risk])}>
      <span aria-hidden="true">{r.icone}</span>
      {r.rotulo}
    </Badge>
  );
}

interface Pedido {
  ids: string[];
  decision: Decision;
}

export function QueueView({ fila, carga, message, sessions, api, onDecided, onReload, onOpenSession }: Props) {
  const conexao = useConexao();
  const [sel, setSel] = useState<Set<string>>(new Set());
  const [ocupados, setOcupados] = useState<Set<string>>(new Set());
  const [pedido, setPedido] = useState<Pedido | null>(null);
  const [ciente, setCiente] = useState(false);
  const [resumo, setResumo] = useState<{ texto: string; lote: ResumoLote } | null>(null);
  const lista = useRef<HTMLUListElement>(null);
  const animados = useListaAnimada(fila.pendentes, (i) => i.id); // item novo ganha destaque; decidido sai com colapso (plano 25, item E)
  const cancelarRef = useRef<HTMLButtonElement>(null);

  // Item que saiu da fila (decidido em outro lugar, expirou) some da seleção e do pedido em aberto.
  const vivos = useMemo(() => new Set(fila.pendentes.map((i) => i.id)), [fila.pendentes]);
  useEffect(() => {
    setSel((s) => (s.size && [...s].some((id) => !vivos.has(id)) ? new Set([...s].filter((id) => vivos.has(id))) : s));
  }, [vivos]);

  const porId = useMemo(() => new Map(fila.pendentes.map((i) => [i.id, i])), [fila.pendentes]);
  const decidiveis = fila.pendentes.filter(emLote);
  const itensDoPedido = pedido ? pedido.ids.map((id) => porId.get(id)).filter((i): i is QueueItem => !!i) : [];
  const precisaCiente = pedido ? exigeConfirmacaoExtra(itensDoPedido, pedido.decision) : false;

  const titulo = (it: QueueItem) => sessions[it.session_id]?.title ?? "Sessão desconhecida";

  async function executar(p: Pedido) {
    const ids = p.ids.filter((id) => vivos.has(id) && !ocupados.has(id)); // clique repetido não reenvia
    if (!ids.length) return;
    setOcupados((o) => new Set([...o, ...ids]));
    const lote = await decideLote(api, ids, p.decision);
    for (const r of lote.resultados) if (r.ok) onDecided(r.item);
    if (lote.jaDecididos || lote.falhas) onReload();
    setOcupados((o) => new Set([...o].filter((id) => !ids.includes(id))));
    setSel((s) => new Set([...s].filter((id) => !lote.resultados.some((r) => r.id === id && (r.ok || r.conflito)))));
    setResumo({ texto: textoResumo(lote, p.decision), lote });
    setPedido(null);
    setCiente(false);
  }

  function pedir(ids: string[], decision: Decision) {
    const itens = ids.map((id) => porId.get(id)).filter((i): i is QueueItem => !!i && decidivel(i));
    if (!itens.length) return;
    setResumo(null);
    const p = { ids: itens.map((i) => i.id), decision };
    // Um pedido só e sem risco alto: direto. Lote ou risco alto: resumo e confirmação antes.
    if (p.ids.length === 1 && !exigeConfirmacaoExtra(itens, decision)) void executar(p);
    else {
      setCiente(false);
      setPedido(p);
    }
  }

  function alterna(id: string) {
    setSel((s) => {
      const n = new Set(s);
      if (!n.delete(id)) n.add(id);
      return n;
    });
  }

  function tecla(e: KeyboardEvent<HTMLLIElement>, it: QueueItem) {
    if (e.target !== e.currentTarget) return; // teclas dentro de botão/caixa de seleção seguem o comportamento normal
    const itens = [...(lista.current?.querySelectorAll<HTMLLIElement>(":scope > li:not([inert])") ?? [])];
    const i = itens.indexOf(e.currentTarget);
    if (e.key === "ArrowDown") itens[Math.min(i + 1, itens.length - 1)]?.focus();
    else if (e.key === "ArrowUp") itens[Math.max(i - 1, 0)]?.focus();
    else if (e.key === " " && emLote(it)) alterna(it.id);
    else if (e.key === "a" && emLote(it)) pedir([it.id], "aprovar"); // "virar orquestradora" só pelos botões do cartão
    else if (e.key === "n" && emLote(it)) pedir([it.id], "negar");
    else return;
    e.preventDefault();
  }

  const selecionadosDecidiveis = [...sel].filter((id) => porId.has(id));
  const todosMarcados = decidiveis.length > 0 && selecionadosDecidiveis.length === decidiveis.length;

  return (
    <section aria-label="Fila Precisa de você" className="flex min-h-0 flex-1 flex-col gap-3 overflow-hidden">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="text-[15px] font-semibold">Precisa de você</h2>
        <Badge data-testid="fila-contador">{fila.pendentes.length} esperando</Badge>
        <span className="flex-1" />
        {decidiveis.length > 0 && (
          <>
            <label className="flex items-center gap-1.5 text-[12px]">
              <input
                type="checkbox"
                checked={todosMarcados}
                onChange={() => setSel(todosMarcados ? new Set() : new Set(decidiveis.map((i) => i.id)))}
              />
              Selecionar todos
            </label>
            <Button disabled={!selecionadosDecidiveis.length} onClick={() => pedir(selecionadosDecidiveis, "negar")}>
              Negar selecionados ({selecionadosDecidiveis.length})
            </Button>
            <Button variant="primary" disabled={!selecionadosDecidiveis.length || conexao.semConexao} title={motivoSemConexao(conexao)} onClick={() => pedir(selecionadosDecidiveis, "aprovar")}>
              Aprovar selecionados ({selecionadosDecidiveis.length})
            </Button>
          </>
        )}
      </div>

      {resumo && (
        <div
          role="status"
          data-testid="fila-resumo"
          className={cn("rounded-2xl border px-4 py-2 text-[13px]", resumo.lote.falhas ? "border-err/50 bg-err/10 text-err" : "border-border bg-muted")}
        >
          {resumo.texto}
          {resumo.lote.resultados
            .filter((r) => !r.ok && !r.conflito)
            .map((r) => (
              <div key={r.id} className="text-[12px]">
                {porId.get(r.id) ? titulo(porId.get(r.id)!) : "Pedido"}: {r.ok ? "" : r.mensagem}
              </div>
            ))}
        </div>
      )}

      <Carregando ativo={carga === "carregando"} rotulo="Carregando a fila…" className="flex flex-col gap-2">
        {[0, 1, 2].map((i) => (
          <div key={i} className="rounded-2xl border border-border bg-card p-3">
            <Skeleton className="h-4 w-1/2" />
            <Skeleton className="mt-2 h-3 w-3/4" />
            <div className="mt-3 flex gap-2">
              <Skeleton className="h-8 w-24 rounded-full" />
              <Skeleton className="h-8 w-24 rounded-full" />
            </div>
          </div>
        ))}
      </Carregando>
      {carga === "erro" && (
        <div role="alert" className="flex items-center gap-3 rounded-2xl border border-err/50 bg-err/10 px-4 py-3 text-err">
          <span className="flex-1">{message || "Não consegui carregar a fila."}</span>
          <Button onClick={onReload}>Tentar de novo</Button>
        </div>
      )}
      {carga === "ok" && fila.pendentes.length === 0 && (
        <p data-testid="fila-vazia" className="rounded-2xl border border-dashed border-border p-6 text-center text-muted-foreground">
          Nada esperando você. Quando uma sessão pedir permissão, o pedido aparece aqui.
        </p>
      )}

      <ul ref={lista} className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto" aria-label="Pedidos pendentes">
        {animados.map(({ item: it, estado }) => {
          const ocupado = ocupados.has(it.id);
          return (
            <li
              key={it.id}
              tabIndex={estado === "sai" ? undefined : 0}
              {...(estado === "sai" ? { inert: true, "aria-hidden": true } : {})}
              onKeyDown={(e) => tecla(e, it)}
              aria-label={`${titulo(it)}: ${it.kind === "pergunta" ? "pergunta" : ehVirar(it) ? "pedido para virar orquestradora" : ehCredencial(it) ? "pedido de credencial" : RISCO[it.risk].rotulo}`}
              className={cn("relative flex flex-col gap-2 rounded-2xl border border-border bg-card p-3 focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary", estado === "entra" && "anim-destaque-item", estado === "sai" && "anim-sai")}
            >
              <div className="flex flex-wrap items-center gap-2">
                {emLote(it) && (
                  <input
                    type="checkbox"
                    aria-label={`Selecionar pedido de ${titulo(it)}`}
                    checked={sel.has(it.id)}
                    onChange={() => alterna(it.id)}
                  />
                )}
                <span className="font-medium">{titulo(it)}</span>
                {it.kind === "pergunta" ? <Badge>Pergunta</Badge> : ehVirar(it) ? <Badge>Pedido para virar orquestradora</Badge> : ehCredencial(it) ? <Badge>Pedido de credencial</Badge> : <RiscoBadge risk={it.risk} />}
                {it.kind === "pedido_orquestradora" && <Badge>Pedido da orquestradora</Badge>}
                <span className="flex-1" />
                {it.expires_at && !ehVirar(it) && <span className="text-[11px] text-muted-foreground">expira às {horaSP(it.expires_at)} e então é negado</span>}
              </div>
              {ehVirar(it) ? (
                <CartaoVirarOrquestradora item={it} sessao={titulo(it)} ocupado={ocupado} venceAs={it.expires_at ? horaSP(it.expires_at) : undefined} onDecidir={(d) => pedir([it.id], d)} />
              ) : ehCredencial(it) ? (
                // o formulário seguro, nunca o JSON do pedido em <pre>; "a"/"n" e o lote não valem aqui (emLote exclui)
                <PedidoDeCredencial item={it} salvar={api.salvarCredencial ? (req) => api.salvarCredencial!(req) : undefined} recusar={(id) => api.decideQueue(id, "negar")} onDecidido={onDecided} />
              ) : (
                <>
                {/* texto puro dentro de <pre>: o React escapa, nada vira HTML nem comando */}
                <pre aria-label="Comando exato" className="overflow-x-auto whitespace-pre-wrap break-all rounded-xl bg-muted px-3 py-2 font-mono text-[12px]">
                  {it.command}
                </pre>
                {it.preview && (
                  <pre aria-label="Prévia do efeito" className="overflow-x-auto whitespace-pre-wrap break-all rounded-xl border border-border px-3 py-2 font-mono text-[11px] text-muted-foreground">
                    {it.preview}
                  </pre>
                )}
                <div className="flex items-center gap-2">
                  {it.kind === "pergunta" ? (
                    <>
                      <span className="text-[12px] text-muted-foreground">{sessions[it.session_id]?.mode === "chat" ? "Responda na conversa da sessão: as opções estão lá." : "Abra a sessão para responder."}</span>
                      <Button onClick={() => onOpenSession(it.session_id)}>{sessions[it.session_id]?.mode === "chat" ? "Abrir conversa" : "Abrir sessão"}</Button>
                    </>
                  ) : (
                    <>
                      <Button variant="primary" disabled={ocupado || conexao.semConexao} title={motivoSemConexao(conexao)} onClick={() => pedir([it.id], "aprovar")}>
                        Aprovar
                      </Button>
                      <Button disabled={ocupado || conexao.semConexao} title={motivoSemConexao(conexao)} onClick={() => pedir([it.id], "negar")}>
                        Negar
                      </Button>
                      {it.kind === "plano" && sessions[it.session_id]?.mode === "chat" && <Button onClick={() => onOpenSession(it.session_id)}>Abrir conversa para ajustar</Button>}
                      <span className="text-[11px] text-muted-foreground">Teclas: a aprova, n nega, espaço seleciona</span>
                    </>
                  )}
                </div>
                </>
              )}
            </li>
          );
        })}
      </ul>

      {fila.fechados.length > 0 && (
        <div aria-label="Fechados sem você" role="region" className="rounded-2xl border border-border bg-muted px-4 py-2 text-[12px]">
          <div className="font-medium">Fechados sem a sua decisão</div>
          <ul>
            {fila.fechados.map((f) => (
              <li key={f.id}>
                {titulo(f)}: {motivoTexto(f.reason, f.kind)} ({f.status})
              </li>
            ))}
          </ul>
        </div>
      )}

      {pedido && (
        <Modal
          tamanho="md"
          nome={pedido.decision === "aprovar" ? "Confirmar aprovação" : "Confirmar negação"}
          icone={precisaCiente ? "perigo" : "info"}
          destrutivo={precisaCiente}
          titulo={`${pedido.decision === "aprovar" ? "Aprovar" : "Negar"} ${itensDoPedido.length} pedido${itensDoPedido.length === 1 ? "" : "s"}?`}
          onClose={() => setPedido(null)}
          primeiroAlvo={cancelarRef}
          esquerda={
            <Button ref={cancelarRef} variant="ghost" onClick={() => setPedido(null)}>
              Cancelar
            </Button>
          }
          direita={
            <Button
              variant={precisaCiente ? "danger" : "primary"}
              disabled={(precisaCiente && !ciente) || itensDoPedido.length === 0}
              onClick={() => void executar(pedido)}
            >
              {pedido.decision === "aprovar" ? "Confirmar aprovação" : "Confirmar negação"}
            </Button>
          }
        >
          <p data-testid="resumo-riscos" className="mb-2 text-muted-foreground">
            {(["alto", "medio", "baixo"] as const)
              .map((r) => [r, contaPorRisco(itensDoPedido)[r]] as const)
              .filter(([, n]) => n > 0)
              .map(([r, n]) => `${n} de ${RISCO[r].rotulo.toLowerCase()}`)
              .join(" · ")}
          </p>
          <ul className="text-[12px]">
            {itensDoPedido.map((it) => (
              <li key={it.id} className="border-b border-border py-1.5">
                <div className="flex items-center gap-2">
                  <RiscoBadge risk={it.risk} />
                  <span className="text-muted-foreground">{titulo(it)}</span>
                </div>
                <code className="break-all">{it.command}</code>
              </li>
            ))}
          </ul>
          {precisaCiente && (
            <label className="mt-3 flex items-start gap-2 rounded-xl border border-err/50 bg-err/10 p-3 text-err">
              <input type="checkbox" checked={ciente} onChange={(e) => setCiente(e.target.checked)} />
              <span>
                Entendo que {contaPorRisco(itensDoPedido).alto === 1 ? "1 pedido é de risco alto" : `${contaPorRisco(itensDoPedido).alto} pedidos são de risco alto`} e
                que pode ser difícil de desfazer.
              </span>
            </label>
          )}
        </Modal>
      )}
    </section>
  );
}
