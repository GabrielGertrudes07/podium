import { useCallback, useEffect, useRef, useState } from "react";
import type { Esforco, PodiumEvent } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { aplicaEventoEsforco, ordenaEsforcos, precisaDoDono } from "@/lib/esforco";

export type EsforcosCarga = "carregando" | "ok" | "erro";

/** Esforços: um GET ao abrir e a cada reconexão; effort.updated / effort.approval do SSE atualizam no meio. */
export function useEsforcos(cfg: DaemonConfig) {
  const [lista, setLista] = useState<Esforco[]>([]);
  const [carga, setCarga] = useState<EsforcosCarga>("carregando");
  const [message, setMessage] = useState("");
  const alive = useRef(true);

  const load = useCallback(async () => {
    try {
      const items = await new Api(cfg).listEfforts();
      if (!alive.current) return;
      setLista(ordenaEsforcos(items));
      setCarga("ok");
    } catch (e) {
      if (!alive.current) return;
      setMessage((e as Error).message || "Não consegui carregar os esforços.");
      setCarga("erro");
    }
  }, [cfg]);

  useEffect(() => {
    alive.current = true;
    void load();
    return () => {
      alive.current = false;
    };
  }, [load]);

  const onEvent = useCallback((ev: PodiumEvent) => {
    if (ev.type === "effort.updated" || ev.type === "effort.approval") setLista((l) => ordenaEsforcos(aplicaEventoEsforco(l, ev)));
  }, []);

  /** Resposta do POST de decisão: a tela se atualiza sem esperar o evento. */
  const atualizado = useCallback((e: Esforco) => setLista((l) => ordenaEsforcos(aplicaEventoEsforco(l, { type: "effort.updated", at: e.updated_at, data: e }))), []);

  return { lista, carga, message, reload: load, onEvent, atualizado, esperando: lista.filter(precisaDoDono).length };
}
