import { useCallback, useEffect, useRef, useState } from "react";
import type { Funcionario, FuncionariosResumo } from "@contrato/types";
import type { FuncionariosCarga } from "@/hooks/useFuncionarios";
import { cn } from "@/lib/cn";
import { formatUsd } from "@/lib/format";
import { Button } from "./ui";
import { FuncionarioDetalhe, type FuncionariosApi } from "./FuncionarioDetalhe";
import { CartaoAgente } from "./agentes/CartaoAgente";
import { aplicarFiltro, contarFiltros, type ContagemFiltros } from "./agentes/estado";
import { FiltrosAgentes } from "./agentes/FiltrosAgentes";
import type { FiltroAgente, MetricasFuncionarios } from "./agentes/tipos";
import { useMetricasPorAgente, useUltimasExecucoes } from "./agentes/useUltimasExecucoes";
import { FuncionarioForm } from "./funcionarios/FuncionarioForm";

interface Props {
  lista: Funcionario[];
  resumo: FuncionariosResumo | null;
  carga: FuncionariosCarga;
  message: string;
  api: FuncionariosApi;
  /** Soma a cada evento `funcionario.*`: o detalhe aberto refaz histórico e caderno. */
  tick?: number;
  /** Eventos por agente (`funcionario_id`): só o cartão do agente do evento refaz a última execução. Sem isso, vale o `tick` de todos. */
  ticks?: Record<string, number>;
  /** Métricas por agente (plano 140). `null`/ausente (daemon sem a rota): cartões sem sparkline, sem erro. */
  metricas?: MetricasFuncionarios | null;
  onReload: () => void;
  onAtualizado: (f: Funcionario) => void;
  onOpenSession?: (id: string) => void;
  /** Celular: só ler, executar e pausar (a borda recusa o resto; a tela nem mostra). */
  celular?: boolean;
  /** Abre direto o detalhe deste funcionário (link do feed). */
  abrirId?: string | null;
}

export function FuncionariosView(p: Props) {
  const [aberto, setAberto] = useState<string | null>(p.abrirId ?? null);
  useEffect(() => { if (p.abrirId) setAberto(p.abrirId); }, [p.abrirId]);
  const [criando, setCriando] = useState(false);
  const [aviso, setAviso] = useState("");
  const f = aberto ? p.lista.find((x) => x.id === aberto) : undefined;
  if (p.carga === "carregando") return <p className="text-muted-foreground">Carregando os agentes…</p>;
  if (p.carga === "erro")
    return (
      <div role="alert" className="flex items-center gap-2 rounded-2xl border border-err/60 p-3 text-err">
        <span>{p.message}</span>
        <Button onClick={p.onReload}>Tentar de novo</Button>
      </div>
    );
  if (f)
    return <FuncionarioDetalhe f={f} api={p.api} tick={p.tick ?? 0} metrica={p.metricas?.funcionarios.find((m) => m.funcionario_id === f.id)} celular={p.celular} onVoltar={() => setAberto(null)} onAtualizado={p.onAtualizado} onReload={p.onReload} onOpenSession={p.onOpenSession} />;
  return (
    <>
      {aviso && <p role="status" className="mb-2 rounded-xl border border-aviso-borda p-2 text-[12px] text-aviso-texto">{aviso}</p>}
      <Painel {...p} onAbrir={setAberto} onNovo={p.celular ? undefined : () => { setAviso(""); setCriando(true); }} />
      {criando && (
        <FuncionarioForm
          api={p.api}
          onClose={() => setCriando(false)}
          onSalvo={(novo, o) => {
            setCriando(false);
            p.onAtualizado(novo); // entra na lista já; o evento funcionario.criado refaz o resto
            p.onReload();
            if (o.aviso) setAviso(o.aviso);
            setAberto(novo.id);
          }}
        />
      )}
    </>
  );
}

function Painel({ tick, ticks, lista, resumo, metricas, api, celular, onAbrir, onNovo, onAtualizado, onReload }: Props & { onAbrir: (id: string) => void; onNovo?: () => void }) {
  const [filtro, setFiltro] = useState<FiltroAgente>("todos");
  const vivos = lista.filter((f) => f.estado !== "aposentado");
  const { ultimas, refazer } = useUltimasExecucoes(api, vivos, ticks, tick ?? 0);
  const metricaDe = useMetricasPorAgente(metricas);
  const agora = new Date();
  const contagem = contarFiltros(vivos, ultimas, agora);
  const visiveis = aplicarFiltro(vivos, ultimas, filtro, agora);

  // Callbacks estáveis (os cartões são memoizados): leem a versão mais recente das props por ref.
  const ref = useRef({ api, onAtualizado, onReload, refazer });
  useEffect(() => {
    ref.current = { api, onAtualizado, onReload, refazer };
  });
  const executar = useCallback(async (id: string, chave: string) => {
    await ref.current.api.executarFuncionario(id, chave);
    ref.current.refazer(id); // aceita: o cartão mostra "rodando" sem esperar o evento
  }, []);
  const alternar = useCallback(async (f: Funcionario) => {
    ref.current.onAtualizado(await ref.current.api.estadoFuncionario(f.id, f.estado === "ativo" ? "pausado" : "ativo"));
  }, []);

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto overflow-x-hidden">
      {(resumo || onNovo || vivos.length > 0) && (
        <div className="flex flex-wrap items-center gap-2">
          <div className="min-w-0 flex-1">
            {vivos.length > 0 && <Topo resumo={resumo} contagem={contagem} onFiltro={setFiltro} celular={celular} />}
          </div>
          {onNovo && vivos.length > 0 && <Button variant="primary" onClick={onNovo}>Novo agente</Button>}
        </div>
      )}
      {vivos.length === 0 ? (
        <div data-testid="funcionarios-vazio" className="flex flex-col items-center gap-3 rounded-2xl border border-dashed border-border p-6 text-center text-muted-foreground">
          <p>Nenhum agente ainda. Um agente roda sozinho na agenda que você definir e entrega o resultado aqui.</p>
          {onNovo && <Button variant="primary" onClick={onNovo}>Novo agente</Button>}
        </div>
      ) : (
        <>
          <FiltrosAgentes valor={filtro} contagem={contagem} onChange={setFiltro} celular={celular} />
          {visiveis.length === 0 ? (
            <div data-testid="filtro-vazio" className="flex flex-col items-start gap-2 rounded-2xl border border-dashed border-border p-4 text-muted-foreground">
              <p>Nenhum agente neste filtro.</p>
              <Button onClick={() => setFiltro("todos")} className={celular ? "min-h-[44px]" : undefined}>Ver todos</Button>
            </div>
          ) : (
            <ul aria-label="Agentes" className={cn("grid gap-3", celular ? "grid-cols-1" : "grid-cols-[repeat(auto-fill,minmax(min(100%,260px),1fr))]")}>
              {visiveis.map((f) => (
                <li key={f.id} className="flex min-w-0 flex-col [&>article]:flex-1">
                  <CartaoAgente f={f} ult={ultimas[f.id]} metrica={metricaDe[f.id]} celular={celular} onAbrir={onAbrir} onExecutar={executar} onAlternar={alternar} />
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </div>
  );
}

const CONTADOR = "inline-flex items-center gap-1.5 rounded-full border px-3 text-[12px] font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary";

function Topo({ resumo, contagem, onFiltro, celular }: { resumo: FuncionariosResumo | null; contagem: ContagemFiltros; onFiltro: (f: FiltroAgente) => void; celular?: boolean }) {
  const teto = resumo?.teto_global_mes_usd ?? 0;
  const gasto = resumo?.gasto_mes_usd ?? 0;
  const estourou = teto > 0 && gasto >= teto;
  const pct = teto > 0 ? Math.min(100, Math.round((gasto / teto) * 100)) : 0;
  const alvo = celular ? "min-h-[44px]" : "min-h-[28px]";
  const rodando = resumo?.rodando ?? contagem.rodando;
  const atrasados = resumo?.atrasados ?? 0;
  return (
    <div data-testid="funcionarios-topo" className="flex flex-wrap items-center gap-2 rounded-2xl bg-superficie-2 px-3 py-2 text-[13px]">
      {resumo && (
        <>
          <span title="Gasto de todos os agentes no mês × teto global">
            Gasto do mês <strong className={cn(estourou && "text-err")}>{formatUsd(gasto)}</strong> {teto > 0 ? `de ${formatUsd(teto)}` : "(sem teto global)"}
          </span>
          {teto > 0 && (
            <div role="progressbar" aria-label="Gasto do mês × teto global" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct} className="h-1.5 w-24 overflow-hidden rounded-full bg-muted">
              <i className={cn("block h-full", estourou ? "bg-err" : pct >= 80 ? "bg-wait" : "bg-run")} style={{ width: `${pct}%` }} />
            </div>
          )}
        </>
      )}
      <span className="flex-1" />
      {rodando > 0 && (
        <button type="button" onClick={() => onFiltro("rodando")} className={cn(CONTADOR, alvo, "border-run/60 text-run")}>
          <span aria-hidden="true" className="inline-block size-2 rounded-full bg-run" />
          {rodando} rodando
        </button>
      )}
      {atrasados > 0 && (
        <button type="button" data-testid="atrasados" onClick={() => onFiltro("precisam")} className={cn(CONTADOR, alvo, "border-wait text-wait-text")}>
          <span aria-hidden="true" className="inline-block size-2 rounded-full bg-wait" />
          {atrasados} {atrasados === 1 ? "atrasado" : "atrasados"}
        </button>
      )}
      {contagem.precisam > 0 && (
        <button type="button" onClick={() => onFiltro("precisam")} className={cn(CONTADOR, alvo, "border-wait/60 text-wait-text")}>
          <span aria-hidden="true" className="inline-block size-2 rounded-full bg-wait" />
          {contagem.precisam} {contagem.precisam === 1 ? "pede você" : "pedem você"}
        </button>
      )}
      {contagem.falharam > 0 && (
        <button type="button" onClick={() => onFiltro("falharam")} className={cn(CONTADOR, alvo, "border-err/60 text-err")}>
          <span aria-hidden="true" className="inline-block size-2 rounded-full bg-err" />
          {contagem.falharam} {contagem.falharam === 1 ? "falhou" : "falharam"}
        </button>
      )}
    </div>
  );
}
