import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { asWS, FakeWS } from "@/test/fixtures";
import { agruparPorQuadro, attachStream, backoffDelay, cronometroTroca, type TerminalSink } from "./terminal";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };
const bytes = (s: string) => new TextEncoder().encode(s);

function setup() {
  let screen = "";
  const sink: TerminalSink = {
    write: (d) => (screen += new TextDecoder().decode(d)),
    reset: () => (screen = ""),
  };
  const states: string[] = [];
  const exits: number[] = [];
  const h = attachStream({
    cfg,
    sessionId: "s1",
    sink,
    WebSocketImpl: asWS,
    baseDelayMs: 100,
    maxDelayMs: 1000,
    probe: async () => "retry",
    onState: (s) => states.push(s),
    onExit: (c) => exits.push(c),
  });
  return { h, states, exits, screen: () => screen };
}

describe("attachStream: falha permanente antes do upgrade", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    FakeWS.reset();
  });
  afterEach(() => vi.useRealTimers());

  function run(verdict: "retry" | "recusada" | "encerrada") {
    const states: string[] = [];
    attachStream({
      cfg,
      sessionId: "s1",
      sink: { write() {}, reset() {} },
      WebSocketImpl: asWS,
      baseDelayMs: 100,
      probe: async () => verdict,
      onState: (s) => states.push(s),
    });
    FakeWS.instances[0].close(); // fecha sem nunca ter aberto
    return states;
  }

  it("401/404 (recusada) para de reconectar e avisa", async () => {
    const states = run("recusada");
    await vi.advanceTimersByTimeAsync(5000);
    expect(FakeWS.instances).toHaveLength(1);
    expect(states.at(-1)).toBe("recusada");
  });

  it("sessão encerrada não reconecta", async () => {
    const states = run("encerrada");
    await vi.advanceTimersByTimeAsync(5000);
    expect(FakeWS.instances).toHaveLength(1);
    expect(states.at(-1)).toBe("encerrada");
  });

  it("daemon fora do ar (retry) continua tentando", async () => {
    const states = run("retry");
    await vi.advanceTimersByTimeAsync(300);
    expect(FakeWS.instances.length).toBeGreaterThan(1);
    expect(states.at(-1)).toBe("reconectando");
  });

  it("token que o WebSocket recusa não derruba a tela", () => {
    const states: string[] = [];
    const Boom = class {
      constructor() {
        throw new DOMException("inválido", "SyntaxError");
      }
    } as unknown as typeof WebSocket;
    expect(() =>
      attachStream({ cfg, sessionId: "s1", sink: { write() {}, reset() {} }, WebSocketImpl: Boom, onState: (s) => states.push(s) }),
    ).not.toThrow();
    expect(states.at(-1)).toBe("recusada");
  });

  it("depois de close() uma mensagem tardia não chega ao terminal", () => {
    let screen = "";
    const h = attachStream({ cfg, sessionId: "s1", sink: { write: (d) => (screen += d.length), reset() {} }, WebSocketImpl: asWS });
    const ws = FakeWS.instances[0];
    ws.open();
    h.close();
    ws.recv(new TextEncoder().encode("tarde"));
    expect(screen).toBe("");
  });
});

describe("attachStream", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    FakeWS.reset();
  });
  afterEach(() => vi.useRealTimers());

  it("conecta com o token no subprotocolo e mostra a saída", () => {
    const t = setup();
    const ws = FakeWS.instances[0];
    expect(ws.url).toBe("ws://127.0.0.1:7420/v1/sessions/s1/stream");
    expect(ws.protocols).toEqual(["podium.v1", "podium.token.tok"]);
    ws.open();
    ws.recv(bytes("olá $ "));
    expect(t.screen()).toBe("olá $ ");
    expect(t.states).toEqual(["conectando", "conectado"]);
  });

  it("digitar manda bytes e resize manda JSON de controle", () => {
    const t = setup();
    const ws = FakeWS.instances[0];
    ws.open();
    t.h.sendInput("ls\r");
    t.h.resize(120, 32);
    expect(new TextDecoder().decode(ws.sent[0] as Uint8Array)).toBe("ls\r");
    expect(JSON.parse(ws.sent[1] as string)).toEqual({ type: "resize", cols: 120, rows: 32 });
  });

  it("WS cai: reconecta com backoff e refaz o replay sem duplicar a saída", () => {
    const t = setup();
    let ws = FakeWS.instances[0];
    ws.open();
    ws.recv(bytes("linha1\n"));
    ws.drop();
    expect(t.states.at(-1)).toBe("reconectando");
    expect(FakeWS.instances).toHaveLength(1);
    vi.advanceTimersByTime(100);
    expect(FakeWS.instances).toHaveLength(2);
    ws = FakeWS.instances[1];
    ws.open();
    ws.recv(bytes("linha1\n")); // o servidor reenvia o scrollback
    expect(t.screen()).toBe("linha1\n"); // não duplicou
    expect(t.states.at(-1)).toBe("conectado");
  });

  it("cada conexão abre já com o tamanho atual do terminal na URL (plano 35), inclusive a reconexão", () => {
    let tam: { cols: number; rows: number } | null = { cols: 100, rows: 30 };
    attachStream({ cfg, sessionId: "s1", sink: { write() {}, reset() {} }, WebSocketImpl: asWS, baseDelayMs: 100, tamanho: () => tam });
    expect(FakeWS.instances[0].url).toBe("ws://127.0.0.1:7420/v1/sessions/s1/stream?cols=100&rows=30");
    FakeWS.instances[0].open();
    tam = { cols: 140, rows: 41 }; // a janela mudou enquanto o WS estava aberto
    FakeWS.instances[0].drop();
    vi.advanceTimersByTime(100);
    expect(FakeWS.instances[1].url).toBe("ws://127.0.0.1:7420/v1/sessions/s1/stream?cols=140&rows=41");
  });

  it("reenvia o tamanho do terminal depois de reconectar", () => {
    const t = setup();
    FakeWS.instances[0].open();
    t.h.resize(100, 30);
    FakeWS.instances[0].drop();
    vi.advanceTimersByTime(100);
    FakeWS.instances[1].open();
    expect(JSON.parse(FakeWS.instances[1].sent[0] as string)).toEqual({ type: "resize", cols: 100, rows: 30 });
  });

  it("tentativas seguidas aumentam o atraso até o teto", async () => {
    expect([0, 1, 2, 3, 10].map((a) => backoffDelay(a, 100, 1000))).toEqual([100, 200, 400, 800, 1000]);
    setup();
    FakeWS.instances[0].drop(); // nunca abriu (o probe padrão não alcança o daemon: tenta de novo)
    await vi.advanceTimersByTimeAsync(100);
    FakeWS.instances[1].drop();
    await vi.advanceTimersByTimeAsync(150); // o 2º atraso é 200: ainda não
    expect(FakeWS.instances).toHaveLength(2);
    await vi.advanceTimersByTimeAsync(50);
    expect(FakeWS.instances).toHaveLength(3);
  });

  it("exit encerra sem reconectar", () => {
    const t = setup();
    const ws = FakeWS.instances[0];
    ws.open();
    ws.recv(JSON.stringify({ type: "exit", exit_code: 3 }));
    ws.drop();
    vi.advanceTimersByTime(60_000);
    expect(FakeWS.instances).toHaveLength(1);
    expect(t.exits).toEqual([3]);
    expect(t.states.at(-1)).toBe("encerrada");
  });

  it("close() para de reconectar", () => {
    const t = setup();
    FakeWS.instances[0].open();
    t.h.close();
    vi.advanceTimersByTime(60_000);
    expect(FakeWS.instances).toHaveLength(1);
  });

  it("anexar duas vezes à mesma sessão mantém cada tela com uma cópia só", () => {
    const a = setup();
    const b = setup();
    for (const ws of FakeWS.instances) {
      ws.open();
      ws.recv(bytes("saida\n"));
    }
    expect(a.screen()).toBe("saida\n");
    expect(b.screen()).toBe("saida\n");
  });
});

// Defeito nomeado (plano 24): cada mensagem do WebSocket virava um term.write. Numa rajada de redesenhos
// da TUI do agente (600 mensagens de ~4 KB) o xterm levou 5,3 s e 5,8 s de CPU contra 0,7 s e 0,9 s
// escrevendo uma vez por quadro (app/bench/terminal-render.mjs, modos solto x quadro).
describe("agruparPorQuadro", () => {
  function montar(limite?: number) {
    const escritas: string[] = [];
    let resets = 0;
    let quadro: (() => void) | null = null;
    let cancelados = 0;
    const g = agruparPorQuadro(
      { write: (d) => escritas.push(new TextDecoder().decode(d)), reset: () => resets++ },
      {
        raf: (f) => ((quadro = f), 1),
        cancel: () => ((quadro = null), cancelados++),
        limiteBytes: limite,
      },
    );
    return { g, escritas, resets: () => resets, passaQuadro: () => quadro?.(), agendado: () => quadro !== null, cancelados: () => cancelados };
  }

  it("junta as mensagens de um quadro numa escrita só, na ordem", () => {
    const t = montar();
    t.g.write(bytes("ab"));
    t.g.write(bytes("cd"));
    t.g.write(bytes("e"));
    expect(t.escritas).toEqual([]);
    t.passaQuadro();
    expect(t.escritas).toEqual(["abcde"]);
  });

  it("agenda um quadro só e outro depois de escrever", () => {
    const t = montar();
    t.g.write(bytes("a"));
    t.passaQuadro();
    expect(t.agendado()).toBe(false);
    t.g.write(bytes("b"));
    expect(t.agendado()).toBe(true);
    t.passaQuadro();
    expect(t.escritas).toEqual(["a", "b"]);
  });

  it("reset descarta o que estava pendente (o replay vem em seguida) e repassa o reset", () => {
    const t = montar();
    t.g.write(bytes("velho"));
    t.g.reset();
    t.passaQuadro();
    expect(t.escritas).toEqual([]);
    expect(t.resets()).toBe(1);
    t.g.write(bytes("novo"));
    t.passaQuadro();
    expect(t.escritas).toEqual(["novo"]);
  });

  it("acima do limite escreve na hora (janela oculta não acumula sem fim)", () => {
    const t = montar(4);
    t.g.write(bytes("abc"));
    expect(t.escritas).toEqual([]);
    t.g.write(bytes("de"));
    expect(t.escritas).toEqual(["abcde"]);
    expect(t.agendado()).toBe(false);
  });

  it("dispose cancela o quadro e não escreve mais nada", () => {
    const t = montar();
    t.g.write(bytes("a"));
    t.g.dispose();
    expect(t.cancelados()).toBe(1);
    t.passaQuadro();
    t.g.write(bytes("b"));
    expect(t.escritas).toEqual([]);
  });
});

// Plano 03: a troca de sessão (terminal remonta, replay de até 256 KiB) não tinha número no app real.
// O cronômetro grava performance.measure para o dono ler nas DevTools (Performance → Timings).
describe("cronometroTroca", () => {
  function montar() {
    let t = 1000;
    const medidas: { nome: string; ms: number }[] = [];
    const perf = {
      now: () => t,
      measure: (nome: string, o: { start: number; end: number }) => {
        medidas.push({ nome, ms: o.end - o.start });
        return undefined as unknown as PerformanceMeasure;
      },
    };
    return { c: cronometroTroca(perf), medidas, avanca: (ms: number) => (t += ms) };
  }

  it("mede montagem→1ª escrita e montagem→replay processado, em ms", () => {
    const x = montar();
    x.avanca(12);
    const cb = x.c.escrita(); // 1ª escrita (o replay)
    x.avanca(380);
    cb?.(); // o xterm terminou de processar
    expect(x.medidas).toEqual([
      { nome: "podium:troca:1o-byte", ms: 12 },
      { nome: "podium:troca:replay-processado", ms: 392 },
    ]);
  });

  it("só a primeira escrita é medida; as seguintes (saída ao vivo, reconexão) não geram callback", () => {
    const x = montar();
    x.c.escrita()?.();
    expect(x.c.escrita()).toBeUndefined();
    expect(x.c.escrita()).toBeUndefined();
    expect(x.medidas).toHaveLength(2);
  });

  it("sem escrita (scrollback vazio) não grava nada", () => {
    const x = montar();
    x.avanca(500);
    expect(x.medidas).toEqual([]);
  });

  it("sem performance.measure (ambiente antigo) não quebra", () => {
    const c = cronometroTroca({ now: () => 0 } as unknown as Pick<Performance, "now" | "measure">);
    expect(() => c.escrita()?.()).not.toThrow();
  });
});
