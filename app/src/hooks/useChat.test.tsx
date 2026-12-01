import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ChatEvent } from "@contrato/types";
import { asWS, FakeWS } from "@/test/fixtures";
import { useChat } from "./useChat";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };
let SID = "";
let contaSessao = 0;
const ev = (seq: number, p: Partial<ChatEvent> & Pick<ChatEvent, "kind">): ChatEvent => ({ seq, ts: "2026-11-29T12:00:00Z", turn: 1, ...p });
const res = (corpo: unknown, status = 200) => new Response(JSON.stringify(corpo), { status, headers: { "Content-Type": "application/json" } });

interface Chamada {
  metodo: string;
  url: string;
  corpo: unknown;
}
let chamadas: Chamada[];
let historicos: { events: ChatEvent[]; before?: string }[];
let sessao: { status: string };
let cancelamento: number;

beforeEach(() => {
  SID = `0192f000-0000-7000-8000-${String(++contaSessao).padStart(12, "0")}`;
  FakeWS.reset();
  chamadas = [];
  historicos = [{ events: [] }];
  sessao = { status: "ativa" };
  cancelamento = 204;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      const metodo = init?.method ?? "GET";
      chamadas.push({ metodo, url: u, corpo: init?.body ? JSON.parse(String(init.body)) : undefined });
      if (u.includes("/conversation")) return res(historicos.length > 1 ? historicos.shift() : historicos[0]);
      if (u.endsWith("/messages") && metodo === "POST") return res({ client_id: "x", queued: false, duplicate: false }, 202);
      if (/\/messages\/[^/]+$/.test(u) && metodo === "DELETE") return new Response(null, { status: cancelamento });
      if (u.endsWith("/interrupt")) return res({ interrupted: true });
      if (u.match(/\/v1\/sessions\/[^/]+$/)) return res(sessao);
      return res({ error: { code: "nf", message: "?" } }, 404);
    }),
  );
});
afterEach(() => vi.unstubAllGlobals());

const montar = (extra: Partial<Parameters<typeof useChat>[0]> = {}) => renderHook(() => useChat({ cfg, sessionId: SID, WebSocketImpl: asWS, baseDelayMs: 1, maxDelayMs: 2, ...extra }));
const ws = () => FakeWS.instances[FakeWS.instances.length - 1];
const aoVivo = async (e: ChatEvent) => act(async () => ws().recv(JSON.stringify(e)));
const envios = () => chamadas.filter((c) => c.metodo === "POST" && c.url.endsWith("/messages"));

describe("useChat", () => {
  it("carrega o histórico primeiro e só então abre o WebSocket com since = a última seq do histórico", async () => {
    historicos = [{ events: [ev(1, { kind: "message", role: "user", blocks: [{ type: "text", text: "oi" }] }), ev(2, { kind: "message", role: "assistant", blocks: [{ type: "text", text: "olá" }] })] }];
    const { result } = montar();
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    expect(ws().url).toContain("/chat?since=2");
    expect(ws().protocols).toContain("podium.token.tok");
    act(() => ws().open());
    await waitFor(() => expect(result.current.conexao).toBe("conectado"));
    expect(result.current.estado.entradas.map((e) => e.tipo)).toEqual(["usuario", "texto"]);
  });

  it("evento repetido na reconexão não duplica e a queda reconecta com o since novo", async () => {
    const { result } = montar();
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().open());
    await aoVivo(ev(1, { kind: "turn_start" }));
    await aoVivo(ev(2, { kind: "text_delta", text: "a" }));
    await aoVivo(ev(2, { kind: "text_delta", text: "a" }));
    await waitFor(() => expect(result.current.estado.entradas).toHaveLength(1));
    expect(result.current.estado.entradas[0]).toMatchObject({ texto: "a" });
    act(() => ws().drop());
    await waitFor(() => expect(result.current.conexao).toBe("reconectando"));
    await waitFor(() => expect(FakeWS.instances).toHaveLength(2));
    expect(ws().url).toContain("since=2");
  });

  it("gap recarrega o histórico do daemon e o ao vivo segue em cima", async () => {
    const { result } = montar();
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().open());
    await aoVivo(ev(1, { kind: "text_delta", text: "velho" }));
    historicos = [{ events: [ev(10, { kind: "message", role: "assistant", blocks: [{ type: "text", text: "do histórico" }] })] }];
    await act(async () => ws().recv(JSON.stringify({ seq: 0, ts: "", kind: "gap", gap: { oldest_seq: 10, last_seq: 10 } })));
    await waitFor(() => expect(result.current.estado.ultimaSeq).toBe(10));
    await aoVivo(ev(11, { kind: "text_delta", text: "novo" }));
    await waitFor(() => expect(result.current.estado.entradas).toHaveLength(2));
    expect(result.current.estado.entradas.map((e) => (e.tipo === "texto" ? e.texto : ""))).toEqual(["do histórico", "novo"]);
  });

  const fila = (version: number, ...textos: string[]) =>
    ({ seq: 0, ts: "", kind: "queue", queue: { action: "snapshot", version, items: textos.map((t, i) => ({ id: `m${i + 1}`, text: t, ts: "2026-11-30T10:00:00Z" })) } }) as ChatEvent;
  const cancelamentos = () => chamadas.filter((c) => c.metodo === "DELETE");

  it("envia com client_id e sempre ao daemon: com turno em andamento quem enfileira é ele, sem fila local", async () => {
    const { result } = montar();
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().open());
    await act(async () => void (await result.current.enviar("primeira")));
    expect(envios()).toHaveLength(1);
    expect(envios()[0].corpo).toMatchObject({ text: "primeira", client_id: expect.stringMatching(/.{8,}/) });

    await aoVivo(ev(1, { kind: "turn_start" }));
    await waitFor(() => expect(result.current.estado.rodando).toBe(true));
    await act(async () => void (await result.current.enviar("segunda")));
    await act(async () => void (await result.current.enviar("terceira")));
    expect(envios().map((c) => (c.corpo as { text: string }).text)).toEqual(["primeira", "segunda", "terceira"]); // todas foram ao daemon
    expect(result.current.fila).toEqual([]); // a fila só aparece pelo retrato do daemon
  });

  it("a fila é o retrato do daemon: aparece pelo evento queue e só aceita versão igual ou mais nova", async () => {
    const { result } = montar();
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().open());
    await aoVivo(fila(2, "a", "b"));
    await waitFor(() => expect(result.current.fila.map((m) => m.texto)).toEqual(["a", "b"]));
    await aoVivo(fila(1, "velha")); // chegou fora de ordem
    await new Promise((r) => setTimeout(r, 10));
    expect(result.current.fila.map((m) => m.texto)).toEqual(["a", "b"]);
    await aoVivo(fila(3, "b"));
    await waitFor(() => expect(result.current.fila.map((m) => m.texto)).toEqual(["b"]));
    expect(result.current.estado.ultimaSeq).toBe(0); // evento queue não é histórico: não mexe no since
  });

  it("recarregar a tela mostra a fila: o retrato vem na conexão nova, e a conexão que cai limpa a fila até ele voltar", async () => {
    const um = montar();
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().open());
    await aoVivo(fila(4, "esperando"));
    await waitFor(() => expect(um.result.current.fila).toHaveLength(1));
    act(() => ws().drop());
    await waitFor(() => expect(um.result.current.conexao).toBe("reconectando"));
    expect(um.result.current.fila).toEqual([]); // sem conexão a fila é desconhecida
    await waitFor(() => expect(FakeWS.instances).toHaveLength(2));
    act(() => ws().open());
    await aoVivo(fila(4, "esperando")); // o daemon repete o retrato ao reconectar (mesma versão)
    await waitFor(() => expect(um.result.current.fila.map((m) => m.texto)).toEqual(["esperando"]));
    um.unmount();
    const outra = montar(); // outra tela, mesma sessão
    await waitFor(() => expect(FakeWS.instances).toHaveLength(3));
    act(() => ws().open());
    await aoVivo(fila(4, "esperando"));
    await waitFor(() => expect(outra.result.current.fila.map((m) => m.texto)).toEqual(["esperando"]));
  });

  it("cancelar chama DELETE no daemon e tira a mensagem da fila; 404 (já saiu) também tira, sem erro", async () => {
    const { result } = montar();
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().open());
    await aoVivo(fila(1, "desisti", "fica"));
    await waitFor(() => expect(result.current.fila).toHaveLength(2));
    await act(async () => void (await result.current.cancelarFila("m1")));
    expect(cancelamentos().map((c) => c.url)).toEqual([expect.stringMatching(/\/messages\/m1$/)]);
    expect(result.current.fila.map((m) => m.texto)).toEqual(["fica"]);
    cancelamento = 404;
    await act(async () => void (await result.current.cancelarFila("m2")));
    expect(result.current.fila).toHaveLength(0);
    expect(result.current.erro).toBeNull();
  });

  it("cancelar que o daemon recusa por outro motivo mantém a mensagem na fila e avisa o dono", async () => {
    const { result } = montar();
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().open());
    await aoVivo(fila(1, "a"));
    await waitFor(() => expect(result.current.fila).toHaveLength(1));
    cancelamento = 500;
    await act(async () => void (await result.current.cancelarFila("m1")));
    expect(result.current.fila).toHaveLength(1);
    expect(result.current.erro).toBeTruthy();
  });

  it("Parar chama /interrupt e o erro de envio vira mensagem em português para o dono", async () => {
    const { result } = montar();
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().open());
    await act(async () => result.current.parar());
    expect(chamadas.some((c) => c.url.endsWith("/interrupt") && c.metodo === "POST")).toBe(true);

    (fetch as unknown as ReturnType<typeof vi.fn>).mockImplementationOnce(async () => res({ error: { code: "session_in_chat_mode", message: "A sessão está em modo chat." } }, 409));
    let ok = true;
    await act(async () => {
      ok = await result.current.enviar("x");
    });
    expect(ok).toBe(false);
    expect(result.current.erro).toBe("A sessão está em modo chat.");
  });

  it("sessão encerrada: mostra o histórico e não abre WebSocket", async () => {
    historicos = [{ events: [ev(1, { kind: "message", role: "user", blocks: [{ type: "text", text: "fim" }] })] }];
    const { result } = montar({ encerrada: true });
    await waitFor(() => expect(result.current.conexao).toBe("encerrada"));
    expect(FakeWS.instances).toHaveLength(0);
    expect(result.current.estado.entradas).toHaveLength(1);
  });

  it("conexão recusada de início, sessão encerrada no daemon: para de tentar", async () => {
    sessao = { status: "encerrada" };
    const { result } = montar();
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().drop()); // nunca abriu
    await waitFor(() => expect(result.current.conexao).toBe("encerrada"));
    await new Promise((r) => setTimeout(r, 20));
    expect(FakeWS.instances).toHaveLength(1);
  });
  it("envio que o daemon recusa devolve false e o erro, sem deixar nada na fila", async () => {
    const { result } = montar();
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().open());
    await aoVivo(ev(1, { kind: "turn_start" }));
    await waitFor(() => expect(result.current.estado.rodando).toBe(true));
    (fetch as unknown as ReturnType<typeof vi.fn>).mockImplementationOnce(async () => res({ error: { code: "x", message: "O daemon recusou." } }, 500));
    let ok = true;
    await act(async () => void (ok = await result.current.enviar("primeira")));
    expect(ok).toBe(false);
    expect(result.current.erro).toBe("O daemon recusou.");
    expect(result.current.fila).toEqual([]);
  });

  it("a sessão ser encerrada com a tela aberta não apaga a conversa nem reconecta", async () => {
    historicos = [{ events: [ev(1, { kind: "message", role: "user", blocks: [{ type: "text", text: "continua aqui" }] })] }];
    let encerrada = false;
    const { result, rerender } = renderHook(() => useChat({ cfg, sessionId: SID, WebSocketImpl: asWS, baseDelayMs: 1, maxDelayMs: 2, encerrada }));
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().open());
    await waitFor(() => expect(result.current.conexao).toBe("conectado"));
    encerrada = true;
    rerender();
    await waitFor(() => expect(result.current.conexao).toBe("encerrada"));
    expect(result.current.estado.entradas).toHaveLength(1);
    act(() => ws().drop());
    await new Promise((r) => setTimeout(r, 20));
    expect(FakeWS.instances).toHaveLength(1);
    expect(result.current.conexao).toBe("encerrada");
    expect(chamadas.filter((c) => c.url.includes("/conversation"))).toHaveLength(1); // não refez o histórico
  });

  it("histórico inicial que falha é tentado de novo antes de mostrar a conversa vazia", async () => {
    let n = 0;
    const base = (fetch as unknown as ReturnType<typeof vi.fn>).getMockImplementation() as (u: string, i?: RequestInit) => Promise<Response>;
    (fetch as unknown as ReturnType<typeof vi.fn>).mockImplementation(async (url: string, init?: RequestInit) => {
      if (String(url).includes("/conversation") && ++n < 3) return res({ error: { code: "x", message: "daemon subindo" } }, 503);
      return base(url, init);
    });
    historicos = [{ events: [ev(1, { kind: "message", role: "user", blocks: [{ type: "text", text: "veio" }] })] }];
    const { result } = montar();
    await waitFor(() => expect(result.current.estado.entradas).toHaveLength(1));
    expect(n).toBe(3);
    expect(result.current.erro).toBeNull();
  });

  it("depois de 3 falhas do histórico avisa o dono e conecta mesmo assim", async () => {
    const base = (fetch as unknown as ReturnType<typeof vi.fn>).getMockImplementation() as (u: string, i?: RequestInit) => Promise<Response>;
    (fetch as unknown as ReturnType<typeof vi.fn>).mockImplementation(async (url: string, init?: RequestInit) => {
      if (String(url).includes("/conversation")) return res({ error: { code: "x", message: "Não deu." } }, 500);
      return base(url, init);
    });
    const { result } = montar();
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    expect(result.current.erro).toBe("Não deu.");
  });

  it("dois gaps seguidos: o histórico atrasado do primeiro não passa por cima do segundo", async () => {
    const { result } = montar();
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().open());
    let soltarPrimeiro: () => void = () => {};
    const mock = fetch as unknown as ReturnType<typeof vi.fn>;
    mock.mockImplementationOnce(() => new Promise<Response>((r) => (soltarPrimeiro = () => r(res({ events: [ev(5, { kind: "message", role: "assistant", blocks: [{ type: "text", text: "velho" }] })] })))));
    historicos = [{ events: [ev(20, { kind: "message", role: "assistant", blocks: [{ type: "text", text: "atual" }] })] }];
    const gap = JSON.stringify({ seq: 0, ts: "", kind: "gap", gap: { oldest_seq: 1, last_seq: 20 } });
    await act(async () => ws().recv(gap));
    await act(async () => ws().recv(gap));
    await waitFor(() => expect(result.current.estado.ultimaSeq).toBe(20));
    await act(async () => soltarPrimeiro());
    await new Promise((r) => setTimeout(r, 20));
    expect(result.current.estado.ultimaSeq).toBe(20);
    expect(result.current.estado.entradas.map((e) => (e.tipo === "texto" ? e.texto : ""))).toEqual(["atual"]);
  });
  describe("pararEEnviarFila (plano 92)", () => {
    const rodar = async () => {
      const h = montar();
      await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
      act(() => ws().open());
      await waitFor(() => expect(h.result.current.conexao).toBe("conectado"));
      await aoVivo(ev(1, { kind: "turn_start" }));
      await waitFor(() => expect(h.result.current.estado.rodando).toBe(true));
      return h;
    };
    const interrupts = () => chamadas.filter((c) => c.url.endsWith("/interrupt"));

    it("com turno rodando só para: quem entrega a fila junta, em ordem, é o daemon (nada é reenviado pelo app)", async () => {
      const { result } = await rodar();
      await aoVivo(fila(2, "um", "dois"));
      await act(async () => void (await result.current.pararEEnviarFila()));
      expect(interrupts()).toHaveLength(1);
      expect(envios()).toHaveLength(0);
      await aoVivo({ seq: 0, ts: "", kind: "queue", queue: { action: "sent", version: 3, ids: ["m1", "m2"], items: [] } } as ChatEvent);
      await waitFor(() => expect(result.current.fila).toHaveLength(0));
    });

    it("se o parar falha, a fila segue como está no daemon e o erro aparece", async () => {
      const { result } = await rodar();
      await aoVivo(fila(2, "um", "dois"));
      (fetch as unknown as ReturnType<typeof vi.fn>).mockImplementationOnce(async () => res({ error: { code: "x", message: "Falhou parar." } }, 500));
      await act(async () => void (await result.current.pararEEnviarFila()));
      expect(result.current.fila.map((m) => m.texto)).toEqual(["um", "dois"]);
      expect(result.current.erro).toBe("Falhou parar.");
    });

    it("sem turno rodando não faz nada", async () => {
      const { result } = await rodar();
      await aoVivo(ev(2, { kind: "turn_end", turn_end: { stop_reason: "end_turn" } as never }));
      await waitFor(() => expect(result.current.estado.rodando).toBe(false));
      await act(async () => void (await result.current.pararEEnviarFila()));
      expect(interrupts()).toHaveLength(0);
    });
  });
});

describe("useChat: troca de sessão (plano 80)", () => {
  it("o daemon entregou a mensagem à sucessora (rotated_to): o app avisa para ir até ela, senão o prompt nunca aparece", async () => {
    const nova = `${SID.slice(0, -1)}9`;
    const onRotacionou = vi.fn();
    const base = globalThis.fetch as unknown as (u: string, i?: RequestInit) => Promise<Response>;
    vi.stubGlobal("fetch", vi.fn(async (u: string, i?: RequestInit) => (String(u).endsWith("/messages") && i?.method === "POST" ? res({ client_id: "x", queued: false, duplicate: false, rotated_to: nova }, 202) : base(u, i))));
    const { result } = montar({ onRotacionou });
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().open());
    await act(async () => {
      await result.current.enviar("oi");
    });
    expect(onRotacionou).toHaveBeenCalledWith(nova);
  });

  it("sem rotated_to o aviso não dispara", async () => {
    const onRotacionou = vi.fn();
    const { result } = montar({ onRotacionou });
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().open());
    await act(async () => {
      await result.current.enviar("oi");
    });
    expect(onRotacionou).not.toHaveBeenCalled();
  });

  it("trocar a sessão selecionada recomeça a conversa e o envio vai para a nova", async () => {
    let id = SID;
    const B = `${SID.slice(0, -1)}9`;
    historicos = [{ events: [ev(40, { kind: "message", role: "user", blocks: [{ type: "text", text: "de A" }] })] }];
    const { result, rerender } = renderHook(() => useChat({ cfg, sessionId: id, WebSocketImpl: asWS, baseDelayMs: 1, maxDelayMs: 2 }));
    await waitFor(() => expect(FakeWS.instances).toHaveLength(1));
    act(() => ws().open());
    historicos = [{ events: [] }];
    id = B;
    rerender();
    await waitFor(() => expect(FakeWS.instances).toHaveLength(2));
    act(() => ws().open());
    await act(async () => {
      await result.current.enviar("oi B");
    });
    await aoVivo(ev(1, { kind: "message", role: "user", blocks: [{ type: "text", text: "oi B" }] }));
    await aoVivo(ev(2, { kind: "message", role: "assistant", blocks: [{ type: "text", text: "olá B" }] }));
    await waitFor(() => expect(result.current.estado.entradas.map((e) => e.tipo)).toEqual(["usuario", "texto"]));
    expect(envios()[0].url).toContain(B);
  });
});
