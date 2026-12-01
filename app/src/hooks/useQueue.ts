import { useCallback, useEffect, useRef, useState } from "react";
import type { PodiumEvent, QueueItem } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { aplicaEvento, daLista, FILA_VAZIA, type FilaEstado } from "@/lib/queue";

export type FilaCarga = "carregando" | "ok" | "erro";

/**
 * Fila "Precisa de você": um GET ao abrir e a cada reconexão, eventos queue.added/queue.decided no meio.
 * Item fechado por evento não volta se o GET que estava no ar trouxer a foto antiga.
 */
export function useQueue(cfg: DaemonConfig) {
  const [fila, setFila] = useState<FilaEstado>(FILA_VAZIA);
  const [carga, setCarga] = useState<FilaCarga>("carregando");
  const [message, setMessage] = useState("");
  const alive = useRef(true);
  const fechadosPorEvento = useRef(new Set<string>());

  const load = useCallback(async () => {
    try {
      const items: QueueItem[] = await new Api(cfg).listQueue();
      if (!alive.current) return;
      const vivos = items.filter((i) => !fechadosPorEvento.current.has(i.id));
      setFila((s) => ({ ...daLista(vivos), fechados: s.fechados, decididos: s.decididos }));
      setCarga("ok");
    } catch (e) {
      if (!alive.current) return;
      setMessage((e as Error).message || "Não consegui carregar a fila.");
      setCarga("erro");
    }
  }, [cfg]);

  useEffect(() => {
    alive.current = true;
    fechadosPorEvento.current = new Set();
    void load();
    return () => {
      alive.current = false;
    };
  }, [load]);

  const onEvent = useCallback((ev: PodiumEvent) => {
    if (ev.type === "queue.decided") fechadosPorEvento.current.add(ev.data.id);
    setFila((s) => aplicaEvento(s, ev));
  }, []);

  /** Resposta do POST decide: a tela se atualiza sem esperar o evento. */
  const decidido = useCallback((item: QueueItem) => {
    fechadosPorEvento.current.add(item.id);
    setFila((s) => aplicaEvento(s, { type: "queue.decided", at: new Date().toISOString(), data: item }));
  }, []);

  return { fila, carga, message, reload: load, onEvent, decidido };
}
