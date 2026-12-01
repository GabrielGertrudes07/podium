import { useCallback, useEffect, useRef, useState } from "react";
import type { AutomationPref } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";

export type ReinicioFase = "carregando" | "pronta" | "gravando" | "indisponivel" | "erro";

export interface ReinicioVista {
  fase: ReinicioFase;
  valor: AutomationPref | null;
  erro: string;
}

const TIPO = "reiniciar_ocioso";

/** Preferência "Reiniciar sozinho depois de instalar" (planos 93 e 75): lê ao abrir; `definir` grava no daemon. */
export function useReinicioAuto(cfg: DaemonConfig) {
  const [valor, setValor] = useState<AutomationPref | null>(null);
  const [gravando, setGravando] = useState(false);
  const [indisponivel, setIndisponivel] = useState(false);
  const [erro, setErro] = useState("");
  const alive = useRef(true);

  const tratar = useCallback((e: unknown) => {
    if (e instanceof ApiError && (e.status === 404 || e.status === 501)) setIndisponivel(true);
    else setErro((e as Error).message || "Não consegui falar com o daemon.");
  }, []);

  useEffect(() => {
    alive.current = true;
    new Api(cfg)
      .getAutomacoes()
      .then((r) => alive.current && setValor((r.preferencias[TIPO] as AutomationPref) ?? "perguntar"))
      .catch((e) => alive.current && tratar(e));
    return () => {
      alive.current = false;
    };
  }, [cfg, tratar]);

  const definir = useCallback(
    async (novo: AutomationPref) => {
      setGravando(true);
      try {
        const r = await new Api(cfg).setAutomacao(TIPO, novo);
        if (alive.current) {
          setValor((r.preferencias[TIPO] as AutomationPref) ?? novo);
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

  const fase: ReinicioFase = indisponivel ? "indisponivel" : gravando ? "gravando" : erro ? "erro" : valor === null ? "carregando" : "pronta";
  const vista: ReinicioVista = { fase, valor, erro };
  return { vista, definir };
}
