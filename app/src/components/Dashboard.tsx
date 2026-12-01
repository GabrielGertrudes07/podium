import { useEffect, useRef, useState, type ReactNode } from "react";
import type { Account, CostAlert, CostSummary } from "@contrato/types";
import { cn } from "@/lib/cn";
import { budgetLevel, budgetPct, DAY_OPTIONS, diasDoMes, parseCap, parseDias, rotuloDias, saveDays, type DayOption } from "@/lib/budget";
import type { CostStore } from "@/lib/costStore";
import { corDaConta, nomeDaConta, opcoesDeConta, ordemDeContas, readConta, saveConta } from "@/lib/contaCusto";
import { formatPct, formatTokens, formatUsd } from "@/lib/format";
import type { SessionMap } from "@/lib/sessions";
import { useSummary, useToday } from "@/hooks/useCost";
import { Button } from "./ui";
import { CostRows } from "./CostRows";
import { DayChart, type SerieDoDia } from "./DayChart";
import { CustoPorConta } from "./CustoPorConta";
import { CotaPorConta } from "./CotaPorConta";
import { TokensChart } from "./TokensChart";
import { Carregando, Skeleton, useAtraso } from "./Skeleton";
import { Spinner } from "./Spinner";

const ALERTA_TITULO: Record<string, string> = {
  dia_acima_do_teto: "Dia acima do teto",
  sessao_cara: "Sessão cara",
  contexto_alto: "Contexto alto",
  modelo_sem_preco: "Modelo sem preço",
};

function Card({ title, children, className }: { title: string; children: ReactNode; className?: string }) {
  return (
    <section aria-label={title} className={cn("rounded-[28px] border border-border bg-card p-4", className)}>
      <h2 className="m-0 mb-2 text-[11px] font-medium uppercase tracking-wider text-muted-foreground">{title}</h2>
      {children}
    </section>
  );
}

/** `fundo` é o dado de segundo plano (ex.: tokens): vai por último na linha, mais apagado; o foco do cartão é o valor em US$ (plano 79, P6). */
function Stat({ label, value, sub, fundo }: { label: string; value: string; sub?: string; fundo?: string }) {
  return (
    <div className="rounded-[28px] border border-border bg-card p-4" role="group" aria-label={label}>
      <div className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">{label}</div>
      <div className="mt-1 text-2xl font-semibold tabular-nums text-run">{value}</div>
      {(sub || fundo) && (
        <div className="mt-0.5 text-[12px] text-muted-foreground">
          {sub}
          {sub && fundo ? " · " : ""}
          {fundo && <span data-testid="stat-fundo" className="text-[11px] text-muted-foreground/75">{fundo}</span>}
        </div>
      )}
    </div>
  );
}

const NIVEL_TEXTO = {
  sem_teto: "sem teto configurado",
  ok: "dentro do teto",
  atencao: "perto do teto",
  estourado: "teto ultrapassado",
} as const;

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
  const entry = useSummary(store, days, conta);
  const liveToday = useToday(store);
  // Ao trocar de conta (mesmo período) mantém o resumo anterior esmaecido até o novo chegar, sem piscar a tela.
  const anterior = useRef<{ days: number; data: CostSummary } | null>(null);
  if (entry.data) anterior.current = { days, data: entry.data };
  const trocando = !entry.data && anterior.current?.days === days;
  const mostrarTrocando = useAtraso(trocando);
  const [capText, setCapText] = useState(cap === null ? "" : String(cap).replace(".", ","));
  const [capErro, setCapErro] = useState(false);
  const s = entry.data ?? (trocando ? anterior.current?.data : undefined);
  const opcoes = opcoesDeConta(contas, s?.by_account);
  const ordem = ordemDeContas(s);
  const nomeConta = nomeDaConta(conta, contas);

  function escolherConta(id: string) {
    saveConta(id);
    setConta(id);
  }

  const pick = (d: DayOption) => {
    saveDays(d);
    onDays(d);
    setRascunho(String(d));
  };
  const mes = diasDoMes();
  const [rascunho, setRascunho] = useState(String(days));
  const aplicarRascunho = () => {
    const n = parseDias(rascunho);
    if (n === null) setRascunho(String(days));
    else if (n !== days) pick(n);
  };

  // A conta salva pode ter sumido (conta removida e sem uso): volta para "Todas" em vez de um filtro que ninguém vê.
  useEffect(() => {
    if (conta && s && !opcoes.some((o) => o.id === conta)) escolherConta("");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [conta, s]);

  // Filtrado, "Hoje" vem do resumo da conta (o gasto ao vivo é o de todas); o teto diário é global e não se aplica.
  const hoje = conta ? (s?.totals.today_usd ?? 0) : (liveToday ?? s?.totals.today_usd ?? 0);
  const nivel = budgetLevel(hoje, cap);
  const semDados = !!s && s.by_session.length === 0 && s.by_day.every((d) => d.cost_usd === 0) && s.totals.tokens_today === 0;
  const canOpen = (id: string) => id in map;
  // Todas as contas: barras empilhadas por conta; com uma conta só, barras simples.
  const series: SerieDoDia[] | undefined =
    !conta && ordem.length > 0 ? ordem.map((k) => ({ key: k, nome: nomeDaConta(k, contas), cor: corDaConta(k, ordem) })) : undefined;

  return (
    <div className="scroll min-h-0 flex-1 overflow-y-auto" aria-label="Dashboard de custo" data-testid="dashboard">
      <div className="flex flex-wrap items-center gap-3 pb-3">
        <h1 className="m-0 text-[15px] font-semibold">Custo</h1>
        <div role="group" aria-label="Período" className="flex gap-1 rounded-full bg-muted p-1">
          {DAY_OPTIONS.map((d) => (
            <button
              key={d}
              type="button"
              aria-pressed={days === d}
              onClick={() => pick(d)}
              className={cn(
                "rounded-full px-3 py-1 text-[12px] font-medium text-muted-foreground",
                days === d && "bg-card text-foreground shadow-sm",
              )}
            >
              {rotuloDias(d)}
            </button>
          ))}
          <button
            type="button"
            aria-pressed={days === mes && !DAY_OPTIONS.includes(days as never)}
            onClick={() => pick(mes)}
            title="Do dia 1 até hoje"
            className={cn(
              "rounded-full px-3 py-1 text-[12px] font-medium text-muted-foreground",
              days === mes && !DAY_OPTIONS.includes(days as never) && "bg-card text-foreground shadow-sm",
            )}
          >
            Este mês
          </button>
          <label className="flex items-center gap-1 pl-1 text-[12px] text-muted-foreground">
            Últimos
            <input
              type="number"
              inputMode="numeric"
              min={1}
              max={90}
              aria-label="Número de dias"
              value={rascunho}
              onChange={(e) => setRascunho(e.target.value)}
              onBlur={aplicarRascunho}
              onKeyDown={(e) => e.key === "Enter" && aplicarRascunho()}
              className={cn(
                "w-14 rounded-full border bg-background px-2 py-1 text-center text-foreground",
                parseDias(rascunho) === null ? "border-destructive" : "border-border",
              )}
            />
            dias
          </label>
        </div>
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
        <span className="flex-1" />
        <form
          className="flex items-center gap-2 text-[12px]"
          onSubmit={(e) => {
            e.preventDefault();
            if (!parseCap(capText).ok) {
              setCapErro(true); // não grava nem desliga o aviso sem dizer nada
              return;
            }
            setCapErro(false);
            onCap(capText);
          }}
        >
          <label htmlFor="teto" className="text-muted-foreground">
            Teto diário (US$)
          </label>
          <input
            id="teto"
            inputMode="decimal"
            value={capText}
            onChange={(e) => {
              setCapText(e.target.value);
              setCapErro(false);
            }}
            aria-invalid={capErro || undefined}
            aria-describedby={capErro ? "teto-erro" : undefined}
            placeholder="sem teto"
            className="w-24 rounded-full border border-border bg-background px-3 py-1 tabular-nums"
          />
          <Button type="submit" variant="outline">
            Salvar
          </Button>
          <span className="text-[11px] text-muted-foreground">Só avisa quando o dia chegar perto do valor; não bloqueia nada.</span>
          {capErro && (
            <span id="teto-erro" role="alert" className="text-err">
              Digite um número maior que zero (ou deixe vazio para ficar sem teto).
            </span>
          )}
        </form>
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
                ? `A conta ${nomeConta} não teve uso nos últimos ${days} dias. Escolha outra conta ou outro período.`
                : "Ainda não há gasto registrado. O coletor lê as transcrições a cada minuto; os números aparecem assim que houver uso."}
            </p>
          )}
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-4">
            <Stat
              label="Hoje"
              value={formatUsd(hoje)}
              sub={
                conta
                  ? `só a conta ${nomeConta}; o teto diário vale para todas as contas`
                  : cap === null
                    ? NIVEL_TEXTO.sem_teto
                    : `${formatPct(budgetPct(hoje, cap))} do teto (${NIVEL_TEXTO[nivel]})`
              }
              fundo={`${formatTokens(s.totals.tokens_today)} tokens`}
            />
            <Stat label="Últimos 7 dias" value={formatUsd(s.totals.last_7d_usd)} />
            <Stat label="Cache frio" value={formatUsd(s.totals.cold_cache_usd)} sub="escritas grandes de cache no período (estimativa)" />
            <Stat
              label="Projeção do mês"
              value={formatUsd(s.totals.month_projection_usd)}
              sub="quanto o mês deve fechar se o ritmo de gasto continuar"
            />
          </div>

          <Card title={`Gasto por dia · ${s.by_day.length} dias${conta ? ` · ${nomeConta}` : ""}`}>
            <DayChart days={s.by_day} series={series} />
          </Card>

          <Card title={`Tokens ao longo do tempo · ${days === 1 ? "hoje" : `${s.by_day.length} dias`}${conta ? ` · ${nomeConta}` : ""}`}>
            <TokensChart serie={s.tokens_series} contas={contas} carregando={trocando && mostrarTrocando} />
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
          <span aria-hidden="true" className="text-wait-text">
            ⚠
          </span>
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

/** Formato final do Dashboard: 3 cartões, gráfico, Por modelo e Sessões mais caras. */
function EsqueletoDashboard() {
  return (
    <>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        {[0, 1, 2].map((i) => (
          <div key={i} className="rounded-[28px] border border-border bg-card p-4">
            <Skeleton className="h-3 w-20" />
            <Skeleton className="mt-3 h-7 w-28" />
            <Skeleton className="mt-2 h-3 w-36" />
          </div>
        ))}
      </div>
      <div className="rounded-[28px] border border-border bg-card p-4">
        <Skeleton className="h-3 w-32" />
        <Skeleton className="mt-3 h-40 w-full" />
      </div>
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        {[0, 1].map((i) => (
          <div key={i} className="rounded-[28px] border border-border bg-card p-4">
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
