import { describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ChatEvent } from "@contrato/types";
import { aplicarVarios, ESTADO_VAZIO } from "@/lib/chat/estado";
import { Mensagens, resumoDoAviso } from "./Mensagens";

let seq = 0;
const ev = (p: Partial<ChatEvent> & Pick<ChatEvent, "kind">): ChatEvent => ({ seq: ++seq, ts: "2026-11-29T12:00:00Z", turn: 1, ...p });
const acoes = { decidir: vi.fn() };
const props = { acoes, temMais: false, carregandoMais: false, onCarregarMais: () => {} };

/** jsdom não tem layout: o teste dita a geometria da rolagem. */
function geometria(el: HTMLElement, { altura, visivel, topo }: { altura: number; visivel: number; topo: number }) {
  Object.defineProperty(el, "scrollHeight", { configurable: true, value: altura });
  Object.defineProperty(el, "clientHeight", { configurable: true, value: visivel });
  el.scrollTop = topo;
  fireEvent.scroll(el);
}

describe("Mensagens", () => {
  it("não puxa a lista para baixo se o dono subiu; avisa '↓ novas' e o clique leva ao fim", async () => {
    seq = 0;
    const u = userEvent.setup();
    const e1 = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "message", role: "user", blocks: [{ type: "text", text: "oi" }] })]);
    const { rerender } = render(<Mensagens estado={e1} {...props} />);
    const rol = screen.getByTestId("chat-rolagem");
    geometria(rol, { altura: 2000, visivel: 500, topo: 100 }); // o dono subiu (faltam 1400 px para o fim)
    expect(screen.queryByTestId("chat-novas")).toBeNull();

    const e2 = aplicarVarios(e1, [ev({ kind: "text_delta", text: "resposta nova" })]);
    rerender(<Mensagens estado={e2} {...props} />);
    expect(rol.scrollTop).toBe(100); // não pulou
    expect(screen.getByTestId("chat-novas")).toBeTruthy();

    Object.defineProperty(rol, "scrollHeight", { configurable: true, value: 2400 });
    await u.click(screen.getByTestId("chat-novas"));
    expect(rol.scrollTop).toBe(2400);
    expect(screen.queryByTestId("chat-novas")).toBeNull();
  });

  it("subir um pouco com a roda (dentro da margem do fim) para o acompanhamento: texto novo não puxa de volta", () => {
    seq = 0;
    const e1 = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "text_delta", text: "a" })]);
    const { rerender } = render(<Mensagens estado={e1} {...props} />);
    const rol = screen.getByTestId("chat-rolagem");
    geometria(rol, { altura: 1000, visivel: 500, topo: 500 }); // no fim
    fireEvent.wheel(rol, { deltaY: -40 }); // o dono gira a roda para cima
    geometria(rol, { altura: 1000, visivel: 500, topo: 460 }); // subiu 40 px (ainda a menos de 80 px do fim)
    Object.defineProperty(rol, "scrollHeight", { configurable: true, value: 1200 });
    act(() => rerender(<Mensagens estado={aplicarVarios(e1, [ev({ kind: "text_delta", text: "b" })])} {...props} />));
    expect(rol.scrollTop).toBe(460); // não puxou
    expect(screen.getByTestId("chat-novas")).toBeTruthy();
    // voltou até o fim com a roda: volta a acompanhar
    geometria(rol, { altura: 1200, visivel: 500, topo: 700 });
    Object.defineProperty(rol, "scrollHeight", { configurable: true, value: 1300 });
    act(() => rerender(<Mensagens estado={aplicarVarios(e1, [ev({ kind: "text_delta", text: "bc" })])} {...props} />));
    expect(rol.scrollTop).toBe(1300);
  });

  it("no fim da lista acompanha o texto que chega, sem aviso", () => {
    seq = 0;
    const e1 = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "text_delta", text: "a" })]);
    const { rerender } = render(<Mensagens estado={e1} {...props} />);
    const rol = screen.getByTestId("chat-rolagem");
    geometria(rol, { altura: 1000, visivel: 500, topo: 500 }); // no fim
    Object.defineProperty(rol, "scrollHeight", { configurable: true, value: 1200 });
    act(() => rerender(<Mensagens estado={aplicarVarios(e1, [ev({ kind: "text_delta", text: "b" })])} {...props} />));
    expect(rol.scrollTop).toBe(1200);
    expect(screen.queryByTestId("chat-novas")).toBeNull();
  });

  it("carregar mensagens antigas (entram na frente) não dispara '↓ novas'", () => {
    seq = 0;
    const nova = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "message", role: "user", blocks: [{ type: "text", text: "recente" }] })]);
    const { rerender } = render(<Mensagens estado={nova} {...props} />);
    geometria(screen.getByTestId("chat-rolagem"), { altura: 2000, visivel: 500, topo: 100 });
    const velha = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "message", role: "user", blocks: [{ type: "text", text: "antiga" }] })]);
    rerender(<Mensagens estado={{ ...nova, entradas: [...velha.entradas, ...nova.entradas] }} {...props} />);
    expect(screen.queryByTestId("chat-novas")).toBeNull();
  });

  it("plano 87: o rodapé do turno mostra tokens e custo SÓ daquele turno, com o cache à parte", () => {
    seq = 0;
    const e = aplicarVarios(ESTADO_VAZIO, [
      ev({ kind: "message", role: "assistant", blocks: [{ type: "text", text: "oi" }] }),
      ev({ kind: "turn_end", turn_end: { ok: true, cost_usd: 0.01, input_tokens: 40_700, cache_read_tokens: 39_000, output_tokens: 100, duration_ms: 2000 } }),
    ]);
    render(<Mensagens estado={e} {...props} />);
    expect(screen.getByTestId("fim-do-turno").textContent).toBe("2 s · novo 1,7 mil · cache 39 mil · saída 100 · US$ 0,01");
  });

  it("markdown: link inerte, HTML cru como texto, código com Copiar", () => {
    seq = 0;
    const md = "[clique](https://exemplo.com) <script>alert(1)</script>\n\n```go\nfmt.Println(1)\n```";
    const e = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "message", role: "assistant", blocks: [{ type: "text", text: md }] })]);
    const { container } = render(<Mensagens estado={e} {...props} />);
    expect(container.querySelector("script")).toBeNull();
    expect(container.textContent).toContain("<script>alert(1)</script>");
    expect(screen.getByRole("button", { name: "Copiar código" })).toBeTruthy();
    const link = container.querySelector("a");
    if (link) expect(link.getAttribute("href") ?? "").not.toMatch(/^javascript:/i);
  });

  it("permissão aberta aparece com Permitir/Negar e chama a decisão com o id do pedido", async () => {
    seq = 0;
    const u = userEvent.setup();
    const e = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "ask", ask: { queue_id: "q-9", kind: "permission", tool: "Bash", description: "rm -rf build" } })]);
    render(<Mensagens estado={e} {...props} />);
    await u.click(screen.getByRole("button", { name: /permitir/i }));
    expect(acoes.decidir).toHaveBeenCalledWith("q-9", "aprovar");
  });

  it("irAoPendente (push): com um cartão do ask e outro no rodapé (pedido da fila), rola até o ÚLTIMO pendente, o que está embaixo e decide a conversa", () => {
    seq = 0;
    const alvos: HTMLElement[] = [];
    Element.prototype.scrollIntoView = function (this: HTMLElement) {
      alvos.push(this);
    };
    const e1 = aplicarVarios(ESTADO_VAZIO, [
      ev({ kind: "message", role: "user", blocks: [{ type: "text", text: "oi" }] }),
      ev({ kind: "ask", ask: { queue_id: "q-1", kind: "permission", tool: "Bash", input: { command: "ls" } } }),
    ]);
    const rodape = <div data-testid="rodape-pedidos"><div data-pendente="true" data-testid="cartao-pedido">pedido da fila</div></div>;
    render(<Mensagens estado={e1} {...props} rodape={rodape} irAoPendente />);
    expect(alvos).toHaveLength(1);
    expect(alvos[0]).toBe(screen.getByTestId("cartao-pedido"));
  });

  it("irAoPendente (push): o cartão do pedido que chega DEPOIS (fila carrega separado) também recebe a rolagem, se o dono ainda está no cartão anterior", () => {
    seq = 0;
    const alvos: HTMLElement[] = [];
    Element.prototype.scrollIntoView = function (this: HTMLElement) {
      alvos.push(this);
    };
    const e1 = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "ask", ask: { queue_id: "q-1", kind: "permission", tool: "Bash", input: { command: "ls" } } })]);
    const { rerender } = render(<Mensagens estado={e1} {...props} irAoPendente />);
    expect(alvos).toHaveLength(1); // rolou ao cartão do ask
    const rodape = <div data-pendente="true" data-testid="cartao-pedido">pedido da fila</div>;
    rerender(<Mensagens estado={e1} {...props} rodape={rodape} irAoPendente />);
    expect(alvos).toHaveLength(2);
    expect(alvos[1]).toBe(screen.getByTestId("cartao-pedido"));
    rerender(<Mensagens estado={e1} {...props} rodape={<div data-pendente="true" data-testid="cartao-pedido">pedido da fila</div>} irAoPendente />);
    expect(alvos).toHaveLength(2); // o mesmo cartão não rola de novo
  });

  it("irAoPendente (push): se o dono já saiu do cartão, um pendente novo não puxa a tela de volta", () => {
    seq = 0;
    const alvos: HTMLElement[] = [];
    Element.prototype.scrollIntoView = function (this: HTMLElement) {
      alvos.push(this);
    };
    const e1 = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "ask", ask: { queue_id: "q-1", kind: "permission", tool: "Bash", input: { command: "ls" } } })]);
    const { rerender, container } = render(<Mensagens estado={e1} {...props} irAoPendente />);
    expect(alvos).toHaveLength(1);
    const rol = screen.getByTestId("chat-rolagem");
    rol.getBoundingClientRect = () => ({ top: 0, bottom: 500, left: 0, right: 300, width: 300, height: 500, x: 0, y: 0, toJSON: () => ({}) });
    container.querySelector<HTMLElement>('[data-pendente="true"]')!.getBoundingClientRect = () => ({ top: -900, bottom: -800, left: 0, right: 300, width: 300, height: 100, x: 0, y: -900, toJSON: () => ({}) }); // o dono rolou para longe
    rerender(<Mensagens estado={e1} {...props} rodape={<div data-pendente="true">pedido da fila</div>} irAoPendente />);
    expect(alvos).toHaveLength(1);
  });

  it("irAoPendente (push): se o conteúdo cresce depois da rolagem, o cartão é recentralizado até o dono mexer na tela", () => {
    seq = 0;
    const alvos: HTMLElement[] = [];
    Element.prototype.scrollIntoView = function (this: HTMLElement) {
      alvos.push(this);
    };
    let cresceu: () => void = () => {};
    const RO = globalThis.ResizeObserver;
    globalThis.ResizeObserver = class {
      constructor(cb: () => void) {
        cresceu = cb;
      }
      observe() {}
      disconnect() {}
      unobserve() {}
    } as unknown as typeof ResizeObserver;
    try {
      const e1 = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "ask", ask: { queue_id: "q-1", kind: "permission", tool: "Bash", input: { command: "ls" } } })]);
      render(<Mensagens estado={e1} {...props} irAoPendente />);
      expect(alvos).toHaveLength(1);
      act(() => cresceu()); // markdown/imagem carregou e empurrou o cartão
      expect(alvos).toHaveLength(2);
      expect(alvos[1]).toBe(alvos[0]);
      fireEvent.wheel(screen.getByTestId("chat-rolagem"), { deltaY: 40 }); // o dono mexeu: solta
      act(() => cresceu());
      expect(alvos).toHaveLength(2);
    } finally {
      globalThis.ResizeObserver = RO;
    }
  });

  it("irAoPendente (push): rola até o primeiro cartão pendente, uma vez, e não deixa o streaming puxar a lista ao fim", () => {
    seq = 0;
    const rolar = vi.fn();
    Element.prototype.scrollIntoView = rolar;
    const e1 = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "message", role: "user", blocks: [{ type: "text", text: "oi" }] })]);
    const pedido = ev({ kind: "ask", ask: { queue_id: "q-1", kind: "permission", tool: "Bash", input: { command: "ls" } } });
    const { rerender, container } = render(<Mensagens estado={e1} {...props} irAoPendente />);
    expect(rolar).not.toHaveBeenCalled(); // ainda não há cartão: espera
    const e2 = aplicarVarios(e1, [pedido]);
    rerender(<Mensagens estado={e2} {...props} irAoPendente />);
    expect(rolar).toHaveBeenCalledTimes(1);
    expect(rolar).toHaveBeenCalledWith({ block: "center" });
    expect(container.querySelector('[data-pendente="true"]')).not.toBeNull();
    rerender(<Mensagens estado={aplicarVarios(e2, [ev({ kind: "text_delta", text: "mais" })])} {...props} irAoPendente />);
    expect(rolar).toHaveBeenCalledTimes(1); // uma vez só
  });

  it("irAoPendente numérico: um segundo aviso (número novo) com a sessão já aberta rola de novo ao cartão pendente", () => {
    seq = 0;
    const rolar = vi.fn();
    Element.prototype.scrollIntoView = rolar;
    const e = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "ask", ask: { queue_id: "q-1", kind: "permission", tool: "Bash", input: { command: "ls" } } })]);
    const { rerender } = render(<Mensagens estado={e} {...props} irAoPendente={1} />);
    expect(rolar).toHaveBeenCalledTimes(1);
    rerender(<Mensagens estado={e} {...props} irAoPendente={1} />);
    expect(rolar).toHaveBeenCalledTimes(1); // mesmo aviso: não repete
    rerender(<Mensagens estado={e} {...props} irAoPendente={2} />);
    expect(rolar).toHaveBeenCalledTimes(2); // aviso novo: rola de novo
  });

  it("sem irAoPendente nenhum cartão rola a tela, e cartão já decidido não é 'pendente'", () => {
    seq = 0;
    const rolar = vi.fn();
    Element.prototype.scrollIntoView = rolar;
    const e = aplicarVarios(ESTADO_VAZIO, [
      ev({ kind: "ask", ask: { queue_id: "q-1", kind: "permission", tool: "Bash", input: { command: "ls" } } }),
      ev({ kind: "ask_resolved", resolved: { queue_id: "q-1", decision: "aprovar", by: "dono" } }),
    ]);
    const { container } = render(<Mensagens estado={e} {...props} />);
    expect(rolar).not.toHaveBeenCalled();
    expect(container.querySelector('[data-pendente="true"]')).toBeNull();
  });

  // Plano 84 (R2-2): "tokens" é jargão; o número só no hover.
  it("'Pensou' vem em palavras por faixa, sem 'tokens' na tela; os tokens ficam no hover", () => {
    seq = 0;
    const e = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "thinking", tokens: 312 })]);
    render(<Mensagens estado={e} {...props} />);
    const p = screen.getByTestId("pensou");
    expect(p.textContent).toBe("Pensou um pouco");
    expect(p).not.toHaveTextContent(/token|~/);
    expect(p).toHaveAttribute("title", expect.stringContaining("312 tokens"));
  });

  describe("rodapé dentro da rolagem (plano 15)", () => {
    class ROFalso {
      static ativos: ROFalso[] = [];
      constructor(public cb: () => void) { ROFalso.ativos.push(this); }
      observe() {}
      disconnect() {}
    }
    it("o rodapé fica dentro de chat-rolagem; se o dono está no fim e ele cresce, continua no fim; se subiu, não puxa", () => {
      seq = 0;
      const original = globalThis.ResizeObserver;
      ROFalso.ativos = [];
      globalThis.ResizeObserver = ROFalso as never;
      try {
        const e1 = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "message", role: "user", blocks: [{ type: "text", text: "oi" }] })]);
        render(<Mensagens estado={e1} {...props} rodape={<div data-testid="cartao" />} />);
        const rol = screen.getByTestId("chat-rolagem");
        expect(rol.contains(screen.getByTestId("cartao"))).toBe(true);
        geometria(rol, { altura: 1000, visivel: 500, topo: 500 });
        Object.defineProperty(rol, "scrollHeight", { configurable: true, value: 1400 });
        act(() => ROFalso.ativos.forEach((r) => r.cb()));
        expect(rol.scrollTop).toBe(1400);
        geometria(rol, { altura: 1400, visivel: 500, topo: 200 });
        Object.defineProperty(rol, "scrollHeight", { configurable: true, value: 1800 });
        act(() => ROFalso.ativos.forEach((r) => r.cb()));
        expect(rol.scrollTop).toBe(200);
      } finally {
        globalThis.ResizeObserver = original;
      }
    });
  });

  // Plano 172: "[Podium] …" vira uma linha discreta; o texto completo continua a um clique.
  it("aviso [Podium] é uma linha recolhida (primeira frase) e o texto completo aparece ao expandir", async () => {
    seq = 0;
    const u = userEvent.setup();
    const longo = "[Podium] A executora do plano 172 terminou. Veja o PR em /Users/x/podium/.podium/esforcos/podium/172-plano.md e confira por leitura.";
    const e = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "message", role: "user", blocks: [{ type: "text", text: longo }] })]);
    render(<Mensagens {...props} estado={e} />);
    const aviso = screen.getByTestId("aviso-podium");
    expect(screen.queryByTestId("msg-usuario")).toBeNull();
    const botao = aviso.querySelector("button")!;
    expect(botao).toHaveTextContent("A executora do plano 172 terminou.");
    expect(aviso.textContent).not.toContain("/Users/x/podium");
    expect(botao.getAttribute("aria-expanded")).toBe("false");
    await u.click(botao);
    expect(screen.getByText(longo)).toBeTruthy();
  });

  it("resumoDoAviso: tira o prefixo, corta na primeira frase e limita o tamanho", () => {
    expect(resumoDoAviso("[Podium] Oi. Resto")).toBe("Oi.");
    expect(resumoDoAviso("[Podium] sem ponto final\noutra linha")).toBe("sem ponto final");
    expect(resumoDoAviso("[Podium] " + "a".repeat(200)).length).toBe(90);
  });

  it("mensagem comum do dono continua bolha (e não vira aviso)", () => {
    seq = 0;
    const e = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "message", role: "user", blocks: [{ type: "text", text: "oi [Podium] no meio" }] })]);
    render(<Mensagens {...props} estado={e} />);
    expect(screen.getByTestId("msg-usuario")).toBeTruthy();
    expect(screen.queryByTestId("aviso-podium")).toBeNull();
  });

  it("aviso [Podium] que pede ação abre sozinho; o informativo fica recolhido", () => {
    seq = 0;
    const pede = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "message", role: "user", blocks: [{ type: "text", text: "[Podium] A filha 3 precisa de você: aprove a permissão." }] })]);
    const { unmount } = render(<Mensagens {...props} estado={pede} />);
    expect(screen.getByTestId("aviso-podium").querySelector("button")!.getAttribute("aria-expanded")).toBe("true");
    unmount();
    seq = 0;
    const info = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "message", role: "user", blocks: [{ type: "text", text: "[Podium] A filha 3 concluiu. Tudo certo." }] })]);
    render(<Mensagens {...props} estado={info} />);
    expect(screen.getByTestId("aviso-podium").querySelector("button")!.getAttribute("aria-expanded")).toBe("false");
  });
});
