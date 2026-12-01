import { useCallback, useEffect, useRef, useState } from "react";
import type { OrquestracaoAutoModo } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";

export type OrquestracaoFase = "carregando" | "pronta" | "gravando" | "indisponivel" | "erro";

export interface OrquestracaoVista {
  fase: OrquestracaoFase;
  modo: OrquestracaoAutoModo | null;
  erro: string;
}

/** Ajuste "Orquestração automática" (plano 58): lê o modo ao abrir; `definir` grava no daemon. */
export function useOrquestracaoAuto(cfg: DaemonConfig) {
  const [modo, setModo] = useState<OrquestracaoAutoModo | null>(null);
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
      .getOrquestracaoAuto()
      .then((r) => alive.current && setModo(r.modo))
      .catch((e) => alive.current && tratar(e));
    return () => {
      alive.current = false;
    };
  }, [cfg, tratar]);

  const definir = useCallback(
    async (novo: OrquestracaoAutoModo) => {
      setGravando(true);
      try {
        const r = await new Api(cfg).setOrquestracaoAuto(novo);
        if (alive.current) {
          setModo(r.modo);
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

  const fase: OrquestracaoFase = indisponivel ? "indisponivel" : gravando ? "gravando" : erro ? "erro" : modo === null ? "carregando" : "pronta";
  const vista: OrquestracaoVista = { fase, modo, erro };
  return { vista, definir };
}
