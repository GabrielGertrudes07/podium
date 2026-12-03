// Plano 43: tela de atalhos (?) e marcar como não lida (m).
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { configure, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { FakeWS, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { ATALHOS } from "@/lib/atalhos";
import { App } from "./App";

vi.mock("@/lib/motion", async (orig) => ({ ...(await orig<typeof import("@/lib/motion")>()), fadeIn: () => {} }));
vi.mock("@/components/TerminalView", () => ({
  TerminalView: ({ sessionId }: { sessionId: string }) => (
    <div data-testid="terminal-mock">
      <input aria-label="campo-do-terminal" className="xterm" />
      {sessionId}
    </div>
  ),
}));

const a = sess({ title: "Alfa ativa", status: "ativa" });
const b = sess({ title: "Beta pergunta", status: "precisa_voce", updated_at: "2026-11-29T10:00:00Z" });
const c = sess({ title: "Gama parada", status: "parada", stopped_at: "2026-11-29T09:00:00Z", updated_at: "2026-11-29T09:00:00Z" });

const cartao = (s: { id: string }) => document.querySelector<HTMLElement>(`[data-session-id="${s.id}"]`)!;
const selecionada = (s: { id: string }) => cartao(s).classList.contains("bg-superficie-3");
const ponto = (s: { id: string }) => cartao(s).querySelector('[data-testid="ponto-nao-lida"]');

async function montar() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const u = String(url);
      if (u.includes("/v1/cost/summary")) return json(summary());
      if (u.includes("/v1/queue")) return json({ items: [] });
      if (u.includes("/v1/sessions")) return json({ items: [a, b, c] });
      return json({ error: { code: "not_found", message: "?" } }, 404);
    }),
  );
  const u = userEvent.setup();
  render(<App />);
  await waitFor(() => expect(cartao(a)).toBeTruthy());
  return u;
}

describe("plano 43", () => {
  beforeEach(() => {
    configure({ asyncUtilTimeout: 4000 });
    localStorage.clear();
    localStorage.setItem("podium.config", JSON.stringify({ addr: "http://127.0.0.1:7420", token: "tok" }));
    FakeWS.reset();
    vi.stubGlobal("WebSocket", FakeWS);
    vi.spyOn(document, "hasFocus").mockReturnValue(true);
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("DEFEITO: ? abre o diálogo com os atalhos reais agrupados e Esc fecha", async () => {
    const u = await montar();
    cartao(a).focus();
    await u.keyboard("?");
    const d = await screen.findByRole("dialog", { name: "Atalhos de teclado" });
    for (const g of ["Lista", "Sessão", "Fila", "Tela inteira", "Global"]) expect(d.querySelector(`section[aria-label="${g}"]`)).toBeTruthy();
    for (const at of ATALHOS) expect(d.textContent).toContain(at.descricao);
    await u.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Atalhos de teclado" })).toBeNull());
  });

  it("? não abre com o foco no terminal nem em campo de texto", async () => {
    const u = await montar();
    const campo = await screen.findByLabelText("campo-do-terminal");
    campo.focus();
    await u.keyboard("?");
    const caixa = document.createElement("input");
    document.body.appendChild(caixa);
    caixa.focus();
    fireEvent.keyDown(caixa, { key: "?", shiftKey: true });
    caixa.remove();
    expect(screen.queryByRole("dialog", { name: "Atalhos de teclado" })).toBeNull();
  });

  it("item 'Atalhos de teclado' na paleta abre o diálogo", async () => {
    const u = await montar();
    await u.keyboard("{Control>}k{/Control}");
    await u.click(await screen.findByRole("option", { name: /Atalhos de teclado/ }));
    expect(await screen.findByRole("dialog", { name: "Atalhos de teclado" })).toBeInTheDocument();
  });

  it("DEFEITO: m devolve a parada à fila do Espaço com ponto na lista; vê-la de novo marca lida", async () => {
    const u = await montar();
    await u.click(cartao(c));
    expect(ponto(c)).toBeNull(); // base lida na primeira abertura
    cartao(c).focus();
    await u.keyboard("m");
    await waitFor(() => expect(ponto(c)).not.toBeNull());
    await u.keyboard(" "); // fila: b (espera) e c (não lida): depois de c vem b
    expect(selecionada(b)).toBe(true);
    await u.keyboard(" "); // depois de b vem c: abrir c o marca lida
    await waitFor(() => expect(selecionada(c)).toBe(true));
    await waitFor(() => expect(ponto(c)).toBeNull());
  });

  it("m pelo menu de contexto e pela paleta; em sessão não parada só avisa", async () => {
    const u = await montar();
    await u.click(cartao(c));
    await u.keyboard("{Control>}k{/Control}");
    await u.click(await screen.findByRole("option", { name: /Marcar a sessão como não lida/ }));
    await waitFor(() => expect(ponto(c)).not.toBeNull());
    await u.click(cartao(a));
    cartao(a).focus();
    await u.keyboard("m");
    expect(await screen.findByText("Só uma sessão parada pode ficar não lida.")).toBeInTheDocument();
    expect(ponto(a)).toBeNull();
  });
});
