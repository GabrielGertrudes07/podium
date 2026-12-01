// Plano 84 (itens A e F) na tela inteira: a coluna da direita some em sessão normal e volta com orquestradora/filha;
// o card da executora mostra a etapa que ela reportou e esconde o resto atrás de "Detalhes".
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import { FakeWS, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { App } from "./App";

vi.mock("@/components/TerminalView", () => ({ TerminalView: ({ sessionId }: { sessionId: string }) => <div data-testid="terminal-mock">{sessionId}</div> }));

const normal = sess({ title: "Sessão solta", status: "parada" });
let itens: ReturnType<typeof sess>[];
let avisos: unknown[];

function daemon() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const u = String(url);
      if (u.includes("/child-events")) return json({ events: avisos, cursor: avisos.length });
      if (u.includes("/v1/cost/summary")) return json(summary());
      if (u.includes("/v1/sessions")) return json({ items: itens });
      return json({ error: { code: "not_found", message: "?" } }, 404);
    }),
  );
}
const coluna = () => screen.queryByRole("complementary", { name: "Executoras" });
const alca = () => screen.queryByRole("separator", { name: "Largura da coluna Executoras" });
const evento = (s: ReturnType<typeof sess>) => act(() => FakeWS.instances[0]!.recv(JSON.stringify({ type: "session.updated", at: "2026-11-30T12:00:00Z", data: s })));

describe("coluna Executoras e card enxuto (plano 84)", () => {
  beforeEach(() => {
    localStorage.clear();
    localStorage.setItem("podium.config", JSON.stringify({ addr: "http://127.0.0.1:7420", token: "tok" }));
    FakeWS.reset();
    vi.stubGlobal("WebSocket", FakeWS);
    avisos = [];
  });
  afterEach(() => vi.unstubAllGlobals());

  it("sessão normal sem filhas: sem coluna e sem alça; ao virar orquestradora a coluna volta", async () => {
    itens = [normal];
    daemon();
    render(<App />);
    await screen.findByTestId("terminal-mock");
    expect(coluna()).toBeNull();
    expect(alca()).toBeNull();
    expect(screen.queryByText(/resolve um problema e fecha/)).not.toBeInTheDocument();
    itens = [{ ...normal, orchestrator: true }]; // a abertura do WS recarrega a lista: o daemon do teste já responde com a nova
    FakeWS.instances[0]!.open();
    evento(itens[0]!);
    await waitFor(() => expect(coluna()).not.toBeNull());
    expect(alca()).not.toBeNull();
  });

  it("sessão normal que ganha uma filha mostra a coluna", async () => {
    itens = [normal];
    daemon();
    render(<App />);
    await screen.findByTestId("terminal-mock");
    expect(coluna()).toBeNull();
    const filha = sess({ title: "Filha nova", parent_id: normal.id, status: "ativa" });
    itens = [normal, filha];
    FakeWS.instances[0]!.open();
    evento(filha);
    await waitFor(() => expect(coluna()).not.toBeNull());
  });

  it("card da executora na tela: a etapa reportada à vista; branch, custo e id só nos Detalhes (fechados)", async () => {
    const mae = sess({ title: "Mãe 84", orchestrator: true, status: "ativa" });
    const git = { branch: "podium/plano-84-x", ahead: 0, behind: 0, dirty: 0, worktree: null, pr: null, degradado: null };
    const f = sess({ title: "Filha 84", parent_id: mae.id, status: "ativa", cost_usd: 4.56, git });
    itens = [mae, f];
    avisos = [{ id: 1, kind: "child_report", child_id: f.id, title: f.title, at: "x", report: { etapa: "Rodando os testes focados", concluida: false } }];
    daemon();
    render(<App />);
    const col = await screen.findByRole("complementary", { name: "Executoras" });
    const etapa = await within(col).findByTestId("etapa-executora");
    expect(etapa).toHaveTextContent("Rodando os testes focados");
    const botao = within(col).getByRole("button", { name: /^Filha 84/ });
    expect(botao.textContent).not.toMatch(/podium\/plano-84-x/);
    expect(within(botao).getByTestId("custo-executora")).toHaveTextContent("4,56"); // plano 07: custo no canto inferior direito
    const det = within(col).getByTestId("detalhes-executora") as HTMLDetailsElement;
    expect(det.open).toBe(false);
    expect(det).toHaveTextContent("podium/plano-84-x");
    expect(det).toHaveTextContent("US$ 4,56");
  });
});
