// Plano 30: Enter abre a sessão em tela inteira dentro da janela; Ctrl+Q (ou o botão da barra) volta ao layout de antes.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, configure, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { FakeWS, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { App } from "./App";

vi.mock("@/lib/motion", async (orig) => ({ ...(await orig<typeof import("@/lib/motion")>()), fadeIn: () => {} }));
vi.mock("@/components/TerminalView", () => ({
  TerminalView: ({ sessionId, focar, onFoco, onSair }: { sessionId: string; focar?: boolean; onFoco?: (v: boolean) => void; onSair?: () => void }) => (
    <div data-testid="terminal-mock" data-focar={focar ? "sim" : "nao"}>
      {sessionId}
      <button type="button" onClick={() => onFoco?.(true)}>
        mock-ganhou-foco
      </button>
      <button type="button" onClick={() => { onFoco?.(false); onSair?.(); }}>
        mock-ctrl-q
      </button>
    </div>
  ),
}));

const a = sess({ title: "Primeira sessão", status: "ativa", cost_usd: 2.5 });
const b = sess({ title: "Segunda sessão", status: "ativa" });
let itens = [a, b];

function daemon() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const u = String(url);
      if (u.includes("/v1/cost/summary")) return json(summary());
      if (u.includes("/v1/sessions")) return json({ items: itens });
      return json({ error: { code: "not_found", message: "?" } }, 404);
    }),
  );
}
const cartao = (s: { id: string }) => document.querySelector<HTMLElement>(`[data-session-id="${s.id}"]`)!;
const centro = () => screen.getByRole("main", { name: "Terminal" });
const emTela = () => centro().getAttribute("data-tela-inteira") === "true";
const colunas = () => screen.getByTestId("colunas");

async function montar() {
  daemon();
  const u = userEvent.setup();
  render(<App />);
  await screen.findByTestId("terminal-mock");
  await waitFor(() => expect(cartao(a)).toBeTruthy());
  return u;
}

describe("tela inteira (plano 30)", () => {
  beforeEach(() => {
    configure({ asyncUtilTimeout: 4000 });
    itens = [a, b];
    localStorage.clear();
    localStorage.setItem("podium.config", JSON.stringify({ addr: "http://127.0.0.1:7420", token: "tok" }));
    FakeWS.reset();
    vi.stubGlobal("WebSocket", FakeWS);
  });
  afterEach(() => vi.unstubAllGlobals());

  it("Enter na lista entra em tela inteira: barra fina com título, estado, custo e 'Ctrl+Q volta'; terminal recebe o foco; a lista fica fora do alcance", async () => {
    const u = await montar();
    expect(emTela()).toBe(false);
    expect(screen.queryByTestId("barra-tela-inteira")).not.toBeInTheDocument();
    cartao(a).focus();
    await u.keyboard("{Enter}");
    expect(emTela()).toBe(true);
    const barra = screen.getByTestId("barra-tela-inteira");
    expect(barra).toHaveTextContent("Primeira sessão");
    expect(barra).toHaveTextContent("US$ 2,50");
    expect(barra.textContent).not.toMatch(/calibrando|da semana|das 5 h|sem estimativa/i); // plano 34: sem estimativa de % do plano
    const sair = within(barra).getByRole("button", { name: /Sair da tela inteira/ }); // plano 73: saída óbvia, com ícone e texto, sem depender de hover
    expect(sair).toBeVisible();
    expect(sair).toHaveTextContent("Sair da tela inteira");
    expect(sair).toHaveTextContent("Ctrl+Q");
    expect(sair.querySelector("svg")).not.toBeNull();
    expect(screen.getByTestId("terminal-mock")).toHaveAttribute("data-focar", "sim");
    // cabeçalho com abas e as colunas laterais saem do alcance (teclado e leitor de tela)
    expect(screen.queryByTestId("cabecalho-sessao")).not.toBeInTheDocument();
    expect(colunas()).toHaveClass("[&>*:not(main)]:invisible"); // tudo da linha de colunas, exceto o terminal
    expect(screen.getByRole("banner")).toHaveClass("invisible");
  });

  it("Ctrl+Q volta: mesma sessão selecionada, mesma largura da lista, aba de antes, foco no cartão", async () => {
    const u = await montar();
    await u.click(cartao(b));
    await u.click(screen.getByRole("tab", { name: "Custo" })); // aba antes de entrar
    colunas().style.setProperty("--col-esq", "333px");
    const antes = colunas().style.getPropertyValue("--col-esq");
    cartao(b).focus();
    await u.keyboard("{Enter}");
    expect(emTela()).toBe(true);
    expect(screen.getByTestId("terminal-mock")).toHaveTextContent(b.id); // entrar força o terminal, mesmo vindo da aba Custo
    await u.click(screen.getByText("mock-ctrl-q"));
    expect(emTela()).toBe(false);
    expect(screen.queryByTestId("barra-tela-inteira")).not.toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Custo", selected: true })).toBeInTheDocument();
    expect(colunas().style.getPropertyValue("--col-esq")).toBe(antes);
    expect(cartao(b)).toHaveClass("bg-superficie-3"); // continua a selecionada
    expect(document.activeElement).toBe(cartao(b));
    expect(screen.queryByTestId("terminal-mock")).not.toBeInTheDocument(); // a aba Custo não tem terminal
  });

  it("o botão da barra volta (para quem não sabe o atalho e para o celular)", async () => {
    const u = await montar();
    cartao(a).focus();
    await u.keyboard("{Enter}");
    await u.click(screen.getByRole("button", { name: /Sair da tela inteira/ }));
    expect(emTela()).toBe(false);
    expect(document.activeElement).toBe(cartao(a));
  });

  it("Esc sai da tela inteira com o foco fora do terminal; dentro do terminal, em campo ou em diálogo o Esc não sai (é do agente/do campo)", async () => {
    const u = await montar();
    cartao(a).focus();
    await u.keyboard("{Enter}");
    expect(emTela()).toBe(true);
    // dentro do terminal (.xterm) o Esc pertence ao agente: interromperia o turno
    const xterm = document.createElement("div");
    xterm.className = "xterm";
    centro().appendChild(xterm);
    fireEvent.keyDown(xterm, { key: "Escape" });
    expect(emTela()).toBe(true);
    // campo de texto e diálogo fecham a si mesmos
    const campo = document.createElement("input");
    centro().appendChild(campo);
    fireEvent.keyDown(campo, { key: "Escape" });
    expect(emTela()).toBe(true);
    // fora do terminal: sai e devolve o foco ao cartão
    fireEvent.keyDown(screen.getByRole("button", { name: /Sair da tela inteira/ }), { key: "Escape" });
    expect(emTela()).toBe(false);
    expect(document.activeElement).toBe(cartao(a));
  });

  it("Esc na lista (fora da tela inteira) não abre nem fecha nada", async () => {
    const u = await montar();
    await u.click(cartao(b));
    fireEvent.keyDown(document.body, { key: "Escape" });
    expect(emTela()).toBe(false);
    expect(cartao(b)).toHaveClass("bg-superficie-3");
  });

  it("Ctrl+Q com o foco fora do terminal (na barra) também volta; ⌘Q não faz nada no app", async () => {
    const u = await montar();
    cartao(a).focus();
    await u.keyboard("{Enter}");
    fireEvent.keyDown(screen.getByRole("button", { name: /Sair da tela inteira/ }), { key: "q", metaKey: true });
    expect(emTela()).toBe(true);
    fireEvent.keyDown(screen.getByRole("button", { name: /Sair da tela inteira/ }), { key: "q", ctrlKey: true });
    expect(emTela()).toBe(false);
  });

  it("Ctrl+Q fora da tela inteira não faz nada de estranho (nada abre, nada fecha, seleção igual)", async () => {
    const u = await montar();
    await u.click(cartao(b));
    fireEvent.keyDown(document.body, { key: "q", ctrlKey: true });
    fireEvent.keyDown(cartao(b), { key: "q", ctrlKey: true });
    expect(emTela()).toBe(false);
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(cartao(b)).toHaveClass("bg-superficie-3");
  });

  it("clique simples só seleciona; duplo clique no cartão (fora do título) entra; duplo clique no título renomeia e não entra", async () => {
    const u = await montar();
    await u.click(cartao(a));
    expect(emTela()).toBe(false);
    await u.dblClick(within(cartao(a)).getByText("Primeira sessão"));
    expect(emTela()).toBe(false);
    expect(within(cartao(a)).getByRole("textbox")).toBeInTheDocument(); // plano 19: título vira campo
    fireEvent.keyDown(within(cartao(a)).getByRole("textbox"), { key: "Escape" });
    await u.dblClick(within(cartao(a)).getByTestId("modelo-cartao")); // plano 79: o card não tem mais subtítulo; o modelo é outra área fora do título
    expect(emTela()).toBe(true);
  });

  it("botão 'Tela inteira' no cabeçalho entra sem teclado (celular/PWA)", async () => {
    const u = await montar();
    await u.click(within(screen.getByTestId("cabecalho-sessao")).getByRole("button", { name: /Tela inteira/ }));
    expect(emTela()).toBe(true);
    expect(screen.getByTestId("terminal-mock")).toHaveAttribute("data-focar", "sim");
  });

  it("sessão encerrada durante a tela inteira: volta à lista com aviso curto, sem erro", async () => {
    const u = await montar();
    const ev = FakeWS.instances.find((w) => w.url.endsWith("/v1/events"))!;
    act(() => ev.open());
    cartao(a).focus();
    await u.keyboard("{Enter}");
    expect(emTela()).toBe(true);
    act(() => ev.recv(JSON.stringify({ type: "session.status", at: "2026-11-29T12:00:00Z", data: { session_id: a.id, status: "encerrada", previous: "ativa" } })));
    await waitFor(() => expect(emTela()).toBe(false));
    expect(screen.getByRole("alert")).toHaveTextContent(/Primeira sessão.*terminou/);
  });

  it("sessão que sai da lista (removida) durante a tela inteira também volta", async () => {
    const u = await montar();
    cartao(a).focus();
    await u.keyboard("{Enter}");
    itens = [b];
    // o evento de outra sessão não a remove; só um reload sem ela (ex.: reconexão) o faz
    const ev = FakeWS.instances.find((w) => w.url.endsWith("/v1/events"))!;
    act(() => ev.open());
    act(() => ev.drop());
    // plano 237: a queda marca "sem conexão"; só a reconexão (nova instância abre) recarrega a lista sem a sessão
    await waitFor(() => expect(FakeWS.instances.length).toBeGreaterThan(1), { timeout: 4000 });
    act(() => FakeWS.instances[FakeWS.instances.length - 1].open());
    await waitFor(() => expect(emTela()).toBe(false), { timeout: 4000 });
  });

  it("sair da tela inteira por mudar de tela (paleta → Dashboard) não a reativa ao voltar para Sessões", async () => {
    const u = await montar();
    cartao(a).focus();
    await u.keyboard("{Enter}");
    await u.click(screen.getByRole("button", { name: /Sair da tela inteira/ }));
    await u.click(screen.getByRole("button", { name: "Dashboard" }));
    await u.click(screen.getByRole("button", { name: "Sessões" }));
    expect(emTela()).toBe(false);
  });

  it("a paleta de comandos lista a ação e o atalho", async () => {
    const u = await montar();
    fireEvent.keyDown(window, { key: "k", metaKey: true });
    expect(await screen.findByRole("option", { name: /Abrir a sessão em tela inteira/ })).toHaveTextContent("Ctrl+Q");
    await u.click(screen.getByRole("option", { name: /Abrir a sessão em tela inteira/ }));
    expect(emTela()).toBe(true);
  });
});
