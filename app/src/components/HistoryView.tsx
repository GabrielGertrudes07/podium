import { useEffect, useState } from "react";
import type { HistoryItem, Session } from "@contrato/types";
import type { Api, ApiError, DaemonConfig } from "@/lib/api";
import { useHistorico } from "@/hooks/useHistorico";
import { dataHoraSP } from "@/lib/historico";
import { rotuloModelo } from "@/lib/modelos";
import { formatTokens, formatUsd } from "@/lib/format";
import { AgentIcon } from "./AgentIcon";
import { Badge, Button } from "./ui";
import { WorktreesEncerrados } from "./WorktreesEncerrados";
import { Carregando, Skeleton } from "./Skeleton";

interface Props {
  api: Pick<Api, "listHistory" | "resumeSession">;
  /** Texto inicial da busca (vindo da paleta ⌘K). */
  buscaInicial?: string;
  /** Atraso do filtro ao digitar; os testes passam 0. */
  debounceMs?: number;
  onRenovar: (item: HistoryItem) => void;
  onReaberto: (s: Session) => void;
  /** Plano 63 (E): com a conexão, o fim da página mostra, discreto, os worktrees pendentes (com alteração real) de sessões encerradas. */
  cfg?: DaemonConfig;
  onWorktreeRemoved?: () => void;
}

function useAtrasado(v: string, ms: number): string {
  const [x, setX] = useState(v);
  useEffect(() => {
    if (ms <= 0) {
      setX(v);
      return;
    }
    const t = setTimeout(() => setX(v), ms);
    return () => clearTimeout(t);
  }, [v, ms]);
  return x;
}

export function HistoryView({ api, buscaInicial = "", debounceMs = 250, onRenovar, onReaberto, cfg, onWorktreeRemoved }: Props) {
  const [texto, setTexto] = useState(buscaInicial);
  useEffect(() => setTexto(buscaInicial), [buscaInicial]);
  const q = useAtrasado(texto, debounceMs);
  const h = useHistorico(api, q);
  const buscando = q.trim() !== "";

  return (
    <section aria-label="Histórico" className="flex min-h-0 flex-1 flex-col gap-3">
      <div className="flex items-center gap-3">
        <h2 className="text-[15px] font-semibold">Histórico</h2>
        <input
          type="search"
          value={texto}
          onChange={(e) => setTexto(e.target.value)}
          aria-label="Buscar no histórico"
          placeholder="Buscar por título, primeiro pedido ou resumo"
          maxLength={200}
          className="h-9 min-w-0 flex-1 rounded-full border border-border bg-muted px-4 text-foreground placeholder:text-muted-foreground"
        />
      </div>

      <p data-testid="historico-dica" className="text-[12px] text-muted-foreground">
        Sessões já encerradas. «Reabrir completo» continua a mesma conversa de onde parou; «Renovar» abre uma sessão nova com um resumo desta, para você começar leve.
      </p>
      <div className="scroll min-h-0 flex-1 overflow-y-auto" aria-busy={h.carga === "carregando"}>
        <Carregando ativo={h.carga === "carregando"} rotulo="Carregando o histórico…" className="flex flex-col gap-2">
          {[0, 1, 2, 3, 4].map((i) => (
            <div key={i} className="rounded-2xl bg-superficie-2 p-3">
              <Skeleton className="h-4 w-2/5" />
              <Skeleton className="mt-2 h-3 w-4/5" />
            </div>
          ))}
        </Carregando>
        {h.carga === "erro" && (
          <div role="alert" className="flex items-center gap-3 rounded-2xl border border-err/50 bg-err/10 px-4 py-2 text-err">
            <span className="min-w-0 flex-1">{h.mensagem}</span>
            <Button variant="ghost" onClick={() => void h.recarregar()} className="min-h-[44px]">
              Tentar de novo
            </Button>
          </div>
        )}
        {h.carga === "ok" && h.itens.length === 0 && (
          <p className="p-2 text-muted-foreground">
            {buscando ? `Nada no histórico para “${q.trim()}”.` : "Nenhuma sessão encerrada ainda. Quando você encerrar uma, ela aparece aqui."}
          </p>
        )}
        {h.carga === "ok" && h.itens.length > 0 && (
          <ul className="flex flex-col gap-2">
            {h.itens.map((it) => (
              <Cartao key={it.session_id} api={api} item={it} onRenovar={onRenovar} onReaberto={onReaberto} />
            ))}
          </ul>
        )}
        {h.carga === "ok" && h.temMais && (
          <div className="flex flex-col items-center gap-1 py-3">
            <Button onClick={() => void h.mais()} disabled={h.maisCarregando} className="min-h-[44px]">
              {h.maisCarregando ? "Carregando…" : "Carregar mais"}
            </Button>
            {h.erroMais && (
              <p role="alert" className="text-[12px] text-err">
                {h.erroMais}
              </p>
            )}
          </div>
        )}
        {cfg && <WorktreesEncerrados cfg={cfg} assinatura={h.itens.map((i) => i.session_id).join("|")} onChanged={onWorktreeRemoved ?? (() => {})} />}
      </div>
    </section>
  );
}

function Cartao({ api, item, onRenovar, onReaberto }: { api: Props["api"]; item: HistoryItem; onRenovar: Props["onRenovar"]; onReaberto: Props["onReaberto"] }) {
  const [reabrindo, setReabrindo] = useState(false);
  const [erro, setErro] = useState("");

  async function reabrir() {
    setReabrindo(true);
    setErro("");
    try {
      onReaberto(await api.resumeSession(item.session_id));
    } catch (e) {
      const err = e as ApiError;
      setErro(err.status === 429 ? `${err.message} Escolha outra conta pelo Renovar ou espere a cota renovar.` : err.message || "Não consegui reabrir a sessão.");
    } finally {
      setReabrindo(false);
    }
  }

  return (
    <li data-testid="cartao-historico" className="rounded-2xl bg-superficie-2 p-3.5">
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <span className="truncate font-semibold">{item.title}</span>
            {item.orchestrator && <Badge>Orquestradora</Badge>}
          </div>
          <div className="flex flex-wrap items-center gap-x-1.5 text-[12px] text-muted-foreground">
            <AgentIcon agent={item.agent} />
            <span>
              {rotuloModelo(item.model)} · conta {item.account}
            </span>
            <span aria-hidden="true">·</span>
            <span>encerrada {dataHoraSP(item.ended_at)}</span>
            <span aria-hidden="true">·</span>
            <span className="tabular-nums">{formatUsd(item.cost_usd)}</span>
            <span aria-hidden="true">·</span>
            <span className="tabular-nums">{formatTokens(item.context_tokens)} tokens</span>
          </div>
        </div>
        <div className="flex flex-none gap-2">
          <Button onClick={() => void reabrir()} disabled={reabrindo} className="min-h-[44px]" aria-label={`Reabrir completo: ${item.title}`}>
            {reabrindo ? "Reabrindo…" : "Reabrir completo"}
          </Button>
          <Button variant="primary" onClick={() => onRenovar(item)} className="min-h-[44px]" aria-label={`Renovar: ${item.title}`}>
            Renovar
          </Button>
        </div>
      </div>
      {item.summary ? (
        <p className="mt-2 whitespace-pre-wrap text-[13px] text-foreground/90">{item.summary}</p>
      ) : (
        <p className="mt-2 text-[13px] italic text-muted-foreground">Sem resumo ainda. Ele é gerado quando você usa Renovar.</p>
      )}
      {erro && (
        <p role="alert" className="mt-2 text-[12px] text-err">
          {erro}
        </p>
      )}
    </li>
  );
}
