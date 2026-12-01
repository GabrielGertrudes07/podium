// Ligação do xterm ao WebSocket /v1/sessions/{id}/stream, sem depender de DOM nem de Electron.
// Reconecta com backoff; a cada conexão o servidor reenvia o scrollback, então o terminal é
// limpo antes de recebê-lo (anexar duas vezes não duplica a saída).
import type { StreamControl } from "@contrato/types";
import { Api, streamUrl, wsProtocols, type ApiError, type DaemonConfig } from "./api";

export interface TerminalSink {
  write(data: Uint8Array): void;
  /** Limpa a tela e o scrollback antes do replay. */
  reset(): void;
}

export interface SinkAgrupado extends TerminalSink {
  /** Cancela o quadro agendado e ignora o que vier depois (o terminal vai ser descartado). */
  dispose(): void;
}

/**
 * Junta as mensagens do WebSocket e escreve no terminal uma vez por quadro. Escrever a cada mensagem
 * numa rajada de redesenhos da TUI do agente custava 6x mais CPU e fazia a fila do xterm atrasar o eco
 * da tecla (plano 24, app/bench/terminal-render.mjs). Passando de `limiteBytes` pendentes escreve na
 * hora: com a janela oculta o requestAnimationFrame para e o acúmulo não pode crescer sem fim.
 */
export function agruparPorQuadro(
  sink: TerminalSink,
  opts: {
    raf?: (f: () => void) => number;
    cancel?: (id: number) => void;
    limiteBytes?: number;
  } = {},
): SinkAgrupado {
  const raf = opts.raf ?? ((f) => requestAnimationFrame(f));
  const cancel = opts.cancel ?? ((id) => cancelAnimationFrame(id));
  const limite = opts.limiteBytes ?? 1 << 20;
  let pend: Uint8Array[] = [];
  let tam = 0;
  let id: number | null = null;
  let morto = false;

  const descarregar = () => {
    if (id !== null) {
      cancel(id);
      id = null;
    }
    if (pend.length === 0) return;
    let junto = pend[0];
    if (pend.length > 1) {
      junto = new Uint8Array(tam);
      let o = 0;
      for (const c of pend) {
        junto.set(c, o);
        o += c.length;
      }
    }
    pend = [];
    tam = 0;
    sink.write(junto);
  };

  return {
    write(d) {
      if (morto) return;
      pend.push(d);
      tam += d.length;
      if (tam > limite) return descarregar();
      if (id === null) id = raf(descarregar);
    },
    reset() {
      if (morto) return;
      if (id !== null) {
        cancel(id);
        id = null;
      }
      pend = [];
      tam = 0;
      sink.reset();
    },
    dispose() {
      morto = true;
      if (id !== null) cancel(id);
      id = null;
      pend = [];
      tam = 0;
    },
  };
}

export interface CronometroTroca {
  /**
   * Chamar a cada escrita no terminal. Só a primeira (o replay do scrollback, enviado em seguida à conexão)
   * devolve um callback para o `term.write`; as demais devolvem undefined e não custam nada.
   */
  escrita(): (() => void) | undefined;
}

/**
 * Cronômetro da troca de sessão (plano 03). O terminal remonta a cada troca e recebe o replay de até 256 KiB;
 * nenhum script mede o lado do renderer. Grava `performance.measure` (visível em DevTools → Performance → Timings,
 * ou `performance.getEntriesByType("measure")`) a partir da criação:
 *  - `podium:troca:1o-byte`: até a primeira escrita (replay chegou ao terminal);
 *  - `podium:troca:replay-processado`: até o xterm terminar de processar essa escrita.
 * Sem escrita (scrollback vazio) não grava nada. Só mede a 1ª conexão; reconexão não entra.
 */
export function cronometroTroca(perf: Pick<Performance, "now" | "measure"> = performance): CronometroTroca {
  const inicio = perf.now();
  let feito = false;
  const marca = (nome: string) => {
    try {
      perf.measure(nome, { start: inicio, end: perf.now() });
    } catch {
      /* ambiente sem User Timing: medir é opcional */
    }
  };
  return {
    escrita() {
      if (feito) return undefined;
      feito = true;
      marca("podium:troca:1o-byte");
      return () => marca("podium:troca:replay-processado");
    },
  };
}

export type ConnState = "conectando" | "conectado" | "reconectando" | "encerrada" | "recusada";

/** O que fazer depois de uma conexão que nunca abriu: tentar de novo, ou parar (falha permanente). */
export type Verdict = "retry" | "recusada" | "encerrada";

async function defaultProbe(cfg: DaemonConfig, id: string): Promise<Verdict> {
  try {
    const s = await new Api(cfg).getSession(id);
    return s.status === "encerrada" ? "encerrada" : "retry";
  } catch (e) {
    const st = (e as ApiError).status;
    return st === 401 || st === 403 || st === 404 ? "recusada" : "retry";
  }
}

export interface StreamOptions {
  cfg: DaemonConfig;
  sessionId: string;
  sink: TerminalSink;
  onState?: (s: ConnState) => void;
  onExit?: (code: number) => void;
  /** Tamanho atual do xterm, lido a cada conexão e enviado na URL (plano 35); null = ainda sem medida. */
  tamanho?: () => { cols: number; rows: number } | null;
  WebSocketImpl?: typeof WebSocket;
  /** Atraso base do backoff em ms (testes usam valor pequeno). */
  baseDelayMs?: number;
  maxDelayMs?: number;
  /** Consulta o daemon quando a conexão fecha sem ter aberto (padrão: GET /v1/sessions/{id}). */
  probe?: () => Promise<Verdict>;
}

export interface StreamHandle {
  /** false quando não há conexão aberta: a entrada não foi enviada (quem anexa precisa avisar). */
  sendInput(data: string | Uint8Array<ArrayBuffer>): boolean;
  resize(cols: number, rows: number): void;
  close(): void;
}

export function backoffDelay(attempt: number, base = 500, max = 10_000): number {
  return Math.min(max, base * 2 ** attempt);
}

export function attachStream(opts: StreamOptions): StreamHandle {
  const WS = opts.WebSocketImpl ?? WebSocket;
  const enc = new TextEncoder();
  let ws: WebSocket | null = null;
  let attempt = 0;
  let closed = false;
  let exited = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let lastSize: { cols: number; rows: number } | null = null;

  const state = (s: ConnState) => opts.onState?.(s);

  function connect() {
    if (closed) return;
    state(attempt === 0 ? "conectando" : "reconectando");
    let sock: WebSocket;
    try {
      sock = new WS(streamUrl(opts.cfg, opts.sessionId, opts.tamanho?.()), wsProtocols(opts.cfg));
    } catch {
      state("recusada"); // endereço ou token que o WebSocket não aceita: repetir não adianta
      return;
    }
    let opened = false;
    sock.binaryType = "arraybuffer";
    ws = sock;
    sock.onopen = () => {
      opened = true;
      attempt = 0;
      opts.sink.reset(); // o replay do scrollback vem em seguida
      state("conectado");
      if (lastSize) sock.send(JSON.stringify({ type: "resize", ...lastSize } satisfies StreamControl));
    };
    sock.onmessage = (e: MessageEvent) => {
      if (typeof e.data === "string") {
        try {
          const c = JSON.parse(e.data) as StreamControl;
          if (c.type === "exit") {
            exited = true;
            state("encerrada");
            opts.onExit?.(c.exit_code);
          }
        } catch {
          /* controle desconhecido: ignora */
        }
        return;
      }
      opts.sink.write(new Uint8Array(e.data as ArrayBuffer));
    };
    sock.onclose = () => {
      if (ws === sock) ws = null;
      if (closed || exited) return;
      state("reconectando");
      const retry = () => {
        timer = setTimeout(connect, backoffDelay(attempt++, opts.baseDelayMs, opts.maxDelayMs));
      };
      if (opened) return retry();
      // Nunca abriu: pode ser daemon fora do ar (tenta de novo) ou recusa permanente (401, 404, sessão encerrada).
      void (opts.probe ?? (() => defaultProbe(opts.cfg, opts.sessionId)))().then((v) => {
        if (closed || exited) return;
        if (v === "retry") return retry();
        if (v === "encerrada") exited = true;
        state(v);
      });
    };
    sock.onerror = () => {
      /* o onclose cuida da reconexão */
    };
  }

  connect();

  return {
    sendInput(data) {
      if (!ws || ws.readyState !== 1) return false;
      ws.send(typeof data === "string" ? enc.encode(data) : data);
      return true;
    },
    resize(cols, rows) {
      lastSize = { cols, rows };
      if (ws && ws.readyState === 1)
        ws.send(JSON.stringify({ type: "resize", cols, rows } satisfies StreamControl));
    },
    close() {
      closed = true;
      if (timer) clearTimeout(timer);
      if (ws) {
        ws.onmessage = ws.onopen = ws.onclose = null; // mensagem tardia não escreve num terminal descartado
        ws.close();
      }
    },
  };
}
