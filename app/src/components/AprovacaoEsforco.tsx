// Cartão "Plano para aprovar" do esforço, mostrado no chat da orquestradora (plano 175: a aba Esforços saiu; este cartão ficou).
import { useState } from "react";
import type { Esforco, EsforcoDecisao, EsforcoPlano } from "@contrato/types";
import { ApiError } from "@/lib/api";
import { cn } from "@/lib/cn";
import { erroDeDecisao, respostasIniciais, ROTULO_RISCO, temCritico } from "@/lib/esforco";
import { formatUsd } from "@/lib/format";
import { Badge, Button } from "./ui";

type DecideApi = { decideEffort(id: string, acao: "approve" | "adjust" | "reject", corpo: EsforcoDecisao): Promise<Esforco> };

const COR_RISCO: Record<EsforcoPlano["risk"], string> = {
  baixo: "border-run/60 text-run",
  medio: "border-wait/60 text-wait-text",
  alto: "border-err/60 bg-err/10 text-err",
  critico: "border-err bg-err/20 font-semibold text-err",
};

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
        <p role="note" className="rounded-lg border border-aviso-borda p-2 text-[13px] text-aviso-texto">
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
