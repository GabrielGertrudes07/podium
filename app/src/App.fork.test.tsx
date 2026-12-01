// Plano 41: fork da sessão pela tela (menu ⋯, atalhos f/F, paleta). Chama a rota certa, seleciona a sessão nova e recusa o Codex.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { configure, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Session } from "@contrato/types";
import { conta, FakeWS, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { limparContas } from "@/lib/accountsCache";
import { App } from "./App";

vi.mock("@/lib/motion", async (orig) => ({ ...(await orig<typeof import("@/lib/motion")>()), fadeIn: () => {} }));
vi.mock("@/components/TerminalView", () => ({
  TerminalView: ({ sessionId }: { sessionId: string }) => <div data-testid="terminal-mock">{sessionId}</div>,
}));

const origem = sess({ title: "Origem", area: "pessoal", status: "parada", account: "trabalho" });
const outra = sess({ title: "Outra", area: "pessoal", status: "parada", account: "trabalho" });
const codex = sess({ title: "No Codex", area: "pessoal", status: "parada", account: "trabalho", agent: "codex" });

interface Chamada {
  method: string;
  url: string;
  body: unknown;
}

function daemon(over: { fork?: (id: string) => Response } = {}) {
  const todas = new Map<string, Session>([origem, outra, codex].map((s) => [s.id, { ...s }]));
  const chamadas: Chamada[] = [];
  const f = vi.fn(async (url: string, init?: RequestInit) => {
    const u = String(url);
    const method = init?.method ?? "GET";
    chamadas.push({ method, url: u, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    if (u.includes("/v1/cost/summary")) return json(summary());
    if (u.includes("/v1/accounts")) return json({ items: [conta({ id: "trabalho", name: "trabalho" })] });
    const m = u.match(/\/v1\/sessions\/([^/?]+)\/fork$/);
    if (m && method === "POST") {
      if (over.fork) return over.fork(m[1]);
      const o = todas.get(m[1])!;
      const nova = sess({ title: `${o.title} (fork)`, area: o.area, account: o.account, status: "ativa", forked_from: o.id });
      todas.set(nova.id, nova);
      return json(nova, 201);
    }
    const g = u.match(/\/v1\/sessions\/([^/?]+)$/);
    if (g && method === "GET") return json(todas.get(g[1])!);
    if (u.includes("/v1/sessions")) return json({ items: [...todas.values()] });
    return json({ error: { code: "not_found", message: "?" } }, 404);
  });
  vi.stubGlobal("fetch", f);
  return { chamadas, forks: () => chamadas.filter((c) => c.method === "POST" && c.url.endsWith("/fork")) };
}

const lista = () => screen.getByRole("complementary", { name: "Sessões" });
const centro = () => screen.getByRole("main", { name: "Terminal" });
const abrirCartao = async (u: ReturnType<typeof userEvent.setup>, titulo: string) => {
  await waitFor(() => within(lista()).getByText(titulo));
  await u.click(within(lista()).getByText(titulo));
};

describe("plano 41: fork da sessão", () => {
  beforeEach(() => {
    configure({ asyncUtilTimeout: 4000 });
    localStorage.clear();
    localStorage.setItem("podium.config", JSON.stringify({ addr: "http://127.0.0.1:7420", token: "tok" }));
    limparContas();
    FakeWS.reset();
    vi.stubGlobal("WebSocket", FakeWS);
  });
  afterEach(() => vi.unstubAllGlobals());

  it("a tecla f faz o fork na mesma pasta (sem corpo) e seleciona a sessão nova", async () => {
    const u = userEvent.setup();
    const d = daemon();
    render(<App />);
    await abrirCartao(u, "Origem");
    await u.keyboard("f");
    await waitFor(() => expect(d.forks()).toHaveLength(1));
    expect(d.forks()[0].url).toContain(`/v1/sessions/${origem.id}/fork`);
    expect(d.forks()[0].body).toBeUndefined();
    await waitFor(() => expect(within(centro()).getByRole("button", { name: "Ações de Origem (fork)" })).toBeInTheDocument());
  });

  it("Shift+F faz o fork em worktree (worktree: true)", async () => {
    const u = userEvent.setup();
    const d = daemon();
    render(<App />);
    await abrirCartao(u, "Origem");
    await u.keyboard("F");
    await waitFor(() => expect(d.forks()).toHaveLength(1));
    expect(d.forks()[0].body).toEqual({ worktree: true });
  });

  it("menu ⋯: 'Fork' e 'Fork em worktree' chamam a rota certa", async () => {
    const u = userEvent.setup();
    const d = daemon();
    render(<App />);
    await abrirCartao(u, "Origem");
    await u.click(within(centro()).getByRole("button", { name: "Ações de Origem" }));
    await u.click(screen.getByRole("menuitem", { name: /^Fork \(duplicar/ }));
    await waitFor(() => expect(d.forks()).toHaveLength(1));
    expect(d.forks()[0].body).toBeUndefined();

    await abrirCartao(u, "Outra");
    await u.click(within(centro()).getByRole("button", { name: "Ações de Outra" }));
    await u.click(screen.getByRole("menuitem", { name: /Fork em worktree/ }));
    await waitFor(() => expect(d.forks()).toHaveLength(2));
    expect(d.forks()[1].url).toContain(`/v1/sessions/${outra.id}/fork`);
    expect(d.forks()[1].body).toEqual({ worktree: true });
  });

  it("pela paleta: 'Fork' duplica a sessão selecionada", async () => {
    const u = userEvent.setup();
    const d = daemon();
    render(<App />);
    await abrirCartao(u, "Origem");
    await u.keyboard("{Control>}k{/Control}");
    await u.click(await screen.findByRole("option", { name: /^Fork: duplicar/ }));
    await waitFor(() => expect(d.forks()).toHaveLength(1));
  });

  it("Codex: a tecla f avisa que não há fork e não chama a rota; o menu nem oferece", async () => {
    const u = userEvent.setup();
    const d = daemon();
    render(<App />);
    await abrirCartao(u, "No Codex");
    await u.keyboard("f");
    expect(await screen.findByRole("alert")).toHaveTextContent("o Codex não tem fork");
    expect(d.forks()).toHaveLength(0);
    await u.click(within(centro()).getByRole("button", { name: "Ações de No Codex" }));
    expect(screen.queryByRole("menuitem", { name: /Fork/ })).not.toBeInTheDocument();
  });

  it("erro do daemon (400) vira texto na tela e nada é selecionado", async () => {
    const u = userEvent.setup();
    const d = daemon({ fork: () => json({ error: { code: "invalid_request", message: "a sessão ainda não tem conversa gravada para duplicar" } }, 400) });
    render(<App />);
    await abrirCartao(u, "Origem");
    await u.keyboard("f");
    expect(await screen.findByRole("alert")).toHaveTextContent("ainda não tem conversa gravada");
    expect(d.forks()).toHaveLength(1);
    expect(within(centro()).getByRole("button", { name: "Ações de Origem" })).toBeInTheDocument();
  });

  it("digitando num campo (a paleta), a letra f não dispara o fork", async () => {
    const u = userEvent.setup();
    const d = daemon();
    render(<App />);
    await abrirCartao(u, "Origem");
    await u.keyboard("{Control>}k{/Control}");
    await u.keyboard("fork");
    await new Promise((r) => setTimeout(r, 50));
    expect(d.forks()).toHaveLength(0);
  });
});
