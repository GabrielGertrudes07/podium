import { useCallback, useEffect, useRef, useState } from "react";
import type { TimelineItem } from "@contrato/types";
import type { Api } from "@/lib/api";
import { custoDaLinha, dataHoraSP, estadoRotulo, juntaPagina } from "@/lib/historico";
import { formatUsd } from "@/lib/format";
import { cn } from "@/lib/cn";
import { Badge, Button } from "./ui";

interface Props {
  api: Pick<Api, "getTimeline">;
  /** Orquestradora cuja linha do tempo é mostrada. */
  sessionId: string;
  /** Muda quando o conjunto ou o estado das executoras muda; a linha é refeita do zero. */
  versao: string;
}

const PAGINA = 50;

/** Glifo por estado: o estado vai em texto E em forma, nunca só em cor. */
const GLIFO: Record<string, string> = { criada: "＋", renovada: "↻", ativa: "▶", parada: "⏸", pendente: "…", erro: "!", encerrada: "■" };

const COR: Record<string, string> = { erro: "border-err text-err", ativa: "border-run text-run", encerrada: "text-muted-foreground" };

export function Timeline({ api, sessionId, versao }: Props) {
  const [itens, setItens] = useState<TimelineItem[]>([]);
  const [carga, setCarga] = useState<"carregando" | "ok" | "erro">("carregando");
  const [msg, setMsg] = useState("");
  const [proximo, setProximo] = useState<string | null>(null);
  const [maisCarregando, setMaisCarregando] = useState(false);
  const [erroMais, setErroMais] = useState("");
  const geracao = useRef(0);
  const apiRef = useRef(api);
  apiRef.current = api;

  const carregar = useCallback(async () => {
    const g = ++geracao.current;
    setCarga((c) => (c === "ok" ? c : "carregando")); // recarga por mudança de estado não pisca a lista
    setMaisCarregando(false);
    setErroMais("");
    try {
      const r = await apiRef.current.getTimeline(sessionId, { limit: PAGINA });
      if (g !== geracao.current) return;
      setItens(r.items);
      setProximo(r.next_cursor);
      setCarga("ok");
    } catch (e) {
      if (g !== geracao.current) return;
      setMsg((e as Error).message || "Não consegui carregar a linha do tempo.");
      setCarga("erro");
    }
  }, [sessionId]);

  useEffect(() => {
    void carregar();
    return () => {
      geracao.current++;
    };
  }, [carregar, versao]);

  async function mais() {
    if (!proximo || maisCarregando) return;
    const g = geracao.current;
    setMaisCarregando(true);
    setErroMais("");
    try {
      const r = await apiRef.current.getTimeline(sessionId, { limit: PAGINA, cursor: proximo });
      if (g !== geracao.current) return;
      setItens((atual) => juntaPagina(atual, r.items, (i) => i.id));
      setProximo(r.next_cursor);
    } catch (e) {
      if (g !== geracao.current) return;
      setErroMais((e as Error).message || "Não consegui carregar mais.");
    } finally {
      if (g === geracao.current) setMaisCarregando(false);
    }
  }

  return (
    <section aria-label="Linha do tempo" className="scroll min-h-0 flex-1 overflow-y-auto p-4">
      <div className="mb-3 flex items-center gap-2">
        <h3 className="text-[14px] font-semibold">Linha do tempo</h3>
        {carga === "ok" && itens.length > 0 && <Badge title="Maior custo acumulado na linha">custo acumulado {formatUsd(custoDaLinha(itens))}</Badge>}
      </div>
      {carga === "carregando" && (
        <p role="status" className="text-muted-foreground">
          Carregando a linha do tempo…
        </p>
      )}
      {carga === "erro" && (
        <p role="alert" className="flex items-center gap-3 rounded-2xl border border-err/50 bg-err/10 px-4 py-2 text-err">
          <span className="min-w-0 flex-1">{msg}</span>
          <Button variant="ghost" onClick={() => void carregar()} className="min-h-[44px]">
            Tentar de novo
          </Button>
        </p>
      )}
      {carga === "ok" && itens.length === 0 && <p className="text-muted-foreground">Nada aconteceu ainda. As executoras e as mudanças de estado aparecem aqui.</p>}
      {carga === "ok" && itens.length > 0 && (
        <ol className="flex flex-col gap-1.5">
          {itens.map((i) => (
            <li key={i.id} data-testid="item-linha" className="flex items-start gap-3 rounded-2xl border border-border px-3 py-2">
              <span className="w-[84px] flex-none text-[12px] tabular-nums text-muted-foreground">{dataHoraSP(i.at)}</span>
              <span className={cn("inline-flex flex-none items-center gap-1 rounded-full border border-border px-2 text-[11px] font-medium", COR[i.state])}>
                <span aria-hidden="true">{GLIFO[i.state] ?? "•"}</span>
                {estadoRotulo(i.state)}
              </span>
              <span className="min-w-0 flex-1">
                <span className="block break-words">{i.label}</span>
                <span className="block truncate text-[12px] text-muted-foreground">{i.session_title}</span>
              </span>
              <span className="flex-none text-[12px] tabular-nums text-muted-foreground">{formatUsd(i.cost_usd)}</span>
            </li>
          ))}
        </ol>
      )}
      {carga === "ok" && proximo !== null && (
        <div className="flex flex-col items-center gap-1 py-3">
          <Button onClick={() => void mais()} disabled={maisCarregando} className="min-h-[44px]">
            {maisCarregando ? "Carregando…" : "Carregar mais"}
          </Button>
          {erroMais && (
            <p role="alert" className="text-[12px] text-err">
              {erroMais}
            </p>
          )}
        </div>
      )}
    </section>
  );
}
