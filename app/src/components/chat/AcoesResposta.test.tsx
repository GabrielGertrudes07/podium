// Plano 86 (H e I): ícone do agente, US$ em verde suave e a barra de ações da resposta. Relógio fixo; expectativas à mão.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ChatEvent } from "@contrato/types";
import { aplicarVarios, ESTADO_VAZIO } from "@/lib/chat/estado";
import { Mensagens } from "./Mensagens";

let seq = 0;
const ev = (p: Partial<ChatEvent> & Pick<ChatEvent, "kind">): ChatEvent => ({ seq: ++seq, ts: "2026-11-30T17:55:00Z", turn: 1, ...p });
const props = { acoes: { decidir: vi.fn() }, temMais: false, carregandoMais: false, onCarregarMais: () => {}, sessaoId: "s1" };
const usuario = (t: string, ts?: string) => ev({ kind: "message", role: "user", blocks: [{ type: "text", text: t }], ...(ts ? { ts } : {}) });
const assistente = (t: string, ts?: string) => ev({ kind: "message", role: "assistant", blocks: [{ type: "text", text: t }], ...(ts ? { ts } : {}) });

/** Conversa: pergunta 1, resposta 1 (ontem), pergunta 2, resposta 2 (há 5 min). */
function conversa(rodando = false) {
  seq = 0;
  let e = aplicarVarios(ESTADO_VAZIO, [
    usuario("primeira pergunta", "2026-11-29T15:00:00Z"),
    assistente("**primeira** resposta", "2026-11-29T15:01:00Z"),
    usuario("segunda pergunta"),
    assistente("segunda resposta"),
  ]);
  if (rodando) e = { ...e, rodando: true };
  return e;
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-11-30T18:00:00Z"));
  localStorage.clear();
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("item H: ícone do agente e US$ suave", () => {
  it("cada resposta do Claude mostra o ícone real do Claude (#d97757); Codex mostra o da OpenAI", () => {
    const { container, rerender } = render(<Mensagens estado={conversa()} {...props} />);
    const icones = screen.getAllByTestId("icone-assistente");
    expect(icones).toHaveLength(2);
    for (const i of icones) {
      expect(within(i).getByRole("img", { name: "Claude Code (Anthropic)" })).toBeTruthy();
      expect(i.querySelector("svg")!.getAttribute("fill")).toBe("#d97757");
    }
    rerender(<Mensagens estado={conversa()} {...props} agent="codex" />);
    expect(container.querySelectorAll('svg[aria-label="Codex (OpenAI)"]')).toHaveLength(2);
  });

  it("rodapé do turno todo em cinza neutro (plano 287): nem o custo é verde, nem 'Interrompido' é laranja", () => {
    seq = 0;
    const e = aplicarVarios(ESTADO_VAZIO, [
      ev({ kind: "turn_end", turn_end: { ok: true, cost_usd: 0.22, input_tokens: 40000, output_tokens: 800, duration_ms: 2000 } }),
      ev({ kind: "turn_end", turn_end: { ok: false, interrupted: true, cost_usd: 0.01, input_tokens: 584, output_tokens: 266, duration_ms: 6000 } }),
    ]);
    render(<Mensagens estado={e} {...props} />);
    const rodapes = screen.getAllByTestId("fim-do-turno");
    expect(rodapes).toHaveLength(2);
    expect(rodapes[0].textContent).toBe("2 s · novo 40 mil · saída 800 · US$ 0,22");
    expect(rodapes[1].textContent).toContain("Interrompido");
    for (const r of rodapes) {
      expect(r.className).toContain("text-muted-foreground");
      expect(r.className).not.toMatch(/text-(wait|aviso|run|err)/);
    }
    for (const c of screen.getAllByTestId("fim-custo")) expect(c.className).not.toMatch(/text-(run|wait|aviso)/);
  });
});

describe("item I: barra de ações da resposta", () => {
  it("cada ação tem nome acessível e tooltip (title)", () => {
    render(<Mensagens estado={conversa()} {...props} onTentarDeNovo={() => {}} />);
    const barra = screen.getAllByTestId("acoes-resposta")[1];
    for (const nome of ["Copiar", "Gostei", "Não gostei", "Tentar de novo"]) {
      const b = within(barra).getByRole("button", { name: nome });
      expect(b.getAttribute("title")).toBe(nome);
    }
  });

  it("a última resposta mostra a barra sempre; as outras só ao passar o mouse (celular: sempre)", () => {
    render(<Mensagens estado={conversa()} {...props} />);
    const [antiga, ultima] = screen.getAllByTestId("acoes-resposta");
    expect(ultima.getAttribute("data-ultima")).toBe("true");
    expect(ultima.className).toContain("opacity-100");
    expect(ultima.className).not.toContain("md:opacity-0");
    expect(antiga.getAttribute("data-ultima")).toBe("false");
    expect(antiga.className).toContain("md:opacity-0");
    expect(antiga.className).toContain("md:group-hover/resposta:opacity-100");
    // alvo de 44 px no celular
    expect(within(antiga).getByRole("button", { name: "Copiar" }).className).toContain("h-11");
  });

  it("Copiar leva o markdown da resposta ao clipboard e confirma 'Copiado'", async () => {
    const u = userEvent.setup({ advanceTimers: vi.advanceTimersByTime }); // instala o clipboard de teste
    const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    render(<Mensagens estado={conversa()} {...props} />);
    await u.click(within(screen.getAllByTestId("acoes-resposta")[0]).getByRole("button", { name: "Copiar" }));
    expect(writeText).toHaveBeenCalledWith("**primeira** resposta");
    expect(within(screen.getAllByTestId("acoes-resposta")[0]).getByRole("button", { name: "Copiado" })).toBeTruthy();
  });

  it("Ouvir fala o texto em pt-BR e vira 'Parar'; Parar cancela a voz", async () => {
    const speak = vi.fn();
    const cancel = vi.fn();
    vi.stubGlobal("speechSynthesis", { speak, cancel });
    vi.stubGlobal("SpeechSynthesisUtterance", class { lang = ""; constructor(public text: string) {} onend: (() => void) | null = null; onerror: (() => void) | null = null; });
    const u = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    render(<Mensagens estado={conversa()} {...props} />);
    const barra = screen.getAllByTestId("acoes-resposta")[1];
    await u.click(within(barra).getByRole("button", { name: "Ouvir" }));
    expect(speak).toHaveBeenCalledTimes(1);
    expect(speak.mock.calls[0][0].lang).toBe("pt-BR");
    expect(speak.mock.calls[0][0].text).toBe("segunda resposta");
    await u.click(within(barra).getByRole("button", { name: "Parar" }));
    expect(cancel).toHaveBeenCalled();
    expect(within(barra).getByRole("button", { name: "Ouvir" })).toBeTruthy();
  });

  it("ouvir a resposta B não cala a B quando a fala da A termina com erro (corrida achada na revisão)", async () => {
    const falas: Array<{ onend: (() => void) | null; onerror: (() => void) | null }> = [];
    const cancel = vi.fn();
    vi.stubGlobal("speechSynthesis", { speak: (u: (typeof falas)[number]) => falas.push(u), cancel, speaking: true });
    vi.stubGlobal("SpeechSynthesisUtterance", class { lang = ""; constructor(public text: string) {} onend: (() => void) | null = null; onerror: (() => void) | null = null; });
    const u = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    render(<Mensagens estado={conversa()} {...props} />);
    const [a, b] = screen.getAllByTestId("acoes-resposta");
    await u.click(within(a).getByRole("button", { name: "Ouvir" }));
    await u.click(within(b).getByRole("button", { name: "Ouvir" }));
    cancel.mockClear();
    act(() => falas[0].onerror?.()); // o erro assíncrono da A chega depois de a B já falar
    expect(within(b).getByRole("button", { name: "Parar" })).toBeTruthy(); // a B segue falando
    expect(cancel).not.toHaveBeenCalled();
  });

  it("sem speechSynthesis o botão Ouvir não aparece", () => {
    vi.stubGlobal("speechSynthesis", undefined);
    // "speechSynthesis" in window continua verdadeiro com undefined; apaga de verdade:
    delete (window as unknown as Record<string, unknown>).speechSynthesis;
    render(<Mensagens estado={conversa()} {...props} />);
    expect(screen.queryByRole("button", { name: "Ouvir" })).toBeNull();
  });

  it("Gostei / Não gostei: marca local que alterna, guardada por mensagem, sem nenhuma chamada de rede", async () => {
    const rede = vi.fn();
    vi.stubGlobal("fetch", rede);
    const u = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const { unmount } = render(<Mensagens estado={conversa()} {...props} />);
    const barra = screen.getAllByTestId("acoes-resposta")[1];
    const gostei = within(barra).getByRole("button", { name: "Gostei" });
    const nao = within(barra).getByRole("button", { name: "Não gostei" });
    expect(gostei.getAttribute("aria-pressed")).toBe("false");
    await u.click(gostei);
    expect(gostei.getAttribute("aria-pressed")).toBe("true");
    await u.click(nao); // troca
    expect(gostei.getAttribute("aria-pressed")).toBe("false");
    expect(nao.getAttribute("aria-pressed")).toBe("true");
    await u.click(nao); // desmarca
    expect(nao.getAttribute("aria-pressed")).toBe("false");
    await u.click(gostei);
    // a primeira resposta não foi afetada, e a marca sobrevive a remontar (localStorage)
    expect(within(screen.getAllByTestId("acoes-resposta")[0]).getByRole("button", { name: "Gostei" }).getAttribute("aria-pressed")).toBe("false");
    unmount();
    render(<Mensagens estado={conversa()} {...props} />);
    expect(within(screen.getAllByTestId("acoes-resposta")[1]).getByRole("button", { name: "Gostei" }).getAttribute("aria-pressed")).toBe("true");
    const guardado = JSON.parse(localStorage.getItem("podium.chat.marcas.v1")!) as Record<string, string>;
    expect(Object.values(guardado)).toEqual(["gostei"]); // uma só marca, a da segunda resposta
    expect(Object.keys(guardado)[0]).toMatch(/^s1:4:[0-9a-z]+$/); // sessão : seq do evento : impressão do texto
    expect(rede).not.toHaveBeenCalled();
  });

  it("Tentar de novo: só na última resposta, reenvia a última mensagem do dono e fica desabilitado com turno rodando", async () => {
    const reenviar = vi.fn();
    const u = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const { rerender } = render(<Mensagens estado={conversa()} {...props} onTentarDeNovo={reenviar} />);
    const [antiga, ultima] = screen.getAllByTestId("acoes-resposta");
    expect(within(antiga).queryByRole("button", { name: "Tentar de novo" })).toBeNull();
    await u.click(within(ultima).getByRole("button", { name: "Tentar de novo" }));
    expect(reenviar).toHaveBeenCalledWith("segunda pergunta");
    rerender(<Mensagens estado={conversa(true)} {...props} onTentarDeNovo={reenviar} />);
    expect((screen.getByRole("button", { name: "Tentar de novo" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("hora relativa na resposta ('ontem', 'há 5 min') com a hora exata de São Paulo no hover", () => {
    render(<Mensagens estado={conversa()} {...props} />);
    const [h1, h2] = screen.getAllByTestId("hora-resposta");
    expect(h1.textContent).toBe("ontem · 29/11 12:01"); // pedido do dono 30/11: hora exata ao lado do relativo
    expect(h1.getAttribute("title")).toBe("29/11/2026 12:01");
    expect(h2.textContent).toBe("há 5 min · 14:55");
    expect(h2.getAttribute("title")).toBe("30/11/2026 14:55");
  });

  it("resposta ainda chegando (streaming) não mostra a barra", () => {
    seq = 0;
    const e = aplicarVarios(ESTADO_VAZIO, [usuario("oi"), ev({ kind: "text_delta", text: "pensando em voz al" })]);
    render(<Mensagens estado={e} {...props} />);
    expect(screen.queryByTestId("acoes-resposta")).toBeNull();
  });
});
