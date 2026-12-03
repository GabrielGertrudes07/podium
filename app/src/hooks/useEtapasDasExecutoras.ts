import { useEffect, useRef, useState } from "react";
import type { Session } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { juntarEtapas } from "@/lib/etapas";
import { useIntervaloVisivel } from "./useIntervaloVisivel";

const INTERVALO_MS = 15_000;

/**
 * Plano 84 (item A): etapa reportada por cada executora (id da filha → texto) de uma orquestradora. Lê os avisos `child_report`
 * com `peek` (não consome o cursor da mãe), só os novos desde a última leitura, ao abrir, quando o conjunto de executoras muda
 * e a cada 15 s enquanto houver executora viva. Falha de rede ou daemon antigo: fica o que já se sabe, o card só não mostra etapa.
 */
export function useEtapasDasExecutoras(cfg: DaemonConfig | null, parent: Session | null, executoras: Session[]): Record<string, string> {
  const mae = parent?.orchestrator ? parent.id : null;
  const [etapas, setEtapas] = useState<Record<string, string>>({});
  const cursor = useRef({ mae: null as string | null, apos: 0 });
  const viva = executoras.some((e) => e.status !== "encerrada");
  const lerRef = useRef<() => void>(() => {});
  const chave = executoras.map((e) => `${e.id}:${e.status}`).join("|");

  useEffect(() => {
    if (!cfg || !mae) {
      cursor.current = { mae: null, apos: 0 };
      setEtapas((x) => (Object.keys(x).length ? {} : x));
      return;
    }
    let vivo = true;
    const api = new Api(cfg);
    const ler = async () => {
      if (cursor.current.mae !== mae) {
        cursor.current = { mae, apos: 0 };
        setEtapas({});
      }
      try {
        for (let i = 0; i < 5; i++) {
          const r = await api.avisosDeFilhas(mae, cursor.current.apos);
          if (!vivo || cursor.current.mae !== mae) return;
          const eventos = Array.isArray(r?.events) ? r.events : []; // resposta fora do contrato não derruba a tela
          if (eventos.length > 0) setEtapas((x) => juntarEtapas(x, eventos));
          if (typeof r?.cursor === "number") cursor.current.apos = r.cursor;
          if (eventos.length < 200) break;
        }
      } catch {
        /* sem etapa no card; tenta de novo no próximo ciclo */
      }
    };
    void ler();
    lerRef.current = () => void ler();
    return () => {
      vivo = false;
      lerRef.current = () => {};
    };
  }, [cfg, mae, chave]);
  useIntervaloVisivel(() => lerRef.current(), INTERVALO_MS, viva && !!cfg && !!mae);

  return etapas;
}
