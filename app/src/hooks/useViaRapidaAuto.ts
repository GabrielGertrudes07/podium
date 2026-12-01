import { useCallback, useEffect, useRef, useState } from "react";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";

export type ViaRapidaFase = "carregando" | "ligada" | "desligada" | "gravando" | "indisponivel" | "erro";

export interface ViaRapidaVista {
  fase: ViaRapidaFase;
  /** Último valor conhecido (a chave segue nele durante a gravação e no erro). */
  ligada: boolean | null;
  erro: string;
}

const TIPO = "via_rapida";

/**
 * Preferência "Via rápida para mudança pequena de app" (plano 78): lê ao abrir; `alternar` grava no daemon. Padrão ligada: só "nunca" desliga
 * (o daemon devolve "sempre" sem registro). O merge da via rápida segue a preferência de mergear o lote, não esta.
 */
export function useViaRapidaAuto(cfg: DaemonConfig) {
  const [ligada, setLigada] = useState<boolean | null>(null);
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
      .then((r) => {
        if (!alive.current) return;
        const v = r.preferencias[TIPO];
        if (v === undefined) setIndisponivel(true); // daemon anterior ao plano 78: não conhece o tipo
        else setLigada(v !== "nunca");
      })
      .catch((e) => alive.current && tratar(e));
    return () => {
      alive.current = false;
    };
  }, [cfg, tratar]);

  const alternar = useCallback(
    async (ligar: boolean) => {
      setGravando(true);
      try {
        const r = await new Api(cfg).setAutomacao(TIPO, ligar ? "sempre" : "nunca");
        if (alive.current) {
          setLigada((r.preferencias[TIPO] ?? (ligar ? "sempre" : "nunca")) !== "nunca");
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

  const fase: ViaRapidaFase = indisponivel ? "indisponivel" : gravando ? "gravando" : erro ? "erro" : ligada === null ? "carregando" : ligada ? "ligada" : "desligada";
  const vista: ViaRapidaVista = { fase, ligada, erro };
  return { vista, alternar };
}
