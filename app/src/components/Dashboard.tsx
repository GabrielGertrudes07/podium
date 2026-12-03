import { useEffect, useRef, useState, type ReactNode } from "react";
import type { Account, CostAlert, CostSummary } from "@contrato/types";
import { cn } from "@/lib/cn";
import { saveDays, type DayOption } from "@/lib/budget";
import type { CostStore } from "@/lib/costStore";
import { corDaConta, nomeDaConta, opcoesDeConta, ordemDeContas, readConta, saveConta } from "@/lib/contaCusto";
import type { SessionMap } from "@/lib/sessions";
import { useSummary, useToday } from "@/hooks/useCost";
import { Button, CabecalhoSecao } from "./ui";
import { CostRows } from "./CostRows";
import { CustoPorConta } from "./CustoPorConta";
import { CotaPorConta } from "./CotaPorConta";
import { Carregando, Skeleton, useAtraso } from "./Skeleton";
import { Spinner } from "./Spinner";
import { FiltroPeriodo } from "./dashboard/FiltroPeriodo";
import { GraficoGasto, type SerieDoDia } from "./dashboard/GraficoGasto";
import { GraficoTokens } from "./dashboard/GraficoTokens";
import { Kpis } from "./dashboard/Kpis";
import { Segmentado } from "./dashboard/Segmentado";
import { diasTexto, periodoFrase, readUnidade, saveUnidade, UNIDADES, type Unidade } from "./dashboard/rotulos";

const ALERTA_TITULO: Record<string, string> = {
  dia_acima_do_teto: "Dia acima do teto",
  sessao_cara: "Sessão cara",
  contexto_alto: "Contexto alto",
  modelo_sem_preco: "Modelo sem preço",
};

function Card({ title, acao, children, className }: { title: string; acao?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section aria-label={title} className={cn("min-w-0 rounded-2xl bg-superficie-2 p-4", className)}>
      <CabecalhoSecao acao={acao} className="flex-wrap">
        {title}
      </CabecalhoSecao>
      {children}
    </section>
  );
}

export function Dashboard({
  store,
  map,
  days,
  onDays,
  cap,
  onCap,
  onOpenSession,
  contas = [],
}: {
  store: CostStore;
  map: SessionMap;
  days: DayOption;
  onDays: (d: DayOption) => void;
  cap: number | null;
  onCap: (text: string) => void;
  onOpenSession: (id: string) => void;
  /** Contas com a cota real (5 h e 7 d), para o card "Cota por conta". Opcional. */
  contas?: Account[];
}) {
  const [conta, setConta] = useState<string>(() => readConta());
  const [unidade, setUnidade] = useState<Unidade>(() => readUnidade());
  const entry = useSummary(store, days, conta);
  const liveToday = useToday(store);
  // Ao trocar de conta (mesmo período) mantém o resumo anterior esmaecido até o novo chegar, sem piscar a tela.
  const anterior = useRef<{ days: number; data: CostSummary } | null>(null);
  if (entry.data) anterior.current = { days, data: entry.data };
  const trocando = !entry.data && anterior.current?.days === days;
  const mostrarTrocando = useAtraso(trocando);
  const s = entry.data ?? (trocando ? anterior.current?.data : undefined);
  const opcoes = opcoesDeConta(contas, s?.by_account);
  const ordem = ordemDeContas(s);
  const nomeConta = nomeDaConta(conta, contas);

  function escolherConta(id: string) {
    saveConta(id);
    setConta(id);
  }
  function escolherUnidade(u: Unidade) {
    saveUnidade(u);
    setUnidade(u);
  }

  const pick = (d: DayOption) => {
    saveDays(d);
    onDays(d);
  };

  // A conta salva pode ter sumido (conta removida e sem uso): volta para "Todas" em vez de um filtro que ninguém vê.
  useEffect(() => {
    if (conta && s && !opcoes.some((o) => o.id === conta)) escolherConta("");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [conta, s]);

  // Filtrado, "Hoje" vem do resumo da conta (o gasto ao vivo é o de todas); o teto diário é global e não se aplica.
  const hoje = conta ? (s?.totals.today_usd ?? 0) : (liveToday ?? s?.totals.today_usd ?? 0);
  const semDados = !!s && s.by_session.length === 0 && s.by_day.every((d) => d.cost_usd === 0) && s.totals.tokens_today === 0;
  const canOpen = (id: string) => id in map;
  // Todas as contas: barras empilhadas por conta; com uma conta só, barras simples.
  const series: SerieDoDia[] | undefined =
    !conta && ordem.length > 0 ? ordem.map((k) => ({ key: k, nome: nomeDaConta(k, contas), cor: corDaConta(k, ordem) })) : undefined;
  const sufixoConta = conta ? ` · ${nomeConta}` : "";
  // Um dia só não tem forma de "por dia" (era uma barra do tamanho do cartão): o cartão vira o uso de hoje por hora.
  // O daemon não separa o gasto em US$ por hora, então esse cartão é em tokens.
  // `days` (não o tamanho de by_day): o daemon preenche todos os dias da janela e a série de tokens só é por hora com 1 dia.
  const umDia = days === 1;
  const emUsd = !umDia && unidade === "usd";
  const tituloTempo = umDia ? `Uso de hoje, hora a hora${sufixoConta}` : `${emUsd ? "Gasto" : "Tokens"} por dia · ${diasTexto(s?.by_day.length ?? days)}${sufixoConta}`;

  return (
    <div className="scroll min-h-0 min-w-0 flex-1 overflow-y-auto overflow-x-hidden" aria-label="Dashboard de custo" data-testid="dashboard">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 pb-4">
        <h1 className="m-0 text-[15px] font-semibold">Custo</h1>
        <FiltroPeriodo days={days} onPick={pick} />
        <span className="flex-1" />
        <div className="flex items-center gap-2 text-[12px]">
          <label htmlFor="conta" className="text-muted-foreground">
            Conta
          </label>
          <select
            id="conta"
            value={conta}
            onChange={(e) => escolherConta(e.target.value)}
            className="max-w-[12rem] rounded-full border border-border bg-background px-3 py-1"
          >
            {opcoes.map((o) => (
              <option key={o.id} value={o.id}>
                {o.nome}
              </option>
            ))}
          </select>
        </div>
      </div>

      <Carregando ativo={!s && entry.loading} rotulo="Carregando custo…" className="flex flex-col gap-3 pb-3" spinner>
        <EsqueletoDashboard />
      </Carregando>
      {s?.importing && (
        <p role="status" className="mb-3 rounded-2xl bg-muted px-4 py-2 text-muted-foreground">
          Importando o histórico de uso… os números podem estar incompletos e atualizam sozinhos.
        </p>
      )}
      {entry.error && (
        <div role="alert" className="mb-3 flex items-center gap-3 rounded-2xl border border-err/50 bg-err/10 px-4 py-2 text-err">
          <span className="flex-1">
            {s ? "Mostrando dados antigos. " : ""}
            {entry.error.status === 401 ? "Token recusado pelo daemon. Confira o token nas configurações." : entry.error.message}
          </span>
          <Button onClick={() => void store.loadSummary(days, true, conta)}>Tentar de novo</Button>
        </div>
      )}

      {s && (
        <div className={cn("flex flex-col gap-3 pb-3", trocando && "opacity-60")} aria-busy={trocando || undefined}>
          {trocando && (
            <p role="status" className="flex h-5 items-center gap-2 text-[12px] text-muted-foreground">
              {mostrarTrocando && (
                <>
                  <Spinner />
                  Carregando {conta ? `a conta ${nomeConta}` : "todas as contas"}…
                </>
              )}
            </p>
          )}
          {semDados && !trocando && (
            <p role="status" className="rounded-2xl bg-muted px-4 py-2 text-muted-foreground">
              {conta
                ? `A conta ${nomeConta} não teve uso ${periodoFrase(days)}. Escolha outra conta ou outro período.`
                : "Ainda não há gasto registrado. O coletor lê as transcrições a cada minuto; os números aparecem assim que houver uso."}
            </p>
          )}
          <Kpis s={s} hoje={hoje} cap={cap} onCap={onCap} nomeConta={conta ? nomeConta : null} />

          <Card
            title={tituloTempo}
            acao={umDia ? undefined : <Segmentado rotulo="Mostrar o gráfico em" opcoes={UNIDADES} valor={unidade} onChange={escolherUnidade} />}
          >
            {emUsd ? (
              <GraficoGasto days={s.by_day} series={series} />
            ) : (
              <GraficoTokens serie={s.tokens_series} contas={contas} carregando={trocando && mostrarTrocando} />
            )}
            {umDia && <p className="m-0 mt-2 text-[12px] text-muted-foreground">Em tokens: o gasto em US$ ainda não vem separado por hora. Para ver o gasto por dia, escolha 7 dias ou mais.</p>}
          </Card>

          <Card title="Por conta">
            <CustoPorConta rows={s.by_account ?? []} contas={contas} escolhida={conta} onEscolher={escolherConta} />
          </Card>

          <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
            <Card title="Por modelo">
              <CostRows rows={s.by_model} empty="Nenhum modelo usado no período." />
            </Card>
            <Card title={`Sessões mais caras${s.by_session.length > 10 ? ` · 10 de ${s.by_session.length}` : ""}`}>
              <CostRows
                rows={s.by_session.slice(0, 10)}
                empty="Nenhuma sessão com gasto no período."
                onOpen={onOpenSession}
                canOpen={canOpen}
                contaDe={(r) => (r.account ? nomeDaConta(r.account, contas) : null)}
              />
            </Card>
          </div>

          <Card title="Cota por conta">
            <CotaPorConta contas={contas} />
          </Card>

          <Card title="Alertas de desperdício">
            <Alerts alerts={s.alerts} canOpen={canOpen} onOpen={onOpenSession} />
          </Card>
        </div>
      )}
    </div>
  );
}

function Alerts({ alerts, canOpen, onOpen }: { alerts: CostAlert[]; canOpen: (id: string) => boolean; onOpen: (id: string) => void }) {
  if (alerts.length === 0) return <p className="text-muted-foreground">Nada a avisar.</p>;
  return (
    <ul className="m-0 list-none p-0">
      {alerts.map((a, i) => (
        <li
          key={`${a.kind}-${a.session_id ?? i}-${i}`}
          className="mb-1.5 flex items-start gap-2 rounded-2xl bg-muted px-3 py-2"
          data-testid="alert"
        >
          <svg aria-hidden="true" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" className="mt-[3px] shrink-0 text-aviso-texto">
            <path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0Z" />
            <path d="M12 9v4M12 17h.01" />
          </svg>
          <span className="min-w-0 flex-1">
            <span className="font-medium">{ALERTA_TITULO[a.kind] ?? a.kind}. </span>
            {a.message}
          </span>
          {a.session_id && canOpen(a.session_id) && (
            <Button variant="outline" onClick={() => onOpen(a.session_id!)}>
              Abrir sessão
            </Button>
          )}
        </li>
      ))}
    </ul>
  );
}

/** Formato final do Dashboard: 4 números, gráfico, Por modelo e Sessões mais caras. */
function EsqueletoDashboard() {
  return (
    <>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4">
        {[0, 1, 2, 3].map((i) => (
          <div key={i} className="rounded-2xl bg-superficie-2 p-4">
            <Skeleton className="h-3 w-20" />
            <Skeleton className="mt-3 h-7 w-28" />
            <Skeleton className="mt-2 h-3 w-36" />
          </div>
        ))}
      </div>
      <div className="rounded-2xl bg-superficie-2 p-4">
        <Skeleton className="h-3 w-32" />
        <Skeleton className="mt-3 h-40 w-full" />
      </div>
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        {[0, 1].map((i) => (
          <div key={i} className="rounded-2xl bg-superficie-2 p-4">
            <Skeleton className="h-3 w-28" />
            {[0, 1, 2, 3].map((j) => (
              <Skeleton key={j} className="mt-3 h-4 w-full" />
            ))}
          </div>
        ))}
      </div>
    </>
  );
}
