import { memo, useRef, useState } from "react";
import type { Funcionario, FuncionarioExecucao } from "@contrato/types";
import { cn } from "@/lib/cn";
import { cronHumano } from "@/lib/cron-humano";
import { formatUsd } from "@/lib/format";
import { erroDeExecutar, quandoSP } from "@/lib/funcionarios";
import { Button } from "../ui";
import { AvatarFuncionario } from "../funcionarios/AvatarFuncionario";
import { estadoVivo, type TomEstado } from "./estado";
import { Sparkline } from "./Sparkline";
import type { MetricaAgente } from "./tipos";

interface Props {
  f: Funcionario;
  /** Execução mais recente; `null` = nunca rodou, `undefined` = ainda carregando. */
  ult?: FuncionarioExecucao | null;
  /** Ausente em daemon sem a rota de métricas: o cartão sai sem sparkline e sem barra, sem erro. */
  metrica?: MetricaAgente;
  celular?: boolean;
  onAbrir: (id: string) => void;
  /** Lança em caso de erro (o cartão mostra a mensagem). `chave` é a Idempotency-Key: a mesma até a execução ser aceita. */
  onExecutar: (id: string, chave: string) => Promise<void>;
  onAlternar: (f: Funcionario) => Promise<void>;
}

const PONTO: Record<TomEstado, string> = { run: "bg-run", wait: "bg-wait", err: "bg-err", idle: "bg-idle" };
const TEXTO: Record<TomEstado, string> = { run: "text-run", wait: "text-wait-text", err: "text-err", idle: "text-foreground" };
const TRACO: Record<TomEstado, string> = { run: "text-run", wait: "text-wait", err: "text-err", idle: "text-muted-foreground" };

function duracao(s: number): string {
  return s < 90 ? `${Math.round(s)} s` : `${Math.round(s / 60)} min`;
}

function CartaoAgenteBase({ f, ult, metrica, celular, onAbrir, onExecutar, onAlternar }: Props) {
  const [msg, setMsg] = useState("");
  const chave = useRef(crypto.randomUUID());
  const ligado = f.estado === "ativo";
  const alternavel = f.estado === "ativo" || f.estado === "pausado";
  const e = estadoVivo(f, ult ?? null);
  const carregando = ult === undefined && e.chave === "nunca"; // ainda sem resposta: não afirma "ainda não rodou"
  const atencao = !carregando && (e.tom === "wait" || e.tom === "err");
  const alvo = celular ? "min-h-[44px]" : undefined;

  async function executar() {
    setMsg("");
    try {
      await onExecutar(f.id, chave.current);
      chave.current = crypto.randomUUID(); // aceita: o próximo clique é outra execução
    } catch (err) {
      setMsg(erroDeExecutar(err));
    }
  }
  async function alternar() {
    setMsg("");
    try {
      await onAlternar(f);
    } catch (err) {
      setMsg((err as Error).message || "Não consegui mudar o estado.");
    }
  }

  const serie = metrica?.serie ?? [];
  const teto = f.teto_mes_usd;
  return (
    <article data-testid={`funcionario-${f.id}`} className={cn("flex min-w-0 flex-col gap-2 rounded-[22px] border bg-card p-3", atencao ? "border-wait/60" : "border-border", f.estado === "rascunho" && "opacity-90")}>
      <header className="flex min-w-0 items-center gap-2">
        <AvatarFuncionario f={f} tamanho={celular ? 36 : 32} />
        <div className="min-w-0 flex-1">
          <button type="button" onClick={() => onAbrir(f.id)} className={cn("block max-w-full break-words text-left font-semibold hover:underline focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary", celular ? "min-h-[44px]" : "min-h-[32px]")}>
            {f.nome}
          </button>
          <p className="truncate text-[11px] text-muted-foreground">
            {[f.papel, f.agenda_cron ? cronHumano(f.agenda_cron) : "manual"].filter(Boolean).join(" · ")}
          </p>
        </div>
      </header>

      {carregando ? (
        <p className="text-[12px] text-muted-foreground">carregando o estado…</p>
      ) : (
        <div className="flex flex-wrap items-center gap-x-1.5 text-[12px]">
          <span aria-hidden="true" data-testid="ponto-estado" className={cn("inline-block size-2 shrink-0 rounded-full", PONTO[e.tom], e.chave === "rodando" && "ring-2 ring-run/30")} />
          <strong data-testid="ultimo-estado" className={cn("inline-block font-semibold first-letter:uppercase", TEXTO[e.tom])}>{e.rotulo}</strong>
          {e.detalhe && <span className="text-muted-foreground">· {e.detalhe}</span>}
        </div>
      )}
      {!carregando && e.linha && <p className="line-clamp-2 break-words text-[12px]" title={e.linha}>{e.linha}</p>}

      {!celular && serie.length >= 2 && <Sparkline valores={serie.map((d) => d.custo_usd)} rotulo={`Custo dos últimos ${serie.length} dias: ${formatUsd(metrica?.custo_usd ?? 0)}`} className={TRACO[e.tom]} />}

      {/* O daemon não entrega o gasto do mês por agente (só o global, no topo): o cartão mostra a janela da série e o teto em texto, sem barra. */}
      {!celular && metrica && (
        <div className="flex justify-between gap-2 text-[12px] text-muted-foreground">
          <span>
            {serie.length} dias <span className="tabular-nums text-run">{formatUsd(metrica.custo_usd)}</span>
            {teto > 0 ? ` · teto ${formatUsd(teto)}/mês` : " · sem teto"}
          </span>
          {metrica.execucoes > 0 && (
            <span className="whitespace-nowrap" title={`${metrica.execucoes} execuções na janela`}>
              {Math.round(metrica.taxa_sucesso * 100)}% ok{metrica.duracao_mediana_s > 0 ? ` · mediana ${duracao(metrica.duracao_mediana_s)}` : ""}
            </span>
          )}
        </div>
      )}
      {f.estado === "ativo" && f.proxima_execucao && !celular && <p className="text-[12px] text-muted-foreground">próxima {quandoSP(f.proxima_execucao)}</p>}

      <div className="mt-auto flex flex-wrap items-center gap-2">
        {alternavel && (
          <button
            type="button"
            role="switch"
            aria-checked={ligado}
            aria-label={ligado ? `Pausar ${f.nome}` : `Ativar ${f.nome}`}
            onClick={() => void alternar()}
            className={cn("min-h-[32px] rounded-full border px-3 text-[12px] font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary", alvo, ligado ? "border-run/60 text-run" : "border-border text-muted-foreground")}
          >
            {ligado ? "Ativo" : "Pausado"}
          </button>
        )}
        {f.estado !== "aposentado" && f.estado !== "rascunho" && (
          <Button onClick={() => void executar()} className={alvo}>
            Executar agora
          </Button>
        )}
        {msg && <span role="alert" className="text-[12px] text-err">{msg}</span>}
      </div>
    </article>
  );
}

/** Memoizado: um evento de um agente troca só as props do cartão dele; os outros não renderizam de novo. */
export const CartaoAgente = memo(CartaoAgenteBase);
