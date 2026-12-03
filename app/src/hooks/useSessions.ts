import { useCallback, useEffect, useRef, useState } from "react";
import type { Session } from "@contrato/types";
import type { PodiumEvent } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { subscribeEvents } from "@/lib/events";
import { horaCurta } from "@/lib/conexao";
import { applyEvent, indexSessions, type SessionMap } from "@/lib/sessions";

export type LoadState = "carregando" | "ok" | "fora_do_ar" | "sem_conexao" | "nao_autorizado";

const RETRY_MS = 3000;

/** Carrega as sessões, mantém por eventos e tenta reconectar sozinho se o daemon cair. */
export interface SessionsHooks {
  /** Todo evento de /v1/events (a conexão é uma só, compartilhada com o custo). */
  onEvent?: (e: PodiumEvent) => void;
  /** Reconexão do WebSocket (não a primeira): eventos perdidos não voltam, então quem cacheia revalida. Recebe as sessões já recarregadas (indefinido se o GET falhou). */
  onReconnect?: (sessoes?: Session[]) => void;
}

export function useSessions(cfg: DaemonConfig, retryMs = RETRY_MS, hooks: SessionsHooks = {}) {
  const hooksRef = useRef(hooks);
  hooksRef.current = hooks;
  const [map, setMap] = useState<SessionMap>({});
  const [state, setState] = useState<LoadState>("carregando");
  const [message, setMessage] = useState("");
  const [ultimaAtualizacao, setUltima] = useState("");
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const alive = useRef(true);
  const caiu = useRef(false); // WebSocket fechado e ainda não reaberto: um GET atrasado não pode limpar a faixa

  const load = useCallback(async (): Promise<Session[] | undefined> => {
    if (timer.current) clearTimeout(timer.current);
    try {
      const items: Session[] = await new Api(cfg).listSessions();
      if (!alive.current) return;
      setMap(indexSessions(items));
      if (!caiu.current) setState("ok");
      if (!caiu.current) setUltima(horaCurta(new Date()));
      return items;
    } catch (e) {
      if (!alive.current) return;
      const err = e as { status?: number; message?: string };
      if (err.status === 401) {
        setState("nao_autorizado");
        setMessage("Token recusado pelo daemon. Confira o token nas configurações.");
        return;
      }
      setState("fora_do_ar");
      setMessage("O Podium parou de responder. Tentando de novo…");
      timer.current = setTimeout(load, retryMs);
    }
  }, [cfg, retryMs]);

  useEffect(() => {
    alive.current = true;
    void load();
    let opens = 0;
    const stop = subscribeEvents({
      cfg,
      onEvent: (ev) => {
        setMap((m) => applyEvent(m, ev));
        hooksRef.current.onEvent?.(ev);
      },
      // Plano 237: o WebSocket fechou = o daemon parou de responder. Não espera o próximo GET falhar: marca na hora e o
      // onOpen da reconexão recarrega e volta para "ok". Token recusado continua com a tela própria.
      onDown: () => {
        if (!alive.current) return;
        caiu.current = true;
        setState((s) => (s === "nao_autorizado" ? s : "sem_conexao"));
        setMessage("O Podium parou de responder. Tentando de novo…");
      },
      onOpen: () => {
        caiu.current = false;
        const carga = load();
        if (opens++ > 0) void carga.then((items) => hooksRef.current.onReconnect?.(items));
      },
    });
    return () => {
      alive.current = false;
      if (timer.current) clearTimeout(timer.current);
      stop();
    };
  }, [cfg, load]);

  return { map, state, message, ultimaAtualizacao, reload: load };
}
