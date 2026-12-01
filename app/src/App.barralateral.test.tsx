// Plano 86: barra lateral de ícones no lugar da barra do topo, e perfis por conta (foto/nome/cor, só no dispositivo).
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { FakeWS, conta, pedido, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { App } from "./App";
import { limparContas } from "@/lib/accountsCache";

vi.mock("@/components/TerminalView", () => ({ TerminalView: ({ sessionId }: { sessionId: string }) => <div data-testid="terminal-mock">{sessionId}</div> }));

const orq = sess({ title: "Revisão pós-Core", orchestrator: true, account: "principal" });
let fila: ReturnType<typeof pedido>[] = [];

function daemon() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const u = String(url);
      if (u.includes("/v1/cost/summary")) return json(summary());
      if (u.includes("/v1/queue")) return json({ items: fila });
      if (u.includes("/v1/accounts")) return json({ items: [conta({ id: "principal", name: "principal" })] });
      if (u.includes("/v1/sessions")) return json({ items: [orq] });
      return json({ error: { code: "not_found", message: "?" } }, 404);
    }),
  );
}
const barra = () => screen.getByTestId("barra-lateral");

describe("barra lateral (plano 86)", () => {
  beforeEach(() => {
    localStorage.clear();
    limparContas();
    fila = [];
    localStorage.setItem("podium.config", JSON.stringify({ addr: "http://127.0.0.1:7420", token: "tok" }));
    localStorage.setItem("podium.tour.visto", "1");
    FakeWS.reset();
    vi.stubGlobal("WebSocket", FakeWS);
  });
  afterEach(() => vi.unstubAllGlobals());

  it("tem as 6 telas com rótulo visível, a primeira marcada; clicar em Dashboard e Contas troca a tela", async () => {
    daemon();
    const u = userEvent.setup();
    render(<App />);
    await screen.findAllByText("Revisão pós-Core");
    const nav = within(barra()).getByRole("navigation", { name: "Telas" });
    const botoes = within(nav).getAllByRole("button");
    expect(botoes.map((b) => b.textContent)).toEqual(["Sessões", "Para você", "Dashboard", "Esforços", "Funcionários", "Histórico", "Contas"]);
    expect(botoes[0]).toHaveAttribute("aria-pressed", "true");
    await u.click(within(nav).getByRole("button", { name: "Dashboard" }));
    expect(await screen.findByRole("main", { name: "Dashboard" })).toBeInTheDocument();
    expect(within(nav).getByRole("button", { name: "Dashboard" })).toHaveAttribute("aria-pressed", "true");
    expect(within(nav).getByRole("button", { name: "Sessões" })).toHaveAttribute("aria-pressed", "false");
    await u.click(within(nav).getByRole("button", { name: "Contas" }));
    expect(await screen.findByRole("main", { name: "Contas" })).toBeInTheDocument();
    await u.click(within(nav).getByRole("button", { name: "Sessões" }));
    expect(await screen.findByRole("main", { name: "Terminal" })).toBeInTheDocument();
  });

  it("a barra lateral tem 76 px de largura e vem antes do conteúdo, que não ganha barra no topo", async () => {
    daemon();
    render(<App />);
    await screen.findAllByText("Revisão pós-Core");
    expect(barra().className).toMatch(/\bw-\[76px\]/);
    expect(barra().tagName).toBe("HEADER");
    expect(barra().nextElementSibling).toBe(screen.getByTestId("conteudo"));
    expect(within(screen.getByTestId("conteudo")).queryByRole("navigation", { name: "Telas" })).not.toBeInTheDocument();
  });

  it("Fila: rótulo sempre visível; com 2 pedidos mostra o contador 2 e o nome acessível diz quantos esperam; clicar abre a Fila", async () => {
    fila = [pedido({ session_id: orq.id, command: "ls" }), pedido({ session_id: orq.id, command: "pwd" })];
    daemon();
    const u = userEvent.setup();
    render(<App />);
    const botao = await screen.findByRole("button", { name: "Fila: 2 pedidos esperam você" });
    expect(barra()).toContainElement(botao);
    expect(within(botao).getByTestId("sino-rotulo")).toHaveTextContent("Fila");
    expect(within(botao).getByTestId("sino-contador")).toHaveTextContent("2");
    await u.click(botao);
    expect(await screen.findByRole("main", { name: "Fila" })).toBeInTheDocument();
    expect(botao).toHaveAttribute("aria-pressed", "true");
  });

  it("Fila sem pedidos: rótulo continua, sem contador", async () => {
    daemon();
    render(<App />);
    const botao = await screen.findByRole("button", { name: "Fila: nada esperando você" });
    expect(within(botao).getByTestId("sino-rotulo")).toHaveTextContent("Fila");
    expect(within(botao).queryByTestId("sino-contador")).not.toBeInTheDocument();
  });

  it("Preferências: botão com texto na barra lateral abre o painel ao lado; Esc fecha", async () => {
    daemon();
    const u = userEvent.setup();
    render(<App />);
    await screen.findAllByText("Revisão pós-Core");
    const botao = within(barra()).getByRole("button", { name: "Preferências" });
    await u.click(botao);
    const painel = screen.getByRole("dialog", { name: "Preferências" });
    expect(painel.className).toMatch(/\bleft-full\b/);
    await u.keyboard("{Escape}");
    expect(screen.queryByRole("dialog", { name: "Preferências" })).not.toBeInTheDocument();
  });

  it("gasto de hoje continua legível para leitor de tela: 'Hoje US$ …'", async () => {
    daemon();
    render(<App />);
    await screen.findAllByText("Revisão pós-Core");
    expect(await within(barra()).findByText(/^Hoje US\$/)).toBeInTheDocument();
  });

  it("perfil: sem perfil ativo o topo mostra o P e abre a janela Perfis com a conta; com perfil ativo mostra as iniciais do perfil", async () => {
    daemon();
    const u = userEvent.setup();
    const { unmount } = render(<App />);
    await screen.findAllByText("Revisão pós-Core");
    const botao = within(barra()).getByRole("button", { name: "Perfil" });
    expect(botao).toHaveTextContent("P");
    await u.click(botao);
    const dialogo = await screen.findByRole("dialog", { name: "Perfis" });
    await waitFor(() => expect(within(dialogo).getByRole("radio", { name: /principal/ })).toBeInTheDocument());
    await u.type(within(dialogo).getByLabelText("Nome de exibição"), "Maria");
    await u.click(within(dialogo).getByRole("button", { name: "Usar como perfil ativo" }));
    expect(JSON.parse(localStorage.getItem("podium.perfis.v1")!)).toMatchObject({ ativo: "principal", porConta: { principal: { nome: "Maria" } } });
    unmount();
    limparContas();
    FakeWS.reset();
    render(<App />);
    await screen.findAllByText("Revisão pós-Core");
    const ativo = within(barra()).getByRole("button", { name: "Perfil: Maria" });
    expect(ativo).toHaveTextContent("M");
  });
});
