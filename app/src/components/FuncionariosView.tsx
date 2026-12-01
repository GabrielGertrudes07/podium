import { useEffect, useRef, useState } from "react";
import type { Funcionario, FuncionarioExecucao, FuncionariosResumo } from "@contrato/types";
import type { FuncionariosCarga } from "@/hooks/useFuncionarios";
import { cn } from "@/lib/cn";
import { cronHumano } from "@/lib/cron-humano";
import { formatUsd } from "@/lib/format";
import { atrasado, erroDeExecutar, quandoSP, ROTULO_ESTADO_FUNC, ROTULO_EXEC, tomExec } from "@/lib/funcionarios";
import { Badge, Button } from "./ui";
import { FuncionarioDetalhe, type FuncionariosApi } from "./FuncionarioDetalhe";

interface Props {
  lista: Funcionario[];
  resumo: FuncionariosResumo | null;
  carga: FuncionariosCarga;
  message: string;
  api: FuncionariosApi;
  /** Soma a cada evento `funcionario.*`: o detalhe aberto refaz histórico e caderno. */
  tick?: number;
  onReload: () => void;
  onAtualizado: (f: Funcionario) => void;
  onOpenSession?: (id: string) => void;
  /** Celular: só ler, executar e pausar (a borda recusa o resto; a tela nem mostra). */
  celular?: boolean;
}

const COR_TOM = { ok: "border-run/60 text-run", neutro: "", aviso: "border-wait/60 text-wait-text", erro: "border-err/60 text-err" } as const;

export function FuncionariosView(p: Props) {
  const [aberto, setAberto] = useState<string | null>(null);
  const f = aberto ? p.lista.find((x) => x.id === aberto) : undefined;
  if (p.carga === "carregando") return <p className="text-muted-foreground">Carregando os funcionários…</p>;
  if (p.carga === "erro")
    return (
      <div role="alert" className="flex items-center gap-2 rounded-2xl border border-err/60 p-3 text-err">
        <span>{p.message}</span>
        <Button onClick={p.onReload}>Tentar de novo</Button>
      </div>
    );
  if (f)
    return <FuncionarioDetalhe f={f} api={p.api} tick={p.tick ?? 0} celular={p.celular} onVoltar={() => setAberto(null)} onAtualizado={p.onAtualizado} onReload={p.onReload} onOpenSession={p.onOpenSession} />;
  return <Lista {...p} onAbrir={setAberto} />;
}

function Lista({ tick, lista, resumo, api, celular, onAbrir, onAtualizado, onReload }: Props & { onAbrir: (id: string) => void }) {
  const visiveis = lista.filter((f) => f.estado !== "aposentado");
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto">
      {resumo && <Topo resumo={resumo} />}
      {visiveis.length === 0 ? (
        <p data-testid="funcionarios-vazio" className="rounded-2xl border border-dashed border-border p-4 text-center text-muted-foreground">
          Nenhum funcionário ainda. Um funcionário roda sozinho na agenda que você definir e entrega o resultado aqui.
        </p>
      ) : (
        <ul aria-label="Funcionários" className="flex flex-col gap-3">
          {visiveis.map((f) => (
            <li key={f.id}>
              <Linha tick={tick ?? 0} f={f} api={api} celular={celular} onAbrir={() => onAbrir(f.id)} onAtualizado={onAtualizado} onReload={onReload} />
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function Topo({ resumo }: { resumo: FuncionariosResumo }) {
  const teto = resumo.teto_global_mes_usd;
  const estourou = teto > 0 && resumo.gasto_mes_usd >= teto;
  return (
    <div data-testid="funcionarios-topo" className="flex flex-wrap items-center gap-2 rounded-2xl border border-border bg-card px-3 py-2 text-[13px]">
      <span title="Gasto de todos os funcionários no mês × teto global">
        Gasto do mês <strong className={cn(estourou && "text-err")}>{formatUsd(resumo.gasto_mes_usd)}</strong> {teto > 0 ? `de ${formatUsd(teto)}` : "(sem teto global)"}
      </span>
      <span className="flex-1" />
      {resumo.rodando > 0 && <Badge>{resumo.rodando} rodando</Badge>}
      {resumo.atrasados > 0 && (
        <Badge data-testid="atrasados" className="border-wait text-wait-text">
          {resumo.atrasados} {resumo.atrasados === 1 ? "atrasado" : "atrasados"}
        </Badge>
      )}
    </div>
  );
}

function Linha({ tick, f, api, celular, onAbrir, onAtualizado, onReload }: { tick: number; f: Funcionario; api: FuncionariosApi; celular?: boolean; onAbrir: () => void; onAtualizado: (f: Funcionario) => void; onReload: () => void }) {
  const [ult, setUlt] = useState<FuncionarioExecucao | null>(null);
  const [msg, setMsg] = useState("");
  const chave = useRef(crypto.randomUUID());
  const ligado = f.estado === "ativo";
  const alternavel = f.estado === "ativo" || f.estado === "pausado";

  // último estado: busca a execução mais recente só para o selo (a lista não traz); refaz a cada evento
  useEffect(() => {
    let vivo = true;
    api.execucoesFuncionario(f.id, undefined, 1).then((r) => vivo && setUlt(r.execucoes[0] ?? null)).catch(() => undefined);
    return () => {
      vivo = false;
    };
  }, [api, f.id, tick]);

  async function executar() {
    setMsg("");
    try {
      await api.executarFuncionario(f.id, chave.current);
      chave.current = crypto.randomUUID(); // aceita: o próximo clique é outra execução
      onReload();
    } catch (e) {
      setMsg(erroDeExecutar(e));
    }
  }
  async function alternar() {
    setMsg("");
    try {
      onAtualizado(await api.estadoFuncionario(f.id, ligado ? "pausado" : "ativo"));
    } catch (e) {
      setMsg((e as Error).message || "Não consegui mudar o estado.");
    }
  }
  const atras = atrasado(f);
  return (
    <article data-testid={`funcionario-${f.id}`} className={cn("flex flex-col gap-2 rounded-2xl border bg-card p-3", atras ? "border-wait" : "border-border")}>
      <header className="flex flex-wrap items-center gap-2">
        <button type="button" onClick={onAbrir} className="min-h-[32px] text-left font-semibold hover:underline">
          {f.nome}
        </button>
        {f.papel && <span className="text-[12px] text-muted-foreground">{f.papel}</span>}
        <span className="flex-1" />
        {atras && <Badge className="border-wait text-wait-text">atrasado</Badge>}
        {f.estado !== "ativo" && <Badge>{ROTULO_ESTADO_FUNC[f.estado]}</Badge>}
        {ult && <Badge data-testid="ultimo-estado" className={COR_TOM[tomExec(ult.estado)]}>{ROTULO_EXEC[ult.estado]}</Badge>}
      </header>
      <p className="text-[13px] text-muted-foreground">
        {cronHumano(f.agenda_cron)}
        {f.estado === "ativo" && f.proxima_execucao && ` · próxima ${quandoSP(f.proxima_execucao)}`}
        {f.teto_mes_usd > 0 && ` · teto do mês ${formatUsd(f.teto_mes_usd)}`}
      </p>
      <div className="flex flex-wrap items-center gap-2">
        {alternavel && (
          <button
            type="button"
            role="switch"
            aria-checked={ligado}
            aria-label={ligado ? `Pausar ${f.nome}` : `Ativar ${f.nome}`}
            onClick={() => void alternar()}
            className={cn("min-h-[32px] rounded-full border px-3 text-[12px] font-medium", ligado ? "border-run/60 text-run" : "border-border text-muted-foreground")}
          >
            {ligado ? "Ativo" : "Pausado"}
          </button>
        )}
        {f.estado !== "aposentado" && <Button onClick={() => void executar()} className={celular ? "min-h-[44px]" : undefined}>Executar agora</Button>}
        {msg && <span role="alert" className="text-[12px] text-err">{msg}</span>}
      </div>
    </article>
  );
}
