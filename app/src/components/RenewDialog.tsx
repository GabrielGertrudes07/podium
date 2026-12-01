import { useCallback, useEffect, useRef, useState } from "react";
import type { HistoryItem, PreviewResponse, Session } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { useAccounts } from "@/hooks/useAccounts";
import { motivoIncompativel } from "@/lib/accounts";
import { RESUMO_MAX } from "@/lib/historico";
import { formatUsd } from "@/lib/format";
import { cn } from "@/lib/cn";
import { Modal } from "./Modal";
import { Button } from "./ui";

interface Props {
  cfg: DaemonConfig;
  item: HistoryItem;
  onClose: () => void;
  onRenewed: (s: Session) => void;
}

/**
 * Renovar: o dono revisa e edita o resumo ANTES de qualquer sessão nascer. Abrir a sessão nova só acontece no clique
 * em "Abrir sessão nova" (nunca ao abrir o diálogo, nunca por Esc/fora). O texto enviado é o que está no campo.
 */
export function RenewDialog({ cfg, item, onClose, onRenewed }: Props) {
  const { items: contas, state: estadoContas, message: msgContas, reload: recarregaContas } = useAccounts(cfg, true);
  const [prev, setPrev] = useState<PreviewResponse | null>(null);
  const [carga, setCarga] = useState<"carregando" | "ok" | "erro">("carregando");
  const [msgPreview, setMsgPreview] = useState("");
  const [texto, setTexto] = useState("");
  const [conta, setConta] = useState(""); // "" = ainda não escolhida; o padrão é a da sessão antiga, sem sugerir outra
  const [contaTocada, setContaTocada] = useState(false);
  const [reparentar, setReparentar] = useState(false);
  const [enviando, setEnviando] = useState(false);
  const [erro, setErro] = useState("");
  // Uma chave por abertura do diálogo: duplo clique ou nova tentativa depois de erro de rede não abre duas sessões.
  // Erro definitivo (400/409/429…): a próxima tentativa pode ter corpo diferente, então leva chave nova.
  const chave = useRef(crypto.randomUUID());
  const campoTexto = useRef<HTMLTextAreaElement>(null);
  const vivo = useRef(true);

  const gerar = useCallback(async () => {
    setCarga("carregando");
    setMsgPreview("");
    try {
      const r = await new Api(cfg).renewPreview(item.session_id);
      if (!vivo.current) return;
      setPrev(r);
      setTexto(r.summary);
      setCarga("ok");
    } catch (e) {
      if (!vivo.current) return;
      const err = e as ApiError;
      setMsgPreview(err.code === "session_busy" ? "A sessão está ocupada agora. Tente de novo em instantes." : err.message || "Não consegui gerar o resumo.");
      setCarga("erro");
    }
  }, [cfg, item.session_id]);

  useEffect(() => {
    vivo.current = true;
    void gerar();
    return () => {
      vivo.current = false;
    };
  }, [gerar]);

  // Conta padrão: a da sessão antiga, se existir e servir ao agente. Nunca escolhe outra sozinho.
  useEffect(() => {
    if (contaTocada || conta !== "") return;
    const antiga = contas.find((c) => c.id === item.account);
    if (antiga && !motivoIncompativel(antiga, item.agent)) setConta(antiga.id);
  }, [contas, contaTocada, conta, item.account, item.agent]);

  const tamanho = [...texto].length;
  const longo = tamanho > RESUMO_MAX;
  const vazio = texto.trim() === "";
  const pronto = carga === "ok" && !vazio && !longo && conta !== "" && !enviando;

  async function abrir() {
    if (!pronto) return;
    setEnviando(true);
    setErro("");
    try {
      const s = await new Api(cfg).renew(
        item.session_id,
        { summary: texto, account: conta, ...(item.orchestrator && reparentar ? { reparent_children: true } : {}) },
        chave.current,
      );
      onRenewed(s);
    } catch (e) {
      const err = e as ApiError;
      // 4xx = recusa definitiva (nada foi criado): chave nova. Rede e 5xx: pode ter criado, a mesma chave evita duplicar.
      if (err.status >= 400 && err.status < 500) chave.current = crypto.randomUUID();
      setErro(
        err.code === "session_busy"
          ? "A sessão antiga está ocupada agora (outra operação em andamento). Espere um instante e tente de novo."
          : err.status === 429
            ? `${err.message} Escolha outra conta ou espere a cota renovar.`
            : err.status === 0
              ? "Não consegui falar com o daemon. Tente de novo."
              : err.message || "Não consegui abrir a sessão nova.",
      );
      setEnviando(false);
    }
  }

  return (
    <Modal
      tamanho="md"
      bloqueado={enviando}
      titulo={`Renovar: ${item.title}`}
      descricao="A sessão nova começa limpa, só com o resumo abaixo. Revise antes de abrir: nada abre até você clicar em “Abrir sessão nova”."
      onClose={onClose}
      esquerda={
        <Button onClick={onClose} disabled={enviando}>
          Cancelar
        </Button>
      }
      direita={
        <Button variant="primary" onClick={() => void abrir()} disabled={!pronto}>
          {enviando ? "Abrindo…" : "Abrir sessão nova"}
        </Button>
      }
    >
      <div className="mb-3">
        <div className="mb-1 flex items-center gap-2 text-[12px]">
          <label htmlFor="rn-resumo" className="text-muted-foreground">
            Resumo (você pode editar)
          </label>
          {carga === "ok" && prev && (
            <>
              <span className="rounded-full border border-border px-2 text-[11px] text-muted-foreground">{prev.source === "agent" ? "Resumo do agente" : "Gerado sem agente"}</span>
              <span className="text-[11px] text-muted-foreground">{prev.cached ? "em cache, sem novo gasto" : `custo ${formatUsd(prev.cost_usd)}`}</span>
            </>
          )}
        </div>
        {carga === "carregando" && (
          <p role="status" className="rounded-2xl border border-border p-3 text-muted-foreground">
            Gerando o resumo…
          </p>
        )}
        {carga === "erro" && (
          <p role="alert" className="flex items-center gap-3 rounded-2xl border border-err/50 bg-err/10 px-4 py-2 text-err">
            <span className="min-w-0 flex-1">{msgPreview}</span>
            <Button variant="ghost" onClick={() => void gerar()}>
              Tentar de novo
            </Button>
          </p>
        )}
        {carga === "ok" && (
          <>
            <textarea
              id="rn-resumo"
              ref={campoTexto}
              value={texto}
              onChange={(e) => setTexto(e.target.value)}
              disabled={enviando}
              rows={6}
              aria-invalid={vazio || longo || undefined}
              aria-describedby="rn-contador"
              className="w-full resize-y rounded-2xl border border-border bg-muted p-3 text-foreground"
            />
            <p id="rn-contador" className={cn("text-[11px]", longo || vazio ? "text-err" : "text-muted-foreground")}>
              {vazio ? "O resumo não pode ficar vazio." : longo ? `Resumo grande demais: ${tamanho} de ${RESUMO_MAX} caracteres.` : `${tamanho} de ${RESUMO_MAX} caracteres`}
            </p>
          </>
        )}
      </div>

      <fieldset className="mb-3">
        <legend className="mb-1 text-[12px] text-muted-foreground">Conta da sessão nova</legend>
        {estadoContas === "carregando" && (
          <p role="status" className="text-muted-foreground">
            Consultando as contas…
          </p>
        )}
        {estadoContas === "erro" && (
          <p role="alert" className="text-err">
            {msgContas}{" "}
            <Button variant="ghost" onClick={() => void recarregaContas()}>
              Tentar de novo
            </Button>
          </p>
        )}
        <div role="radiogroup" aria-label="Conta" className="flex flex-col gap-1.5">
          {contas.map((a) => {
            const motivo = motivoIncompativel(a, item.agent);
            const on = conta === a.id;
            return (
              <button
                key={a.id}
                type="button"
                role="radio"
                aria-checked={on}
                disabled={motivo !== "" || enviando}
                onClick={() => {
                  setContaTocada(true);
                  setConta(a.id);
                }}
                className={cn(
                  "flex min-h-9 flex-col items-start gap-0.5 rounded-2xl border px-3 py-1.5 text-left",
                  on ? "border-primary bg-primary/10" : "border-border hover:bg-muted/60",
                  motivo !== "" && "opacity-50",
                )}
              >
                <span className="font-medium">
                  {a.name}
                  {a.id === item.account && <span className="ml-1 text-[11px] font-normal text-muted-foreground">(a da sessão antiga)</span>}
                </span>
                {motivo && <span className="text-[11px] text-muted-foreground">{motivo}</span>}
              </button>
            );
          })}
        </div>
      </fieldset>

      {item.orchestrator && (
        <label className="mb-3 flex min-h-9 items-start gap-2">
          <input type="checkbox" checked={reparentar} onChange={(e) => setReparentar(e.target.checked)} disabled={enviando} className="mt-1" />
          <span>
            Mover as executoras vivas para a sessão nova
            <span className="block text-[11px] text-muted-foreground">Desmarcado por padrão. Tudo ou nada, respeitando o limite de executoras.</span>
          </span>
        </label>
      )}

      {erro && (
        <p role="alert" className="mb-3 text-err">
          {erro}
        </p>
      )}
    </Modal>
  );
}
