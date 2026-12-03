import { useState } from "react";
import type { DaemonStatus, Session } from "@contrato/types";
import type { Api } from "@/lib/api";
import { Button } from "./ui";

/**
 * Plano 285: o aviso de reinício pendente (antes na aba Para você) na faixa do topo. Há binário novo instalado; ele só vale depois de
 * reiniciar. O botão fica travado se há sessão trabalhando (o bloqueio vem da lista ao vivo E do status do daemon: vale o mais cauteloso).
 */
export function FaixaReinicioPendente({ status, sessoes, api, onStatusReload, className = "mx-4 mt-3" }: {
  status: DaemonStatus | null;
  sessoes: Session[];
  api: Pick<Api, "reiniciarDaemon">;
  onStatusReload: () => void;
  className?: string;
}) {
  const [reiniciando, setReiniciando] = useState(false);
  const [erro, setErro] = useState("");
  if (!status?.restart_pending) return null;
  const bloqueado = sessoes.some((s) => s.status === "ativa") || !!status.restart_blocked;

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
    <div role="status" data-testid="faixa-reinicio-pendente" className={`${className} flex flex-wrap items-center gap-3 rounded-xl border border-aviso-borda bg-aviso px-4 py-2`}>
      <div className="min-w-0 flex-1 text-aviso-texto">
        <div className="text-[13px] font-semibold">Reinício pendente</div>
        <p className="text-[12px]">
          Há uma versão nova do daemon instalada. Ela só vale depois de reiniciar; as sessões vivas voltam com resume.
          {bloqueado && " Há sessão trabalhando agora: reiniciar perderia o turno dela."}
        </p>
        {erro && (
          <p role="alert" className="mt-1 text-[12px] text-err">
            {erro}
          </p>
        )}
      </div>
      <Button variant="primary" disabled={bloqueado} carregando={reiniciando} title={bloqueado ? "Espere as sessões ativas terminarem o turno" : undefined} onClick={() => void reiniciar()}>
        Reiniciar agora
      </Button>
    </div>
  );
}
