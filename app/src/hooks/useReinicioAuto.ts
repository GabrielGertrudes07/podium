import { useCallback, useEffect, useRef, useState } from "react";
import type { AutomationPref } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";

export type PrefAutoFase = "carregando" | "pronta" | "gravando" | "indisponivel" | "erro";

export interface PrefAutoVista {
  fase: PrefAutoFase;
  valor: AutomationPref | null;
  erro: string;
}

/** Preferência de uma ação automática do daemon (`/v1/automations`, tipo = `reiniciar_ocioso`, `trocar_conta`…): lê ao abrir; `definir` grava. */
export function usePrefAutomacao(cfg: DaemonConfig, tipo: string) {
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
      .then((r) => alive.current && setValor((r.preferencias[tipo] as AutomationPref) ?? "perguntar"))
      .catch((e) => alive.current && tratar(e));
    return () => {
      alive.current = false;
    };
  }, [cfg, tratar, tipo]);

  const definir = useCallback(
    async (novo: AutomationPref) => {
      setGravando(true);
      try {
        const r = await new Api(cfg).setAutomacao(tipo, novo);
        if (alive.current) {
          setValor((r.preferencias[tipo] as AutomationPref) ?? novo);
          setErro("");
        }
      } catch (e) {
        if (alive.current) tratar(e);
      } finally {
        if (alive.current) setGravando(false);
      }
    },
    [cfg, tratar, tipo],
  );

  const fase: PrefAutoFase = indisponivel ? "indisponivel" : gravando ? "gravando" : erro ? "erro" : valor === null ? "carregando" : "pronta";
  const vista: PrefAutoVista = { fase, valor, erro };
  return { vista, definir };
}

export type ReinicioFase = PrefAutoFase;
export type ReinicioVista = PrefAutoVista;

/** Preferência "Reiniciar sozinho depois de instalar" (planos 93 e 75). */
export function useReinicioAuto(cfg: DaemonConfig) {
  return usePrefAutomacao(cfg, "reiniciar_ocioso");
}

/** Plano 259: "Trocar de conta quando a cota acaba" (Sempre | Nunca | Perguntar; o padrão é perguntar). Mesma chave que o motor lê. */
export function useTrocaContaAuto(cfg: DaemonConfig) {
  return usePrefAutomacao(cfg, "trocar_conta");
}
