// Plano 67B: aba Conversa nas sessões em modo chat; aba Terminal de reserva ("Abrir no terminal" só com a sessão parada)
// e "Voltar ao chat" depois de abrir o terminal.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { configure, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Session } from "@contrato/types";
import { FakeWS, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { App } from "./App";

vi.mock("@/lib/motion", async (orig) => ({ ...(await orig<typeof import("@/lib/motion")>()), fadeIn: () => {} }));
vi.mock("@/components/TerminalView", () => ({ TerminalView: ({ sessionId }: { sessionId: string }) => <div data-testid="terminal-mock">{sessionId}</div> }));

// Plano 268: a aba Terminal saiu das sessões em chat; o terminal abre por "Abrir terminal" no menu ⋯ da sessão.
async function abrirTerminalPeloMenu(u: ReturnType<typeof userEvent.setup>) {
  await u.click(within(screen.getByRole("main", { name: "Terminal" })).getByRole("button", { name: /^Ações de / }));
  await u.click(screen.getByRole("menuitem", { name: /Abrir terminal/ }));
}

let itens: Session[] = [];
let modos: { id: string; mode: string }[] = [];
let respostaModo: { status: number; corpo?: unknown } | null = null;

function daemon() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.includes("/v1/cost/summary")) return json(summary());
      if (u.includes("/conversation")) return json({ events: [] });
      const m = /\/v1\/sessions\/([^/?]+)\/mode$/.exec(u);
      if (m && init?.method === "POST") {
        const mode = JSON.parse(String(init.body)).mode as "terminal" | "chat";
        modos.push({ id: m[1], mode });
        if (respostaModo) return json(respostaModo.corpo ?? { error: { code: "x", message: "erro" } }, respostaModo.status);
        itens = itens.map((s) => (s.id === m[1] ? { ...s, mode } : s));
        return json(itens.find((s) => s.id === m[1]));
      }
      if (/\/v1\/sessions\/[^/?]+$/.test(u)) return json(itens[0]);
      if (u.includes("/v1/sessions")) return json({ items: itens });
      return json({ error: { code: "not_found", message: "?" } }, 404);
    }),
  );
}

async function montar() {
  daemon();
  const u = userEvent.setup();
  render(<App />);
  await waitFor(() => expect(document.querySelector("[data-session-id]")).toBeTruthy());
  await screen.findAllByRole("tab"); // a primeira sessão é selecionada sozinha
  return u;
}

describe("abas da sessão em modo chat (plano 67B)", () => {
  beforeEach(() => {
    configure({ asyncUtilTimeout: 4000 });
    modos = [];
    respostaModo = null;
    localStorage.clear();
    localStorage.setItem("podium.config", JSON.stringify({ addr: "http://127.0.0.1:7420", token: "tok" }));
    FakeWS.reset();
    vi.stubGlobal("WebSocket", FakeWS);
  });
  afterEach(() => vi.unstubAllGlobals());

  it("sessão em chat abre na Conversa (primeira aba), com compositor, e não oferece tela inteira de terminal", async () => {
    itens = [sess({ title: "Conversa viva", status: "parada", mode: "chat" })];
    await montar();
    const abas = screen.getAllByRole("tab").map((t) => t.textContent);
    expect(abas).toEqual(["Conversa", "Custo"]); // plano 268: sem aba Terminal
    expect(screen.getByRole("tab", { name: "Conversa", selected: true })).toBeInTheDocument();
    expect(await screen.findByTestId("compositor")).toBeInTheDocument();
    expect(screen.queryByTestId("terminal-mock")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Tela inteira" })).not.toBeInTheDocument();
  });

  it("sessão em terminal comum não ganha a aba Conversa", async () => {
    itens = [sess({ title: "Terminal comum", status: "parada", mode: "terminal" })];
    await montar();
    expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual(["Terminal", "Custo"]);
    expect(await screen.findByTestId("terminal-mock")).toBeInTheDocument();
  });

  it("plano 268: o menu ⋯ da sessão em chat tem 'Abrir terminal' (obrigatório: sem a aba é a saída para um diálogo que o chat não mostra); em terminal comum o item não existe", async () => {
    itens = [sess({ title: "Chat com menu", status: "parada", mode: "chat" })];
    const u = await montar();
    await u.click(within(screen.getByRole("main", { name: "Terminal" })).getByRole("button", { name: /^Ações de / }));
    expect(screen.getByRole("menuitem", { name: /Abrir terminal/ })).toBeInTheDocument();
  });

  it("Terminal de reserva: com a sessão ativa o botão fica desligado e explica; nada é enviado ao daemon", async () => {
    itens = [sess({ title: "Ocupada", status: "ativa", mode: "chat" })];
    const u = await montar();
    await abrirTerminalPeloMenu(u);
    expect(screen.getByText("Esta sessão está no chat.")).toBeInTheDocument();
    const botao = screen.getByRole("button", { name: "Abrir no terminal" });
    expect(botao).toBeDisabled();
    expect(screen.getByText(/Aguarde o turno terminar/)).toBeInTheDocument();
    expect(modos).toEqual([]);
  });

  it("trocar de aba e voltar não perde o que foi digitado nem refaz a conexão do chat", async () => {
    itens = [sess({ title: "Rascunho", status: "ativa", mode: "chat" })];
    const u = await montar();
    const caixa = await screen.findByRole("textbox", { name: "Mensagem para a sessão" });
    await u.type(caixa, "rascunho que não pode sumir");
    const conexoes = FakeWS.instances.length;
    await abrirTerminalPeloMenu(u);
    expect(screen.getByText("Esta sessão está no chat.")).toBeInTheDocument();
    expect(screen.getByTestId("chat-view")).not.toBeVisible();
    await u.click(screen.getByRole("tab", { name: "Conversa" }));
    expect((screen.getByRole("textbox", { name: "Mensagem para a sessão" }) as HTMLTextAreaElement).value).toBe("rascunho que não pode sumir");
    expect(FakeWS.instances.length).toBe(conexoes);
  });

  it("parada: 'Abrir no terminal' troca o modo, mostra o terminal e oferece 'Voltar ao chat' (que religa o chat)", async () => {
    const s = sess({ title: "Parada", status: "parada", mode: "chat" });
    itens = [s];
    const u = await montar();
    await abrirTerminalPeloMenu(u);
    await u.click(screen.getByRole("button", { name: "Abrir no terminal" }));
    await waitFor(() => expect(modos).toEqual([{ id: s.id, mode: "terminal" }]));
    expect(await screen.findByTestId("terminal-mock")).toHaveTextContent(s.id);
    const voltar = await screen.findByRole("button", { name: "Voltar ao chat" });
    await u.click(voltar);
    await waitFor(() => expect(modos[1]).toEqual({ id: s.id, mode: "chat" }));
    expect(await screen.findByTestId("compositor")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Voltar ao chat" })).not.toBeInTheDocument();
  });

  it("o daemon recusa a troca (409): o aviso do daemon aparece e a sessão continua em chat", async () => {
    itens = [sess({ title: "Recusa", status: "parada", mode: "chat" })];
    const u = await montar();
    respostaModo = { status: 409, corpo: { error: { code: "session_busy", message: "A sessão está no meio de um turno." } } };
    await abrirTerminalPeloMenu(u);
    await u.click(screen.getByRole("button", { name: "Abrir no terminal" }));
    expect((await screen.findAllByText("A sessão está no meio de um turno.")).length).toBeGreaterThan(0);
    expect(screen.queryByTestId("terminal-mock")).not.toBeInTheDocument();
    expect(screen.getByText("Esta sessão está no chat.")).toBeInTheDocument();
  });

  // Plano 175 (bug): o botão só existia para sessão que o próprio app tinha aberto em chat (memória local); sessão nascida em
  // terminal, ou aberta em outro aparelho, não tinha como voltar. Agora vale para qualquer sessão Claude em terminal.
  it("sessão que nasceu em terminal (sem memória local de chat): 'Voltar ao chat' aparece e religa o chat", async () => {
    const s = sess({ title: "Nasceu terminal", status: "parada", mode: "terminal" });
    itens = [s];
    const u = await montar();
    await u.click(await screen.findByRole("button", { name: "Voltar ao chat" }));
    await waitFor(() => expect(modos).toEqual([{ id: s.id, mode: "chat" }]));
    expect(await screen.findByTestId("compositor")).toBeInTheDocument();
  });

  it("sessão em terminal trabalhando: o botão fica, desabilitado, e explica o motivo (não some)", async () => {
    itens = [sess({ title: "Trabalhando", status: "ativa", mode: "terminal" })];
    await montar();
    const b = await screen.findByRole("button", { name: "Voltar ao chat" });
    expect(b).toBeDisabled();
    expect(b).toHaveAttribute("title", expect.stringMatching(/espere ela parar/));
  });
});
