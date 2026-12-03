import { useEffect, useState } from "react";
import type { Funcionario, FuncionarioExecucao } from "@contrato/types";
import type { Api } from "@/lib/api";
import { cn } from "@/lib/cn";
import { cronHumano } from "@/lib/cron-humano";
import { formatUsd } from "@/lib/format";
import { atrasado, quandoSP, ROTULO_EXEC, tomExec, type TomExec } from "@/lib/funcionarios";
import { Markdown } from "../chat/Markdown";
import type { MetricaAgente } from "../agentes/tipos";
import { duracaoExec, duracaoTexto, previaTexto, ROTULO_GATILHO, usaIA } from "./detalhe";

const PONTO: Record<TomExec, string> = { ok: "bg-run", neutro: "bg-idle", aviso: "bg-wait", erro: "bg-err" };
const TEXTO: Record<TomExec, string> = { ok: "text-run", neutro: "text-foreground", aviso: "text-wait-text", erro: "text-err" };

interface Props {
  f: Funcionario;
  /** Primeira página do histórico (mais nova primeiro). `undefined` = carregando; `null` = não consegui carregar. */
  execucoes: FuncionarioExecucao[] | null | undefined;
  metrica?: MetricaAgente;
  api: Pick<Api, "execucaoFuncionario">;
}

/** O essencial no topo: o que entregou por último, quando roda de novo, quanto custa e se está saudável. */
export function TopoAgente({ f, execucoes, metrica, api }: Props) {
  return (
    <div className="flex flex-col gap-2">
      <UltimoResultado f={f} execucoes={execucoes} api={api} />
      <div className="grid gap-2 sm:grid-cols-3">
        <Proxima f={f} />
        <Custo f={f} ult={execucoes?.[0]} metrica={metrica} />
        <Saude f={f} metrica={metrica} />
      </div>
    </div>
  );
}

function Stat({ rotulo, valor, sub, testid, tom }: { rotulo: string; valor: React.ReactNode; sub?: React.ReactNode; testid: string; tom?: string }) {
  return (
    <div data-testid={testid} className="flex min-w-0 flex-col rounded-2xl bg-superficie-2 px-3 py-2.5">
      <span className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">{rotulo}</span>
      <strong className={cn("text-[14px] font-semibold", tom)}>{valor}</strong>
      {sub && <span className="text-[12px] text-muted-foreground">{sub}</span>}
    </div>
  );
}

function Proxima({ f }: { f: Funcionario }) {
  const agenda = f.agenda_cron ? cronHumano(f.agenda_cron) : "sem agenda: só quando você executar";
  if (f.estado === "pausado") return <Stat testid="topo-proxima" rotulo="Próxima execução" valor="Pausado" sub="Não roda até você retomar." />;
  if (f.estado === "rascunho") return <Stat testid="topo-proxima" rotulo="Próxima execução" valor="Não roda" sub="Rascunho: só em teste." />;
  if (f.estado === "aposentado") return <Stat testid="topo-proxima" rotulo="Próxima execução" valor="Nunca" sub="Aposentado." />;
  if (!f.agenda_cron || !f.proxima_execucao) return <Stat testid="topo-proxima" rotulo="Próxima execução" valor="Só manual" sub={agenda} />;
  const atras = atrasado(f);
  return <Stat testid="topo-proxima" rotulo="Próxima execução" valor={atras ? `atrasado (${quandoSP(f.proxima_execucao)})` : quandoSP(f.proxima_execucao)} tom={atras ? "text-wait-text" : undefined} sub={agenda} />;
}

function Custo({ f, ult, metrica }: { f: Funcionario; ult?: FuncionarioExecucao; metrica?: MetricaAgente }) {
  if (!usaIA(f)) return <Stat testid="topo-custo" rotulo="Custo" valor="Sem custo" sub="Script: não usa IA nem gasta cota." />;
  const tetos = [f.teto_execucao_usd > 0 ? `${formatUsd(f.teto_execucao_usd)}/execução` : "", f.teto_mes_usd > 0 ? `${formatUsd(f.teto_mes_usd)}/mês` : f.teto_dia_usd > 0 ? `${formatUsd(f.teto_dia_usd)}/dia` : ""].filter(Boolean);
  const janela = metrica ? `${formatUsd(metrica.custo_usd)} em ${metrica.serie.length || 14} dias` : "";
  return (
    <Stat
      testid="topo-custo"
      rotulo="Custo"
      valor={ult ? <span className="tabular-nums text-run">{formatUsd(ult.custo_usd)} <span className="text-[12px] font-normal text-muted-foreground">na última</span></span> : "—"}
      sub={
        <>
          {janela}
          {janela && " · "}
          {tetos.length ? `teto ${tetos.join(" e ")}` : <span className="text-wait-text">sem teto</span>}
        </>
      }
    />
  );
}

function Saude({ f, metrica }: { f: Funcionario; metrica?: MetricaAgente }) {
  const sub = metrica && metrica.execucoes > 0 ? `${metrica.execucoes} ${metrica.execucoes === 1 ? "execução" : "execuções"}${metrica.duracao_mediana_s > 0 ? ` · mediana ${duracaoTexto(metrica.duracao_mediana_s)}` : ""}` : undefined;
  if (f.falhas_seguidas > 0) return <Stat testid="topo-saude" rotulo="Saúde" valor={f.falhas_seguidas === 1 ? "1 falha na última" : `${f.falhas_seguidas} falhas seguidas`} tom="text-err" sub={sub} />;
  if (atrasado(f)) return <Stat testid="topo-saude" rotulo="Saúde" valor="Atrasado" tom="text-wait-text" sub="A agenda passou e ele não rodou." />;
  if (!metrica || metrica.execucoes === 0) return <Stat testid="topo-saude" rotulo="Saúde" valor="Sem dados" sub="Nenhuma execução nos últimos dias." />;
  const pct = Math.round(metrica.taxa_sucesso * 100);
  const tom = pct >= 90 ? "text-run" : pct >= 60 ? "text-wait-text" : "text-err";
  return <Stat testid="topo-saude" rotulo={`Saúde (${metrica.serie.length || 14} dias)`} valor={`${pct}% ok`} tom={tom} sub={sub} />;
}

function UltimoResultado({ f, execucoes, api }: { f: Funcionario; execucoes: FuncionarioExecucao[] | null | undefined; api: Pick<Api, "execucaoFuncionario"> }) {
  const ult = execucoes?.[0];
  const entrega = execucoes?.find((e) => e.estado === "entregue");
  const entregaId = entrega?.id;
  const [texto, setTexto] = useState<string | null>(null);
  const [aberta, setAberta] = useState(false);
  useEffect(() => {
    setTexto(null);
    setAberta(false);
    if (!entregaId) return;
    let vivo = true;
    api.execucaoFuncionario(entregaId).then((r) => vivo && setTexto(r.entrega ?? "")).catch(() => undefined);
    return () => {
      vivo = false;
    };
  }, [api, entregaId]);

  return (
    <section aria-label="Último resultado" className="flex flex-col gap-1.5 rounded-2xl bg-superficie-2 p-3">
      <h3 className="m-0 text-[11px] font-medium uppercase tracking-wider text-muted-foreground">Último resultado</h3>
      {execucoes === undefined && <p className="text-[13px] text-muted-foreground">Carregando…</p>}
      {execucoes === null && <p className="text-[13px] text-muted-foreground">Não consegui carregar o último resultado.</p>}
      {execucoes && !ult && (
        <p className="text-[13px] text-muted-foreground">{f.estado === "rascunho" ? "Ainda não rodou. Use Testar para ver o que ele entrega." : "Ainda não rodou."}</p>
      )}
      {ult && (
        <p className="flex flex-wrap items-center gap-x-1.5 text-[13px]">
          <span aria-hidden="true" className={cn("inline-block size-2 shrink-0 rounded-full", PONTO[tomExec(ult.estado)])} />
          <strong data-testid="topo-ultimo-estado" className={cn("font-semibold first-letter:uppercase", TEXTO[tomExec(ult.estado)])}>{ROTULO_EXEC[ult.estado]}</strong>
          <span className="text-muted-foreground">
            · {[quandoSP(ult.terminou_em ?? ult.iniciou_em ?? ult.agendada_para), ROTULO_GATILHO[ult.gatilho]?.toLowerCase(), duracaoExec(ult) && `levou ${duracaoExec(ult)}`].filter(Boolean).join(" · ")}
          </span>
        </p>
      )}
      {ult && (ult.motivo || ult.alertas) && <p className={cn("text-[12px]", ult.alertas ? "text-wait-text" : "text-muted-foreground")}>{ult.alertas || ult.motivo}</p>}
      {entrega && (
        <div className="flex flex-col gap-1">
          {entrega.id !== ult?.id && <span className="text-[12px] text-muted-foreground">Última entrega · {quandoSP(entrega.terminou_em ?? entrega.iniciou_em)}</span>}
          {texto === null && <p className="text-[12px] text-muted-foreground">Carregando a entrega…</p>}
          {texto !== null && !aberta && <p data-testid="topo-previa" className="line-clamp-3 text-[13px]">{previaTexto(texto) || "Esta execução não entregou texto."}</p>}
          {texto !== null && aberta && <div aria-label="Entrega completa">{texto ? <Markdown texto={texto} /> : null}</div>}
          {texto && (
            <button type="button" aria-expanded={aberta} onClick={() => setAberta((a) => !a)} className="self-start text-[12px] font-medium text-foreground hover:underline">
              {aberta ? "Recolher entrega" : "Ver entrega completa"}
            </button>
          )}
        </div>
      )}
    </section>
  );
}
