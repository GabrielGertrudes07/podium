import { useCallback, useEffect, useRef, useState } from "react";
import type { DaemonStatus } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { useIntervaloVisivel } from "./useIntervaloVisivel";

/** De quanto em quanto tempo o app relê se há versão nova do daemon esperando reinício. */
export const STATUS_POLL_MS = 30_000;

/** Plano 93: GET /v1/status ao abrir e a cada 30 s. Daemon antigo (sem a rota) ou fora do ar = null (sem aviso, sem erro na tela). */
export function useStatusDaemon(cfg: DaemonConfig) {
  const [status, setStatus] = useState<DaemonStatus | null>(null);
  const alive = useRef(true);

  const reload = useCallback(async () => {
    try {
      const s = await new Api(cfg).getStatusDaemon();
      if (alive.current) setStatus(s);
    } catch {
      if (alive.current) setStatus(null);
    }
  }, [cfg]);

  useEffect(() => {
    alive.current = true;
    void reload();
    return () => {
      alive.current = false;
    };
  }, [reload]);
  useIntervaloVisivel(() => void reload(), STATUS_POLL_MS);

  return { status, reload };
}
