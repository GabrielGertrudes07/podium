import { useState } from "react";
import type { QueueItem } from "@contrato/types";
import type { FilaCarga } from "@/hooks/useQueue";
import type { Api } from "@/lib/api";
import type { ItensParaVoce } from "@/lib/paraVoce";
import type { FilaEstado } from "@/lib/queue";
import type { SessionMap } from "@/lib/sessions";
import { Button } from "./ui";
import { QueueView } from "./QueueView";
import { StatusDot } from "./StatusDot";

type ApiParaVoce = Pick<Api, "decideQueue" | "reiniciarDaemon"> & { salvarCredencial?: Api["salvarCredencial"] };

interface Props {
  itens: ItensParaVoce;
  fila: FilaEstado;
  carga: FilaCarga;
  message: string;
  sessions: SessionMap;
  api: ApiParaVoce;
  onDecided: (item: QueueItem) => void;
  onReload: () => void;
  onOpenSession: (id: string) => void;
  /** Relê o /v1/status depois de pedir o reinício. */
  onStatusReload: () => void;
}

/**
 * Aba "Para você" (plano 93): tudo o que espera o dono numa lista só: o aviso de reinício pendente, as sessões que precisam
 * dele e os pedidos da fila (reusa a própria fila, com lote e confirmação extra). Só lê o que a API já expõe.
 */
export function ParaVoce({ itens, fila, carga, message, sessions, api, onDecided, onReload, onOpenSession, onStatusReload }: Props) {
  const [reiniciando, setReiniciando] = useState(false);
  const [erro, setErro] = useState("");
  const vazio = carga === "ok" && itens.total === 0;

  async function reiniciar() {
    setErro("");
    setReiniciando(true);
    try {
      await api.reiniciarDaemon();
      onStatusReload();
    } catch (e) {
      setReiniciando(false);
      setErro((e as Error).message || "Não consegui reiniciar o daemon.");
      onStatusReload();
    }
  }

  return (
    <section aria-label="Para você" className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto">
      <div className="flex items-center gap-2">
        <h2 className="text-[15px] font-semibold">Para você</h2>
        <span data-testid="paravoce-contador" className="text-[12px] text-muted-foreground">
          {itens.total === 0 ? "nada esperando" : `${itens.total} ${itens.total === 1 ? "item espera" : "itens esperam"} você`}
        </span>
      </div>

      {itens.reinicioPendente && (
        <div role="status" data-testid="paravoce-reinicio" className="flex flex-wrap items-center gap-3 rounded-2xl border border-wait/60 bg-card px-4 py-3">
          <div className="min-w-0 flex-1">
            <div className="text-[13px] font-semibold">Reinício pendente</div>
            <p className="text-[12px] text-muted-foreground">
              Há uma versão nova do daemon instalada. Ela só vale depois de reiniciar; as sessões vivas voltam com resume.
              {itens.reinicioBloqueado && " Há sessão trabalhando agora: reiniciar perderia o turno dela."}
            </p>
            {erro && (
              <p role="alert" className="mt-1 text-[12px] text-err">
                {erro}
              </p>
            )}
          </div>
          <Button
            variant="primary"
            disabled={itens.reinicioBloqueado}
            carregando={reiniciando}
            title={itens.reinicioBloqueado ? "Espere as sessões ativas terminarem o turno" : undefined}
            onClick={() => void reiniciar()}
          >
            Reiniciar agora
          </Button>
        </div>
      )}

      {itens.sessoes.length > 0 && (
        <div data-testid="paravoce-sessoes" className="flex flex-col gap-2">
          <h3 className="text-[13px] font-semibold">Sessões esperando você</h3>
          <ul aria-label="Sessões esperando você" className="flex flex-col gap-2">
            {itens.sessoes.map((s) => (
              <li key={s.id} className="flex items-center gap-3 rounded-2xl border border-border bg-card px-4 py-2.5">
                <div className="min-w-0 flex-1">
                  <div className="truncate text-[13px] font-medium">{s.title}</div>
                  <StatusDot status={s.status} />
                </div>
                <Button onClick={() => onOpenSession(s.id)}>Abrir</Button>
              </li>
            ))}
          </ul>
        </div>
      )}

      {vazio && (
        <p data-testid="paravoce-vazio" className="rounded-2xl border border-dashed border-border p-6 text-center text-muted-foreground">
          Nada espera você agora. Pedidos, sessões que precisam de você e o aviso de reinício aparecem aqui.
        </p>
      )}

      {(carga !== "ok" || itens.pedidos.length > 0) && (
        <div className="flex min-h-[8rem] flex-col">
          <QueueView fila={fila} carga={carga} message={message} sessions={sessions} api={api} onDecided={onDecided} onReload={onReload} onOpenSession={onOpenSession} />
        </div>
      )}
    </section>
  );
}
