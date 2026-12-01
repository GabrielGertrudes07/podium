import { useCallback, useEffect, useRef, useState } from "react";
import type { RotationInfo, SessionBudget } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { orcamentoValido } from "@/components/NewSessionDialog";
import { cn } from "@/lib/cn";
import { textoOrcamento } from "@/lib/consumo";
import { formatTokens, formatUsd } from "@/lib/format";
import { Button } from "./ui";

/**
 * Orçamento e rotação por contexto de uma sessão (plano 59A), no painel de custo. O dono define, troca ou tira o
 * orçamento; a rotação mostra o estado do arquivo de estado e o prompt de retomada para a sessão nova.
 * Daemon antigo (rota 404/501): não mostra nada.
 */
export function OrcamentoSessao({ cfg, sessionId, custoUsd, contextTokens, encerrada }: { cfg: DaemonConfig; sessionId: string; custoUsd: number; contextTokens: number; encerrada: boolean }) {
  const [orc, setOrc] = useState<SessionBudget | null>(null);
  const [rot, setRot] = useState<RotationInfo | null>(null);
  const [indisponivel, setIndisponivel] = useState(false);
  const [texto, setTexto] = useState("");
  const [gravando, setGravando] = useState(false);
  const [erro, setErro] = useState("");
  const [copiado, setCopiado] = useState(false);
  const vivo = useRef(true);

  const tratar = useCallback((e: unknown) => {
    if (e instanceof ApiError && (e.status === 404 || e.status === 501)) setIndisponivel(true);
    else setErro((e as Error).message || "Não consegui falar com o daemon.");
  }, []);

  // Relê quando o gasto ou o contexto mudam (a rota é local e barata; o estado vem sempre do daemon).
  useEffect(() => {
    let ativo = true; // por execução: uma resposta de sessão/leitura antiga nunca sobrescreve a atual
    const api = new Api(cfg);
    api.getOrcamento(sessionId).then((r) => { if (ativo) { setOrc(r); setErro(""); } }).catch((e) => ativo && tratar(e));
    api.getRotacao(sessionId).then((r) => ativo && setRot(r)).catch((e) => ativo && tratar(e));
    return () => {
      ativo = false;
    };
  }, [cfg, sessionId, custoUsd, contextTokens, tratar]);
  useEffect(() => {
    vivo.current = true;
    return () => {
      vivo.current = false;
    };
  }, []);

  async function gravar(fn: () => Promise<SessionBudget>) {
    setGravando(true);
    setErro("");
    try {
      const r = await fn();
      if (vivo.current) {
        setOrc(r);
        setTexto("");
      }
    } catch (e) {
      if (vivo.current) tratar(e);
    } finally {
      if (vivo.current) setGravando(false);
    }
  }

  if (indisponivel) return null;
  if (!orc && !rot) return null;
  const novo = orcamentoValido(texto);
  const sem = !orc || orc.state === "sem_orcamento";
  return (
    <section aria-label="Orçamento e rotação" data-testid="orcamento-sessao" className="mb-4 rounded-2xl border border-border p-3">
      <h3 className="m-0 mb-2 text-[11px] font-medium uppercase tracking-wider text-muted-foreground">Orçamento</h3>
      {orc && (
        <p data-testid="orcamento-estado" data-estado={orc.state} className={cn("m-0 mb-2 text-[13px]", orc.state === "esgotado" ? "text-err" : orc.state === "aviso" ? "text-wait-text" : "text-foreground")}>
          {sem ? "Sem orçamento. " : `${formatUsd(orc.used_usd)} de ${formatUsd(orc.budget_usd ?? 0)}: `}
          {textoOrcamento(orc.state, orc.pct)}
          {!sem && orc.state === "esgotado" && ". A sessão foi mandada parar no fim do turno; subir o orçamento a libera."}
        </p>
      )}
      {!encerrada && (
        <div className="flex flex-wrap items-center gap-2">
          <label className="text-[12px] text-muted-foreground">
            <span className="sr-only">Novo orçamento em dólares</span>
            <input
              value={texto}
              onChange={(e) => setTexto(e.target.value)}
              inputMode="decimal"
              placeholder={sem ? "US$ ex.: 5" : "novo valor em US$"}
              aria-label="Novo orçamento em dólares"
              className="h-9 w-36 rounded-full border border-border bg-muted px-4 text-foreground placeholder:text-muted-foreground"
            />
          </label>
          <Button variant="primary" disabled={novo === null || gravando} onClick={() => novo !== null && void gravar(() => new Api(cfg).setOrcamento(sessionId, novo))}>
            {sem ? "Definir" : "Trocar"}
          </Button>
          {!sem && (
            <Button disabled={gravando} onClick={() => void gravar(() => new Api(cfg).tirarOrcamento(sessionId))}>
              Tirar orçamento
            </Button>
          )}
        </div>
      )}
      {erro && <p role="alert" className="mt-2 text-[12px] text-err">{erro}</p>}

      {rot && (
        <div data-testid="rotacao-sessao" data-estado={rot.state} className="mt-3 border-t border-border pt-3 text-[13px]">
          <h3 className="m-0 mb-1 text-[11px] font-medium uppercase tracking-wider text-muted-foreground">Rotação por contexto</h3>
          <p className="m-0">
            Contexto {formatTokens(rot.context_tokens)} de {formatTokens(rot.ceiling)} (teto de rotação):{" "}
            {rot.state === "ok" ? "abaixo do teto." : rot.state === "avisada" ? "passou do teto; a sessão foi avisada para gravar o estado e parar." : "estado gravado, pronta para uma sessão nova."}
          </p>
          {rot.state !== "ok" && (
            <>
              <p className="m-0 mt-1 break-all text-[12px] text-muted-foreground">
                Arquivo de estado: <code>{rot.handover_path}</code>
                {rot.handover_exists ? ` (${rot.handover_bytes} bytes)` : " (ainda não gravado)"}
              </p>
              <div className="mt-2">
                <Button
                  onClick={() => {
                    void navigator.clipboard?.writeText(rot.resume_prompt).then(() => setCopiado(true)).catch(() => undefined);
                  }}
                >
                  {copiado ? "Prompt copiado" : "Copiar prompt de retomada"}
                </Button>
              </div>
            </>
          )}
        </div>
      )}
    </section>
  );
}
