import { useState } from "react";
import type { Esforco, EsforcoDecisao, EsforcoPlano, EsforcoSessao } from "@contrato/types";
import type { EsforcosCarga } from "@/hooks/useEsforcos";
import { ApiError } from "@/lib/api";
import { cn } from "@/lib/cn";
import { alertaDoEsforco, erroDeDecisao, precisaDoDono, respostasIniciais, ROTULO_ESTADO, ROTULO_PAPEL, ROTULO_RISCO, temCritico } from "@/lib/esforco";
import { formatUsd } from "@/lib/format";
import { Badge, Button } from "./ui";
import { CaixaDePedidos, type PedidosApi } from "./CaixaDePedidos";

type DecideApi = { decideEffort(id: string, acao: "approve" | "adjust" | "reject", corpo: EsforcoDecisao): Promise<Esforco> };
/** Plano 73: segurar o PR do plano fora dos lotes. */
type SegurarApi = { segurarPlano(id: string, plano: number, held: boolean): Promise<Esforco> };
/** A caixa de pedidos e o "Segurar" só aparecem quando a API os oferece (o resto da tela não depende deles). */
type ApiDaTela = DecideApi & Partial<PedidosApi> & Partial<SegurarApi>;

interface Props {
  lista: Esforco[];
  carga: EsforcosCarga;
  message: string;
  api: ApiDaTela;
  onAtualizado: (e: Esforco) => void;
  onReload: () => void;
  onOpenSession?: (id: string) => void;
  /** Celular/PWA: alvos de toque maiores. */
  toque?: boolean;
}

const COR_RISCO: Record<EsforcoPlano["risk"], string> = {
  baixo: "border-run/60 text-run",
  medio: "border-wait/60 text-wait-text",
  alto: "border-err/60 bg-err/10 text-err",
  critico: "border-err bg-err/20 font-semibold text-err",
};

export function EsforcosView({ lista, carga, message, api, onAtualizado, onReload, onOpenSession, toque }: Props) {
  if (carga === "carregando") return <p className="text-muted-foreground">Carregando os esforços…</p>;
  if (carga === "erro")
    return (
      <div role="alert" className="flex items-center gap-2 rounded-2xl border border-err/60 p-3 text-err">
        <span>{message}</span>
        <Button onClick={onReload}>Tentar de novo</Button>
      </div>
    );
  if (lista.length === 0)
    return (
      <p data-testid="esforcos-vazio" className="rounded-2xl border border-dashed border-border p-4 text-center text-muted-foreground">
        Nenhum esforço ainda. Quando uma orquestradora planejar um trabalho grande, ele aparece aqui para você aprovar.
      </p>
    );
  return (
    <ul className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto" aria-label="Esforços">
      {lista.map((e) => (
        <li key={e.id}>
          <CartaoEsforco e={e} api={api} onAtualizado={onAtualizado} onReload={onReload} onOpenSession={onOpenSession} toque={toque} />
        </li>
      ))}
    </ul>
  );
}

function CartaoEsforco({ e, api, onAtualizado, onReload, onOpenSession, toque }: { e: Esforco } & Omit<Props, "lista" | "carga" | "message">) {
  const alerta = alertaDoEsforco(e);
  return (
    <article data-testid={`esforco-${e.slug}`} className={cn("flex flex-col gap-3 rounded-2xl border bg-card p-3", precisaDoDono(e) ? "border-wait" : "border-border")}>
      <header className="flex flex-wrap items-center gap-2">
        <h3 className="font-semibold">{e.title}</h3>
        <Badge className={cn(precisaDoDono(e) && "border-wait text-wait-text")}>{ROTULO_ESTADO[e.state]}</Badge>
        {alerta && (
          <Badge data-testid="alerta-orcamento" className={alerta === "esgotado" ? "border-err text-err" : "border-wait text-wait-text"}>
            {alerta === "esgotado" ? "Orçamento estourado" : "Orçamento em 80%"}
          </Badge>
        )}
        <span className="flex-1" />
        <span className="text-[12px] text-muted-foreground" title="Previsto na proposta × gasto real das sessões do esforço">
          Previsto {formatUsd(e.budget_usd)} · Real {formatUsd(e.spent_usd)}
          {e.budget_before_usd > 0 && ` · antes do corte ${formatUsd(e.budget_before_usd)}`}
        </span>
      </header>
      {precisaDoDono(e) && <Aprovacao e={e} api={api} onAtualizado={onAtualizado} onReload={onReload} toque={toque} />}
      {e.state !== "aguardando_aprovacao" && e.proposal && <PlanosResumo e={e} api={api} onAtualizado={onAtualizado} />}
      {e.lotes && e.lotes.length > 0 && <Lotes lotes={e.lotes} />}
      {e.sessions.length > 0 && <Sessoes sessoes={e.sessions} onOpenSession={onOpenSession} />}
      {e.state !== "aguardando_aprovacao" && api.listarPedidos && api.deixarPedido && (
        <CaixaDePedidos esforcoId={e.id} api={api as PedidosApi} encerrado={e.state === "concluido" || e.state === "recusado"} toque={toque} />
      )}
    </article>
  );
}

function PlanosResumo({ e, api, onAtualizado }: { e: Esforco; api: ApiDaTela; onAtualizado: (e: Esforco) => void }) {
  const [erro, setErro] = useState("");
  const segurar = async (n: number, held: boolean) => {
    setErro("");
    try {
      onAtualizado(await api.segurarPlano!(e.id, n, held));
    } catch (x) {
      setErro(x instanceof ApiError ? x.message : "Não consegui segurar o PR.");
    }
  };
  return (
    <ol aria-label="Planos" className="flex flex-col gap-1 text-[13px]">
      {e.proposal!.plans.map((p) => (
        <li key={p.n} className="flex flex-wrap items-center gap-2">
          <span className="font-medium">
            {p.n}. {p.title}
          </span>
          <Badge className={COR_RISCO[p.risk]}>{ROTULO_RISCO[p.risk]}</Badge>
          <span className="text-muted-foreground">
            {formatUsd(p.budget_usd)}
            {p.state ? ` · ${p.state}` : ""}
            {p.cost_usd ? ` · real ${formatUsd(p.cost_usd)}` : ""}
          </span>
          {p.held && <Badge className="border-wait text-wait-text">PR segurado</Badge>}
          {api.segurarPlano && p.pr && (
            <Button variant="ghost" className="px-2 py-0.5 text-[12px]" onClick={() => void segurar(p.n, !p.held)}>
              {p.held ? "Soltar" : "Segurar"}
            </Button>
          )}
        </li>
      ))}
      {erro && (
        <li role="alert" className="text-err">
          {erro}
        </li>
      )}
    </ol>
  );
}

const ROTULO_LOTE: Record<string, string> = { mergeado: "mergeado", falhou: "falhou", cancelado: "cancelado" };

/** Plano 73: os lotes da integradora ("lote", não mais "rodada"). */
function Lotes({ lotes }: { lotes: NonNullable<Esforco["lotes"]> }) {
  return (
    <ul aria-label="Lotes de integração" className="flex flex-col gap-1 text-[13px]">
      {lotes.map((l) => (
        <li key={l.n} className="flex flex-wrap items-center gap-2">
          <span className="font-medium">Lote {l.n}</span>
          <span className="text-muted-foreground">
            {l.prs.map((n) => `#${n}`).join(", ")} · {l.result ? ROTULO_LOTE[l.result] : l.merge_requested ? "mergeando" : "em integração"}
          </span>
        </li>
      ))}
    </ul>
  );
}

function Sessoes({ sessoes, onOpenSession }: { sessoes: EsforcoSessao[]; onOpenSession?: (id: string) => void }) {
  return (
    <ul aria-label="Sessões do esforço" className="flex flex-col gap-1 text-[13px]">
      {sessoes.map((s) => (
        <li key={s.session_id} className="flex flex-wrap items-center gap-2">
          <span className="font-medium">
            {ROTULO_PAPEL[s.papel]}
            {s.plan_n ? ` do plano ${s.plan_n}` : ""}
          </span>
          <span className="text-muted-foreground">
            {s.ended ? (s.concluded ? "concluída" : "encerrada") : s.status} · {formatUsd(s.cost_usd)}
            {s.budget_usd ? ` de ${formatUsd(s.budget_usd)}` : ""}
          </span>
          {s.alert && <Badge className={s.alert === "esgotado" ? "border-err text-err" : "border-wait text-wait-text"}>{s.alert === "esgotado" ? "100%" : "80%"}</Badge>}
          {onOpenSession && !s.ended && (
            <Button variant="ghost" className="px-2 py-0.5 text-[12px]" onClick={() => onOpenSession(s.session_id)}>
              Abrir
            </Button>
          )}
        </li>
      ))}
    </ul>
  );
}

/** Cartão "Plano para aprovar" (ou "Corte para aprovar"): o dono aprova, pede ajuste ou recusa; só ele decide (celular também). */
export function Aprovacao({ e, api, onAtualizado, onReload, toque, rodapeFixo }: { e: Esforco; api: DecideApi; onAtualizado: (e: Esforco) => void; onReload: () => void; toque?: boolean; rodapeFixo?: boolean }) {
  const prop = e.proposal!;
  const corte = prop.kind === "corte";
  const [respostas, setRespostas] = useState(() => respostasIniciais(prop.questions));
  const [critico, setCritico] = useState(false);
  const [texto, setTexto] = useState("");
  const [ocupado, setOcupado] = useState<"approve" | "adjust" | "reject" | null>(null);
  const [erro, setErro] = useState("");
  const [verAjuste, setVerAjuste] = useState(false);
  const alvo = toque ? "min-h-[44px]" : "";
  const exigeCritico = temCritico(e);

  async function decidir(acao: "approve" | "adjust" | "reject") {
    setErro("");
    if (acao === "adjust" && !texto.trim()) {
      setVerAjuste(true);
      setErro("Escreva o que deve mudar no plano.");
      return;
    }
    setOcupado(acao);
    try {
      const corpo: EsforcoDecisao = { version: prop.version };
      if (acao === "approve") {
        corpo.confirm_critical = exigeCritico && critico;
        corpo.answers = Object.entries(respostas).map(([q, option]) => ({ question: Number(q), option }));
      } else if (texto.trim()) corpo.text = texto.trim();
      onAtualizado(await api.decideEffort(e.id, acao, corpo));
    } catch (x) {
      const a = x as ApiError;
      setErro(erroDeDecisao(a.code ?? "", a.message ?? ""));
      if (a.code === "stale_version") onReload(); // a versão do cartão envelheceu: relê o esforço
    } finally {
      setOcupado(null);
    }
  }

  return (
    <section aria-label={corte ? "Corte para aprovar" : "Plano para aprovar"} className="flex flex-col gap-3 rounded-xl bg-muted/50 p-3">
      <h4 className="font-semibold">
        {corte ? "Corte de orçamento para aprovar" : "Plano para aprovar"} <span className="text-[12px] font-normal text-muted-foreground">(versão {prop.version})</span>
      </h4>
      {prop.summary && <p className="text-[13px]">{prop.summary}</p>}
      {corte && prop.needs_owner && (
        <p role="note" className="rounded-lg border border-wait/60 p-2 text-[13px] text-wait-text">
          O corte mudou o escopo, por isso volta para você decidir.
        </p>
      )}
      <ol aria-label="Planos propostos" className="flex flex-col gap-2">
        {prop.plans.map((p) => (
          <li key={p.n} className="rounded-lg border border-border bg-card p-2 text-[13px]">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-medium">
                {p.n}. {p.title}
              </span>
              <Badge className={COR_RISCO[p.risk]}>{ROTULO_RISCO[p.risk]}</Badge>
              <span className="text-muted-foreground">
                {p.model ?? "modelo padrão"}
                {p.effort ? ` · ${p.effort}` : ""} · {formatUsd(p.budget_usd)}
                {p.budget_before_usd ? ` (antes ${formatUsd(p.budget_before_usd)})` : ""}
              </span>
            </div>
            <p className="mt-1">{p.objective}</p>
            {p.change && <p className="mt-1 text-muted-foreground">Mudou: {p.change}</p>}
            {p.depends_on && p.depends_on.length > 0 && <p className="text-muted-foreground">Depende de: {p.depends_on.join(", ")}</p>}
            {p.risk_note && <p className="text-muted-foreground">Risco: {p.risk_note}</p>}
            <p className="text-muted-foreground">Pronto quando: {p.done}</p>
          </li>
        ))}
      </ol>
      <p className="text-[13px] font-medium">
        Total previsto {formatUsd(prop.total_usd)}
        {prop.before_usd ? ` (antes do corte ${formatUsd(prop.before_usd)})` : ""}
      </p>
      {(prop.questions ?? []).map((q, i) => (
        <fieldset key={i} className="flex flex-col gap-1 text-[13px]">
          <legend className="font-medium">{q.text}</legend>
          {q.options.map((o) => (
            <label key={o.label} className={cn("flex cursor-pointer items-start gap-2 rounded-lg px-1", alvo)}>
              <input type="radio" name={`${e.id}-q${i}`} checked={respostas[i] === o.label} onChange={() => setRespostas((r) => ({ ...r, [i]: o.label }))} className="mt-1" />
              <span>
                {o.label}
                {o.recommended && <span className="ml-1 text-run">(recomendada)</span>}
                {o.trade_off && <span className="block text-muted-foreground">{o.trade_off}</span>}
              </span>
            </label>
          ))}
        </fieldset>
      ))}
      {exigeCritico && (
        <label className={cn("flex items-start gap-2 rounded-lg border border-err/60 p-2 text-[13px]", alvo)}>
          <input type="checkbox" checked={critico} onChange={(ev) => setCritico(ev.target.checked)} className="mt-1" />
          <span>Confirmo que planos de risco Crítico podem tocar produção. Sem isto o daemon não aprova.</span>
        </label>
      )}
      {verAjuste && (
        <label className="flex flex-col gap-1 text-[13px]">
          <span className="font-medium">O que deve mudar (ou o motivo de recusar)</span>
          <textarea value={texto} onChange={(ev) => setTexto(ev.target.value)} rows={3} maxLength={4000} className="rounded-lg border border-border bg-card p-2" />
        </label>
      )}
      {erro && (
        <p role="alert" className="text-[13px] text-err">
          {erro}
        </p>
      )}
      <div className={cn("flex flex-wrap gap-2", rodapeFixo && "sticky bottom-0 -mx-3 -mb-3 rounded-b-xl border-t border-border bg-popover px-3 py-2")}>
        <Button variant="primary" className={alvo} carregando={ocupado === "approve"} disabled={!!ocupado || (exigeCritico && !critico)} onClick={() => void decidir("approve")}>
          Aprovar
        </Button>
        <Button
          className={alvo}
          carregando={ocupado === "adjust"}
          disabled={!!ocupado}
          onClick={() => {
            if (!verAjuste) setVerAjuste(true);
            else void decidir("adjust");
          }}
        >
          Ajustar
        </Button>
        <Button variant="danger" className={alvo} carregando={ocupado === "reject"} disabled={!!ocupado} onClick={() => void decidir("reject")}>
          Recusar
        </Button>
      </div>
    </section>
  );
}
