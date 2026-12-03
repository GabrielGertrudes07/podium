// Plano 36: Espaço fora do terminal e de campos de texto pula para a próxima sessão que precisa do dono; avisos do sistema com chave.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, configure, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { FakeWS, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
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
let itens = [a, b, c];

function daemon() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const u = String(url);
      if (u.includes("/v1/cost/summary")) return json(summary());
      if (u.includes("/v1/queue")) return json({ items: [] });
      if (u.includes("/v1/sessions")) return json({ items: itens });
      return json({ error: { code: "not_found", message: "?" } }, 404);
    }),
  );
}
const cartao = (s: { id: string }) => document.querySelector<HTMLElement>(`[data-session-id="${s.id}"]`)!;
const selecionada = (s: { id: string }) => cartao(s).classList.contains("bg-superficie-3");

async function montar() {
  daemon();
  const u = userEvent.setup();
  render(<App />);
  await waitFor(() => expect(cartao(a)).toBeTruthy());
  return u;
}

describe("Espaço pula para a próxima que precisa de você (plano 36)", () => {
  beforeEach(() => {
    configure({ asyncUtilTimeout: 4000 });
    itens = [a, b, c];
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

  it("DEFEITO: Espaço no cartão da lista seleciona a que precisa de você; de novo, a parada não lida; de novo, volta", async () => {
    const u = await montar();
    // ao abrir pela primeira vez, as paradas antigas são a base (lidas); a parada que ocorre depois conta
    cartao(a).focus();
    await u.keyboard(" ");
    expect(selecionada(b)).toBe(true);
    await u.keyboard(" "); // só b espera: continua nela
    expect(selecionada(b)).toBe(true);
  });

  it("parada nova (ativa → parada depois de aberto) entra na ordem; ao visitar, deixa de contar", async () => {
    const u = await montar();
    await u.click(cartao(c)); // a primeira sessão (a) não está selecionada quando para: é "não lida"
    const ev = FakeWS.instances.find((w) => w.url.endsWith("/v1/events"))!;
    act(() => ev.open());
    await new Promise((r) => setTimeout(r, 50)); // a conexão recarrega a lista ao abrir; o evento vem depois
    act(() => ev.recv(JSON.stringify({ type: "session.updated", at: "x", data: { ...a, status: "parada", stopped_at: "2026-11-29T12:00:00Z", stopped_reason: "fim_do_turno" } })));
    await waitFor(() => expect(cartao(a).textContent).toContain("parada"));
    cartao(c).focus();
    await u.keyboard(" ");
    expect(selecionada(b)).toBe(true); // precisa_voce primeiro
    await u.keyboard(" ");
    await waitFor(() => expect(selecionada(a)).toBe(true)); // depois a parada não lida
    await u.keyboard(" "); // a já foi vista: só b sobra
    expect(selecionada(b)).toBe(true);
  });

  it("sem ninguém esperando: aviso curto e a seleção não muda", async () => {
    itens = [a];
    const u = await montar();
    cartao(a).focus();
    await u.keyboard(" ");
    expect(await screen.findByText("Nada esperando você agora.")).toBeInTheDocument();
    expect(selecionada(a)).toBe(true);
  });

  it("não rouba o Espaço do terminal nem de campo de texto", async () => {
    const u = await montar();
    const campo = await screen.findByLabelText("campo-do-terminal");
    campo.focus();
    await u.keyboard(" ");
    expect(selecionada(b)).toBe(false);
    const caixa = document.createElement("input");
    document.body.appendChild(caixa);
    caixa.focus();
    fireEvent.keyDown(caixa, { key: " " });
    expect(selecionada(b)).toBe(false);
    caixa.remove();
  });

  it("aparece na paleta de comandos e funciona por ela", async () => {
    const u = await montar();
    await u.keyboard("{Control>}k{/Control}");
    await u.click(await screen.findByRole("option", { name: /Ir para a próxima sessão que precisa de você/ }));
    await waitFor(() => expect(selecionada(b)).toBe(true));
  });

  it("chave de avisos nas configurações: com som → sem som → desligados, lembrada", async () => {
    const u = await montar();
    await u.click(screen.getByRole("button", { name: /^Configurações/ }));
    await u.click(screen.getByRole("button", { name: "Notificações" }));
    expect(screen.getByRole("radio", { name: "Com som" })).toHaveAttribute("aria-checked", "true");
    await u.click(screen.getByRole("radio", { name: "Sem som" }));
    await u.click(screen.getByRole("radio", { name: "Desligados" }));
    expect(screen.getByRole("radio", { name: "Desligados" })).toHaveAttribute("aria-checked", "true");
    expect(screen.getByText(/Agora: Desligados/)).toBeInTheDocument();
    expect(localStorage.getItem("podium.avisos")).toBe("desligados");
  });

  it("aviso do sistema: pergunta aberta de sessão fora de foco notifica com som; desligado não notifica", async () => {
    const enviadas: { titulo: string; silent: boolean }[] = [];
    class NotificationFalsa {
      static permission = "granted";
      constructor(titulo: string, o: { silent: boolean }) {
        enviadas.push({ titulo, silent: o.silent });
      }
    }
    vi.stubGlobal("Notification", NotificationFalsa);
    const u = await montar();
    await u.click(cartao(a));
    const ev = FakeWS.instances.find((w) => w.url.endsWith("/v1/events"))!;
    const ouvir = (s: typeof a, status: string) => act(() => ev.recv(JSON.stringify({ type: "session.status", at: "x", data: { session_id: s.id, status, previous: s.status } })));
    act(() => ev.open());
    ouvir(c, "ativa"); // parada → ativa: nada
    expect(enviadas).toHaveLength(0);
    act(() => ev.recv(JSON.stringify({ type: "session.status", at: "x", data: { session_id: c.id, status: "precisa_voce", previous: "ativa" } })));
    expect(enviadas).toHaveLength(1);
    expect(enviadas[0]).toEqual({ titulo: "Podium: precisa de você", silent: false });
    await u.click(screen.getByRole("button", { name: /^Configurações/ }));
    await u.click(screen.getByRole("button", { name: "Notificações" }));
    await u.click(screen.getByRole("radio", { name: "Sem som" }));
    act(() => ev.recv(JSON.stringify({ type: "session.status", at: "x", data: { session_id: c.id, status: "ativa", previous: "precisa_voce" } })));
    act(() => ev.recv(JSON.stringify({ type: "session.status", at: "x", data: { session_id: c.id, status: "parada", previous: "ativa", stopped_reason: "fim_do_turno" } })));
    expect(enviadas).toHaveLength(2);
    expect(enviadas[1]).toEqual({ titulo: "Podium: sessão terminou o turno", silent: true });
    await u.click(screen.getByRole("radio", { name: "Desligados" }));
    act(() => ev.recv(JSON.stringify({ type: "session.status", at: "x", data: { session_id: c.id, status: "ativa", previous: "parada" } })));
    act(() => ev.recv(JSON.stringify({ type: "session.status", at: "x", data: { session_id: c.id, status: "parada", previous: "ativa", stopped_reason: "fim_do_turno" } })));
    expect(enviadas).toHaveLength(2);
  });
});
