import { useCallback, useEffect, useRef, useState } from "react";
import type { GitState } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { haQuanto, mergeVerde, type DeployVisao } from "@/lib/deploy";
import { Button } from "./ui";

const RODANDO_MS = 5_000;
const PARADO_MS = 30_000;

/** Linha de estado: o que o dono precisa saber agora (No ar / andamento / incerto / falhou). */
function linhaEstado(v: DeployVisao, agora: number): { texto: string; tom: "ok" | "alerta" | "neutro" } | null {
  const u = v.ultima;
  if (u?.estado === "rodando") return { texto: `Deploy em andamento em ${u.alvo}…`, tom: "neutro" };
  if (u?.estado === "timeout" || u?.estado === "desconhecido") {
    return { texto: `Resultado incerto do último deploy (${u.estado === "timeout" ? "passou do tempo" : "o daemon reiniciou no meio"}): confira o alvo antes de repetir.`, tom: "alerta" };
  }
  if (u?.estado === "falhou") return { texto: `O último deploy falhou${u.codigo != null ? ` (código ${u.codigo})` : ""}${u.mensagem ? `: ${u.mensagem}` : ""}.`, tom: "alerta" };
  if (v.no_ar) {
    const quando = haQuanto(v.no_ar.em, agora);
    if (v.no_ar.saude === "falhou") return { texto: `Subiu o commit ${v.no_ar.commit} ${quando}, mas a checagem de saúde falhou: confira.`, tom: "alerta" };
    const saude = v.no_ar.saude === "ok" ? "saúde ok" : "sem checagem de saúde";
    return { texto: `No ar: commit ${v.no_ar.commit} ${quando}, ${saude}`, tom: "ok" };
  }
  return null;
}

export interface DeployCartaoViewProps {
  visao: DeployVisao;
  git: GitState | null | undefined;
  encerrada: boolean;
  agora: number;
  trabalhando?: boolean;
  erro?: string;
  onExecutar: () => void;
  onAutorizar: (automatico: boolean) => void;
}

/** Cartão de deploy (plano 181). Sem [deploy] no repo não aparece. O botão exige PR mergeado (checks ok ou sem checks, com aviso) e abre confirmação explícita antes de rodar; o automático só com checks ok. */
export function DeployCartaoView({ visao, git, encerrada, agora, trabalhando, erro, onExecutar, onAutorizar }: DeployCartaoViewProps) {
  const [confirmando, setConfirmando] = useState(false);
  if (!visao.configurado) {
    return visao.erro ? (
      <p data-testid="deploy-erro-config" className="border-b border-border px-5 py-1.5 text-[12px] text-aviso-texto">Deploy desligado: o [deploy] do worktree.toml é inválido ({visao.erro}).</p>
    ) : null;
  }
  const alvo = visao.alvo ?? "o alvo";
  const rodando = visao.ultima?.estado === "rodando";
  const travadaPorOutra = !!visao.trava && !visao.trava.propria;
  const linha = linhaEstado(visao, agora);
  const verde = mergeVerde(git);
  const podeDeploy = verde && !encerrada && !rodando && !travadaPorOutra;
  const automatico = !!visao.autorizacao?.automatico;
  const semChecks = git?.pr?.checks.state === "nenhum"; // plano 184: manual permite com aviso; o automático não dispara
  return (
    <div data-testid="deploy-cartao" className="flex flex-col gap-1.5 border-b border-border px-5 py-2 text-[12px]">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">Deploy · {alvo}</span>
        {linha && (
          <span data-testid="deploy-estado" data-tom={linha.tom} role={linha.tom === "alerta" ? "alert" : "status"} className={linha.tom === "alerta" ? "text-err" : linha.tom === "ok" ? "text-ok" : "text-muted-foreground"}>
            {linha.texto}
          </span>
        )}
        <span className="flex-1" />
        {travadaPorOutra && <span data-testid="deploy-trava" className="text-aviso-texto">O alvo está com a sessão {visao.trava!.sessao}.</span>}
        {!confirmando && (
          <Button
            data-testid="deploy-botao"
            variant="primary"
            className="min-h-[32px]"
            disabled={!podeDeploy || !!trabalhando}
            title={podeDeploy ? undefined : encerrada ? "Sessão encerrada" : !verde ? "Disponível depois do merge com checks verdes" : rodando ? "Já está rodando" : "O alvo está travado por outra sessão"}
            onClick={() => setConfirmando(true)}
          >
            Deploy
          </Button>
        )}
      </div>
      {confirmando && (
        <div data-testid="deploy-confirmar" role="alertdialog" aria-label="Confirmar deploy" className="flex flex-wrap items-center gap-2 rounded-md border border-border px-3 py-2">
          <span>Rodar deploy em {alvo}? Não dá para desfazer pelo Podium.</span>
          {semChecks && (
            <span data-testid="deploy-aviso-sem-checks" className="text-aviso-texto">
              Atenção: este PR foi mergeado sem checks (sem CI), então nada confirmou que o código passa nos testes.
            </span>
          )}
          <Button
            variant="primary"
            carregando={!!trabalhando}
            onClick={() => {
              setConfirmando(false);
              onExecutar();
            }}
          >
            Rodar deploy
          </Button>
          <Button onClick={() => setConfirmando(false)}>Cancelar</Button>
        </div>
      )}
      <label className="flex items-center gap-2 text-muted-foreground">
        <input
          data-testid="deploy-automatico"
          type="checkbox"
          checked={automatico}
          disabled={encerrada || !!trabalhando}
          onChange={(e) => onAutorizar(e.target.checked)}
        />
        <span>Deploy automático após merge verde nesta sessão (expira quando a sessão encerrar)</span>
      </label>
      {automatico && (
        <p data-testid="deploy-autorizacao" className="text-aviso-texto">
          Autorização ativa: o Podium vai rodar o deploy em {alvo} sozinho quando o PR desta sessão for mergeado com checks verdes.
        </p>
      )}
      {automatico && semChecks && (
        <p data-testid="deploy-sem-checks-automatico" className="text-aviso-texto">
          Este PR não tem checks: o deploy automático não dispara sozinho sem CI. Quando quiser subir, use o botão Deploy.
        </p>
      )}
      {erro && <p role="alert" data-testid="deploy-erro" className="text-err">{erro}</p>}
    </div>
  );
}

/** Lê o deploy da sessão (5 s enquanto roda, 30 s parado) e liga os botões ao daemon. */
export function DeployCartao({ cfg, sessionId, git, encerrada }: { cfg: DaemonConfig; sessionId: string; git: GitState | null | undefined; encerrada: boolean }) {
  const [visao, setVisao] = useState<DeployVisao | null>(null);
  const [erro, setErro] = useState("");
  const [trabalhando, setTrabalhando] = useState(false);
  const [agora, setAgora] = useState(() => Date.now());
  const vivo = useRef(true);

  const ler = useCallback(async () => {
    try {
      const v = await new Api(cfg).getDeploy(sessionId);
      if (!vivo.current) return;
      setVisao(v);
      setAgora(Date.now());
    } catch {
      // repo sem [deploy] (404) ou daemon antigo: o cartão simplesmente não aparece
      if (vivo.current) setVisao(null);
    }
  }, [cfg, sessionId]);

  const rodando = visao?.ultima?.estado === "rodando";
  useEffect(() => {
    vivo.current = true;
    void ler();
    const t = setInterval(() => void ler(), rodando ? RODANDO_MS : PARADO_MS);
    return () => {
      vivo.current = false;
      clearInterval(t);
    };
  }, [ler, rodando]);

  const agir = async (f: () => Promise<unknown>) => {
    setTrabalhando(true);
    setErro("");
    try {
      await f();
    } catch (e) {
      if (vivo.current) setErro((e as Error).message);
    } finally {
      if (vivo.current) setTrabalhando(false);
      await ler();
    }
  };

  if (!visao) return null;
  return (
    <DeployCartaoView
      visao={visao}
      git={git}
      encerrada={encerrada}
      agora={agora}
      trabalhando={trabalhando}
      erro={erro}
      onExecutar={() => void agir(() => new Api(cfg).executarDeploy(sessionId))}
      onAutorizar={(a) => void agir(() => new Api(cfg).autorizarDeploy(sessionId, a))}
    />
  );
}
