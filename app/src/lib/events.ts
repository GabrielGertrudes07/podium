// Assina /v1/events (WebSocket, só servidor → cliente). Sem replay: ao reconectar, o chamador refaz os GET.
import type { PodiumEvent } from "@contrato/types";
import { eventsUrl, wsProtocols, type DaemonConfig } from "./api";
import { backoffDelay } from "./terminal";

export interface EventsOptions {
  cfg: DaemonConfig;
  onEvent: (e: PodiumEvent) => void;
  /** Chamado a cada (re)conexão: refaça os GET aqui. */
  onOpen?: () => void;
  onDown?: () => void;
  WebSocketImpl?: typeof WebSocket;
  baseDelayMs?: number;
  maxDelayMs?: number;
}

export function subscribeEvents(opts: EventsOptions): () => void {
  const WS = opts.WebSocketImpl ?? WebSocket;
  let closed = false;
  let attempt = 0;
  let ws: WebSocket | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;

  function connect() {
    if (closed) return;
    let sock: WebSocket;
    try {
      sock = new WS(eventsUrl(opts.cfg), wsProtocols(opts.cfg));
    } catch {
      opts.onDown?.(); // config que o WebSocket recusa: não derruba a tela, tenta de novo depois
      timer = setTimeout(connect, backoffDelay(attempt++, opts.baseDelayMs, opts.maxDelayMs));
      return;
    }
    ws = sock;
    sock.onopen = () => {
      attempt = 0;
      opts.onOpen?.();
    };
    sock.onmessage = (e: MessageEvent) => {
      if (typeof e.data !== "string") return;
      try {
        opts.onEvent(JSON.parse(e.data) as PodiumEvent);
      } catch {
        /* frame inválido: ignora */
      }
    };
    sock.onclose = () => {
      if (closed) return;
      opts.onDown?.();
      timer = setTimeout(connect, backoffDelay(attempt++, opts.baseDelayMs, opts.maxDelayMs));
    };
    sock.onerror = () => {};
  }
  connect();
  return () => {
    closed = true;
    if (timer) clearTimeout(timer);
    ws?.close();
  };
}
