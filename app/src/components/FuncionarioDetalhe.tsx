import { useCallback, useEffect, useRef, useState } from "react";
import type { Funcionario, FuncionarioCaderno, FuncionarioExecucao, FuncionarioExecucoes } from "@contrato/types";
import type { Api } from "@/lib/api";
import { erroDeExecutar, ROTULO_ESTADO_FUNC } from "@/lib/funcionarios";
import { ROTULO_TIPO } from "@/lib/funcionarioForm";
import { Badge, Button } from "./ui";
import { FuncionarioHistorico } from "./FuncionarioHistorico";
import type { MetricaAgente } from "./agentes/tipos";
import { AvatarFuncionario } from "./funcionarios/AvatarFuncionario";
import { CadernoAgente } from "./funcionarios/CadernoAgente";
import { alertaTeto } from "./funcionarios/detalhe";
import { DetalhesTecnicos } from "./funcionarios/DetalhesTecnicos";
import { FuncionarioForm } from "./funcionarios/FuncionarioForm";
import { TopoAgente } from "./funcionarios/TopoAgente";
import { ZonaDePerigo } from "./funcionarios/ZonaDePerigo";

export type FuncionariosApi = Pick<
  Api,
  | "criarFuncionario"
  | "listAccounts"
  | "execucoesFuncionario"
  | "execucaoFuncionario"
  | "passosExecucaoFuncionario"
  | "executarFuncionario"
  | "estadoFuncionario"
  | "editarFuncionario"
  | "esquecerEstadoFuncionario"
  | "cadernoFuncionario"
  | "notasFuncionario"
  | "conversarFuncionario"
>;

export type { FuncionarioExecucoes };

interface Props {
  f: Funcionario;
  api: FuncionariosApi;
  tick: number;
  /** Métricas da janela (GET /v1/funcionarios/metricas). Ausente: o topo mostra só o que o histórico traz. */
  metrica?: MetricaAgente;
  celular?: boolean;
  onVoltar: () => void;
  onAtualizado: (f: Funcionario) => void;
  onReload: () => void;
  onOpenSession?: (id: string) => void;
}

const DICA_TESTAR = "Roda agora como teste: não dispara agentes encadeados, não conta como falha seguida nem pausa por teto. Avisa e anota como uma execução normal.";

/**
 * Detalhe de um agente (plano 263). Ordem: o essencial (último resultado, próxima, custo, saúde) → caderno → histórico → detalhes
 * técnicos recolhidos → zona de perigo. Uma ação cheia por vez: Executar agora (ou Testar, no rascunho).
 */
export function FuncionarioDetalhe({ f, api, tick, metrica, celular, onVoltar, onAtualizado, onReload, onOpenSession }: Props) {
  const [msg, setMsg] = useState("");
  const [editando, setEditando] = useState<false | "tudo" | "teto">(false);
  const [ocupado, setOcupado] = useState<"executar" | "testar" | "estado" | null>(null);
  const [execucoes, setExecucoes] = useState<FuncionarioExecucao[] | null | undefined>(undefined);
  const caderno = useCaderno(api, f.id, tick);
  const chave = useRef(crypto.randomUUID());
  const ligado = f.estado === "ativo";
  const aposentado = f.estado === "aposentado";
  const rascunho = f.estado === "rascunho";
  const alerta = alertaTeto(f);

  async function executar(teste: boolean) {
    setMsg("");
    setOcupado(teste ? "testar" : "executar");
    try {
      await api.executarFuncionario(f.id, chave.current, teste);
      chave.current = crypto.randomUUID();
      onReload();
      setMsg(teste ? "Teste iniciado. O resultado aparece no histórico." : "Execução iniciada. O resultado aparece no histórico.");
    } catch (e) {
      setMsg(erroDeExecutar(e));
    } finally {
      setOcupado(null);
    }
  }
  async function mudarEstado(estado: "ativo" | "pausado") {
    setMsg("");
    setOcupado("estado");
    try {
      onAtualizado(await api.estadoFuncionario(f.id, estado));
      setMsg(estado === "ativo" ? "Ativo: roda na agenda." : "Pausado: não roda até você retomar.");
    } catch (e) {
      setMsg((e as Error).message || "Não consegui mudar o estado.");
    } finally {
      setOcupado(null);
    }
  }
  const alto = celular ? "min-h-[44px]" : undefined;
  const botaoExecutar = !aposentado && !rascunho && (
    <Button className={alto} variant="primary" carregando={ocupado === "executar"} disabled={ocupado !== null} onClick={() => void executar(false)}>Executar agora</Button>
  );
  const botaoTestar = !celular && !aposentado && (
    <Button className={alto} variant={rascunho ? "primary" : "ghost"} title={DICA_TESTAR} carregando={ocupado === "testar"} disabled={ocupado !== null} onClick={() => void executar(true)}>Testar</Button>
  );

  return (
    <section aria-label={`Agente ${f.nome}`} className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto">
      <header className="flex flex-wrap items-center gap-2">
        <Button variant="ghost" onClick={onVoltar} aria-label="Voltar para a lista" className={alto}>← Agentes</Button>
        <AvatarFuncionario f={f} tamanho={celular ? 36 : 32} />
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="m-0 text-[16px] font-semibold">{f.nome}</h2>
            <Badge>{ROTULO_ESTADO_FUNC[f.estado]}</Badge>
          </div>
          <p className="m-0 truncate text-[12px] text-muted-foreground">{[ROTULO_TIPO[f.tipo], f.papel].filter(Boolean).join(" · ")}</p>
        </div>
        <span className="flex-1" />
        {(f.estado === "ativo" || f.estado === "pausado") && (
          <Button className={alto} carregando={ocupado === "estado"} onClick={() => void mudarEstado(ligado ? "pausado" : "ativo")}>{ligado ? "Pausar" : "Retomar"}</Button>
        )}
        {rascunho && <Button className={alto} carregando={ocupado === "estado"} onClick={() => void mudarEstado("ativo")}>Ativar</Button>}
        {!celular && !aposentado && <Button onClick={() => setEditando("tudo")}>Editar</Button>}
        {botaoTestar}
        {botaoExecutar}
      </header>
      {rascunho && <p className="rounded-xl border border-border p-2 text-[12px] text-muted-foreground">Rascunho: ainda não roda na agenda. Use Testar para ver o que ele entrega e Ativar quando estiver bom.</p>}
      {msg && <p role="status" className="text-[12px] text-muted-foreground">{msg}</p>}
      {f.motivo_pausa && <p className="rounded-xl border border-aviso-borda p-2 text-[12px] text-aviso-texto">Pausado: {f.motivo_pausa}</p>}
      {alerta && (
        <div data-testid="alerta-teto" className="flex flex-wrap items-center gap-2 rounded-xl border border-aviso-borda px-3 py-2 text-[13px] text-aviso-texto">
          <span aria-hidden="true">⚠</span>
          <p className="m-0 min-w-0 flex-1"><strong>{alerta.titulo}</strong> {alerta.texto}</p>
          {!celular && <Button onClick={() => setEditando("teto")}>Definir teto</Button>}
        </div>
      )}

      <TopoAgente f={f} execucoes={execucoes} metrica={metrica} api={api} />

      <CadernoAgente f={f} c={caderno.c} api={api} somenteLeitura={celular || aposentado} onNotasSalvas={(notas) => caderno.set((c) => (c ? { ...c, notas } : c))} />

      <FuncionarioHistorico
        f={f}
        api={api}
        tick={tick}
        celular={celular}
        onOpenSession={onOpenSession}
        onPrimeiraPagina={setExecucoes}
        acaoVazio={
          aposentado ? undefined : rascunho ? (
            !celular && <Button disabled={ocupado !== null} onClick={() => void executar(true)}>Fazer o primeiro teste</Button>
          ) : (
            <Button className={alto} disabled={ocupado !== null} onClick={() => void executar(false)}>Executar pela primeira vez</Button>
          )
        }
      />

      {!celular && <DetalhesTecnicos f={f} cursor={caderno.c?.cursor} />}

      {!celular && !aposentado && (
        <ZonaDePerigo
          f={f}
          cursor={caderno.c?.cursor}
          api={api}
          onEsquecido={() => {
            caderno.recarregar();
            setMsg("Pronto: na próxima execução ele recomeça do início.");
          }}
          onAposentado={(n) => {
            onAtualizado(n);
            onVoltar();
          }}
        />
      )}
      {editando && (
        <FuncionarioForm
          api={api}
          f={f}
          focar={editando === "teto" ? "teto" : undefined}
          onClose={() => setEditando(false)}
          onSalvo={(n) => {
            onAtualizado(n);
            setEditando(false);
            setMsg("Salvo. Vale a partir da próxima execução.");
          }}
        />
      )}
    </section>
  );
}

/** Caderno do agente, refeito a cada evento (`tick`). `undefined` = carregando; `null` = falhou. */
function useCaderno(api: Pick<Api, "cadernoFuncionario">, id: string, tick: number) {
  const [c, set] = useState<FuncionarioCaderno | null | undefined>(undefined);
  const [n, setN] = useState(0);
  useEffect(() => {
    let vivo = true;
    api
      .cadernoFuncionario(id)
      .then((r) => vivo && set(r))
      .catch(() => vivo && set((x) => x ?? null));
    return () => {
      vivo = false;
    };
  }, [api, id, tick, n]);
  const recarregar = useCallback(() => setN((x) => x + 1), []);
  return { c, set, recarregar };
}

export type { FuncionarioExecucao };
