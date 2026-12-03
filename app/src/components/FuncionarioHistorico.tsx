import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import type { Funcionario, FuncionarioExecEstado, FuncionarioExecucao } from "@contrato/types";
import { ApiError } from "@/lib/api";
import { cn } from "@/lib/cn";
import { formatUsd } from "@/lib/format";
import { quandoSP, ROTULO_EXEC, tomExec } from "@/lib/funcionarios";
import { Badge, Button, EstadoVazio } from "./ui";
import { Markdown } from "./chat/Markdown";
import { LinhaDoTempo } from "./agentes/LinhaDoTempo";
import { ComparacaoEntregas } from "./agentes/ComparacaoEntregas";
import type { FuncionariosApi } from "./FuncionarioDetalhe";
import { duracaoExec, ROTULO_GATILHO } from "./funcionarios/detalhe";

const COR = { ok: "border-run/60 text-run", neutro: "", aviso: "border-wait/60 text-wait-text", erro: "border-err/60 text-err" } as const;

/** Histórico paginado (a API pagina por `antes`; o filtro por estado é sobre o que já foi carregado) e a entrega da execução escolhida. */
export function FuncionarioHistorico({
  f,
  api,
  tick,
  celular,
  onOpenSession,
  onPrimeiraPagina,
  acaoVazio,
}: {
  f: Funcionario;
  api: FuncionariosApi;
  tick: number;
  celular?: boolean;
  onOpenSession?: (id: string) => void;
  /** A primeira página a cada carga (o topo do detalhe usa a mais nova sem buscar de novo); `null` quando a carga falha. */
  onPrimeiraPagina?: (execucoes: FuncionarioExecucao[] | null) => void;
  /** Ação do estado vazio ("Executar agora" ou "Testar"). */
  acaoVazio?: ReactNode;
}) {
  const [itens, setItens] = useState<FuncionarioExecucao[]>([]);
  const [proximo, setProximo] = useState<string | undefined>();
  const [carga, setCarga] = useState<"carregando" | "ok" | "erro">("carregando");
  const [filtro, setFiltro] = useState<FuncionarioExecEstado | "">("");
  const [aberta, setAberta] = useState<string | null>(null);
  const avisar = useRef(onPrimeiraPagina);
  avisar.current = onPrimeiraPagina;

  const carregar = useCallback(async () => {
    try {
      const r = await api.execucoesFuncionario(f.id);
      setItens(r.execucoes);
      setProximo(r.proximo_antes);
      setCarga("ok");
      avisar.current?.(r.execucoes);
    } catch {
      setCarga("erro");
      avisar.current?.(null);
    }
  }, [api, f.id]);
  useEffect(() => {
    void carregar();
  }, [carregar, tick]);

  async function maisAntigas() {
    if (!proximo) return;
    try {
      const r = await api.execucoesFuncionario(f.id, proximo);
      setItens((x) => [...x, ...r.execucoes]);
      setProximo(r.proximo_antes);
    } catch {
      setCarga("erro");
    }
  }

  const estados = [...new Set(itens.map((i) => i.estado))];
  const visiveis = filtro ? itens.filter((i) => i.estado === filtro) : itens;
  return (
    <section aria-label="Histórico" className="flex flex-col gap-2 rounded-2xl border border-border bg-card p-3">
      <header className="flex flex-wrap items-center gap-2">
        <h3 className="font-semibold">Histórico</h3>
        <span className="flex-1" />
        <label className="flex items-center gap-1.5 text-[12px] text-muted-foreground">
          Estado
          <select className="rounded-lg border border-border bg-background px-2 py-1 text-[12px]" value={filtro} onChange={(e) => setFiltro(e.target.value as FuncionarioExecEstado | "")}>
            <option value="">todos</option>
            {estados.map((e) => (
              <option key={e} value={e}>{ROTULO_EXEC[e]}</option>
            ))}
          </select>
        </label>
      </header>
      {carga === "carregando" && <p className="text-muted-foreground">Carregando o histórico…</p>}
      {carga === "erro" && (
        <p role="alert" className="text-err">Não consegui carregar o histórico. <Button onClick={() => void carregar()}>Tentar de novo</Button></p>
      )}
      {carga === "ok" && itens.length === 0 && (
        <EstadoVazio acao={acaoVazio || undefined} className="bg-transparent p-4">
          {f.estado === "rascunho" ? "Ainda não rodou. Teste para ver o que ele entrega antes de ativar." : f.agenda_cron && f.estado === "ativo" ? "Ainda não rodou. Ele roda sozinho na agenda, ou execute agora para ver o resultado." : "Ainda não rodou."}
        </EstadoVazio>
      )}
      {carga === "ok" && itens.length > 0 && visiveis.length === 0 && <p className="text-[13px] text-muted-foreground">Nenhuma execução com esse estado nas já carregadas.</p>}
      <ul className="flex flex-col gap-1.5">
        {visiveis.map((e, i) => (
          <li key={e.id}>
            <button
              type="button"
              onClick={() => setAberta(aberta === e.id ? null : e.id)}
              aria-expanded={aberta === e.id}
              className={cn("flex min-h-[36px] w-full flex-wrap items-center gap-2 rounded-lg border border-border/60 px-2 py-1 text-left text-[13px] hover:bg-muted/50", celular && "min-h-[44px]")}
            >
              <span className="tabular-nums">{quandoSP(e.iniciou_em ?? e.agendada_para)}</span>
              <Badge className={COR[tomExec(e.estado)]}>{ROTULO_EXEC[e.estado]}</Badge>
              <span data-testid="exec-meta" className="text-muted-foreground">{[ROTULO_GATILHO[e.gatilho] ?? e.gatilho, duracaoExec(e)].filter(Boolean).join(" · ")}</span>
              {tomExec(e.estado) === "erro" && e.motivo && <span className="min-w-0 flex-1 truncate text-[12px] text-err" title={e.motivo}>{e.motivo}</span>}
              <span className="flex-1" />
              {e.custo_usd > 0 && <span className="tabular-nums text-run">{formatUsd(e.custo_usd)}</span>}
              <span aria-hidden="true" className="text-muted-foreground">{aberta === e.id ? "▾" : "▸"}</span>
            </button>
            {aberta === e.id && <Entrega e={e} anterior={visiveis.slice(i + 1).find((x) => x.estado === "entregue")} api={api} celular={celular} onOpenSession={onOpenSession} />}
          </li>
        ))}
      </ul>
      {proximo && <Button onClick={() => void maisAntigas()} className="self-start">Carregar mais antigas</Button>}
    </section>
  );
}

function Entrega({ e, anterior, api, celular, onOpenSession }: { e: FuncionarioExecucao; anterior?: FuncionarioExecucao; api: FuncionariosApi; celular?: boolean; onOpenSession?: (id: string) => void }) {
  const [texto, setTexto] = useState<string | null>(null);
  const [erro, setErro] = useState("");
  const [antes, setAntes] = useState<string | null>(null);
  const [aviso, setAviso] = useState("");
  useEffect(() => {
    let vivo = true;
    api.execucaoFuncionario(e.id).then((r) => vivo && setTexto(r.entrega ?? "")).catch(() => vivo && setErro("Não consegui carregar a entrega."));
    return () => {
      vivo = false;
    };
  }, [api, e.id]);

  async function comparar() {
    if (!anterior) return;
    try {
      setAntes((await api.execucaoFuncionario(anterior.id)).entrega ?? "");
    } catch {
      setAviso("Não consegui carregar a entrega anterior.");
    }
  }
  async function conversar() {
    setAviso("");
    try {
      const r = await api.conversarFuncionario(e.id);
      onOpenSession?.(r.session_id);
    } catch (x) {
      setAviso(x instanceof ApiError && x.status === 501 ? "A conversa chega em breve." : (x as Error).message || "Não consegui abrir a conversa.");
    }
  }
  return (
    <div className="mt-1 flex flex-col gap-2 rounded-lg bg-muted/30 p-2">
      {e.motivo && <p className="text-[12px] text-muted-foreground">{e.motivo}</p>}
      {e.alertas && <p className="text-[12px] text-wait-text">{e.alertas}</p>}
      {erro && <p role="alert" className="text-err">{erro}</p>}
      {texto === null && !erro && <p className="text-muted-foreground">Carregando a entrega…</p>}
      {texto !== null && antes !== null && <ComparacaoEntregas e={e} texto={texto} anterior={anterior} antes={antes} />}
      {texto !== null && antes === null && (
        <div aria-label="Entrega">{texto ? <Markdown texto={texto} /> : <p className="text-[13px] text-muted-foreground">Esta execução não entregou texto.</p>}</div>
      )}
      <details className="text-[12px]">
        <summary className="cursor-pointer text-muted-foreground">Passos da execução</summary>
        <div className="mt-1"><LinhaDoTempo e={e} api={api} /></div>
      </details>
      <div className="flex flex-wrap items-center gap-2">
        {texto && anterior && antes === null && <Button onClick={() => void comparar()}>Comparar com a anterior</Button>}
        {antes !== null && <Button onClick={() => setAntes(null)}>Fechar comparação</Button>}
        {!celular && e.estado === "entregue" && <Button onClick={() => void conversar()}>Conversar</Button>}
        {aviso && <span role="status" className="text-[12px] text-muted-foreground">{aviso}</span>}
      </div>
    </div>
  );
}
