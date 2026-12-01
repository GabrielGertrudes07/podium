import { useCallback, useEffect, useRef, useState } from "react";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";

export type RetomadaFase = "carregando" | "ligada" | "desligada" | "gravando" | "indisponivel" | "erro";

export interface RetomadaVista {
  fase: RetomadaFase;
  erro: string;
}

/** Chave "Retomada automática" (plano 42): lê o desejo ao abrir; `alternar` grava no daemon. */
export function useRetomadaAuto(cfg: DaemonConfig) {
  const [ligado, setLigado] = useState<boolean | null>(null);
  const [gravando, setGravando] = useState(false);
  const [indisponivel, setIndisponivel] = useState(false);
  const [erro, setErro] = useState("");
  const alive = useRef(true);

  const tratar = useCallback((e: unknown) => {
    // Daemon antigo (ainda não reiniciado): a rota não existe. Não é erro do dono.
    if (e instanceof ApiError && (e.status === 404 || e.status === 501)) setIndisponivel(true);
    else setErro((e as Error).message || "Não consegui falar com o daemon.");
  }, []);

  useEffect(() => {
    alive.current = true;
    new Api(cfg)
      .getRetomadaAuto()
      .then((r) => alive.current && setLigado(r.ligado))
      .catch((e) => alive.current && tratar(e));
    return () => {
      alive.current = false;
    };
  }, [cfg, tratar]);

  const alternar = useCallback(
    async (ligar: boolean) => {
      setGravando(true);
      try {
        const r = await new Api(cfg).setRetomadaAuto(ligar);
        if (alive.current) {
          setLigado(r.ligado);
          setErro("");
        }
      } catch (e) {
        if (alive.current) tratar(e);
      } finally {
        if (alive.current) setGravando(false);
      }
    },
    [cfg, tratar],
  );

  const fase: RetomadaFase = indisponivel ? "indisponivel" : gravando ? "gravando" : erro ? "erro" : ligado === null ? "carregando" : ligado ? "ligada" : "desligada";
  return { fase, erro, alternar, ligado };
}
