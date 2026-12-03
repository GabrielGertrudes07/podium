import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, waitFor } from "@testing-library/react";
import { FakeWS, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { App } from "./App";

vi.mock("@/components/TerminalView", () => ({ TerminalView: () => <div data-testid="terminal-mock" /> }));

const orq = sess({ title: "Revisão pós-Core" });
const ok = (url: string) => {
  if (url.includes("/v1/cost/summary")) return json(summary());
  if (url.includes("/v1/sessions")) return json({ items: [orq] });
  return json({ error: { code: "not_found", message: "?" } }, 404);
};

describe("plano 237: queda do serviço com o app aberto", () => {
  beforeEach(() => {
    localStorage.clear();
    localStorage.setItem("podium.config", JSON.stringify({ addr: "http://127.0.0.1:7420", token: "tok" }));
    FakeWS.reset();
    vi.stubGlobal("WebSocket", FakeWS);
    vi.stubGlobal("fetch", vi.fn(async (url: string) => ok(String(url))));
  });
  afterEach(() => vi.unstubAllGlobals());

  it("o WebSocket cai: faixa única honesta, sem mandar reiniciar, Nova sessão parada com motivo; ao reabrir, limpa", async () => {
    render(<App />);
    await screen.findByText("Revisão pós-Core");
    const ev = FakeWS.instances.find((w) => w.url.endsWith("/v1/events"))!;
    act(() => ev.open());
    expect(screen.queryByTestId("faixa-sem-conexao")).not.toBeInTheDocument();
    const nova = screen.getByRole("button", { name: "Nova sessão" });
    expect(nova).toBeEnabled();

    act(() => ev.drop());

    const faixa = await screen.findByTestId("faixa-sem-conexao");
    expect(faixa).toHaveTextContent("O Podium parou de responder. Tentando de novo…");
    expect(screen.getAllByTestId("faixa-sem-conexao")).toHaveLength(1);
    expect(screen.getByRole("button", { name: "Abrir diagnóstico" })).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(/reinicie o podiumd|reiniciar o podiumd/i);
    expect(screen.getByRole("button", { name: "Nova sessão" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Nova sessão" })).toHaveAttribute("title", expect.stringMatching(/Sem conexão/));

    // reconexão: a próxima instância abre, recarrega e a faixa some
    await waitFor(() => expect(FakeWS.instances.length).toBeGreaterThan(1), { timeout: 5000 });
    act(() => FakeWS.instances[FakeWS.instances.length - 1].open());
    await waitFor(() => expect(screen.queryByTestId("faixa-sem-conexao")).not.toBeInTheDocument());
    expect(screen.getByRole("button", { name: "Nova sessão" })).toBeEnabled();
  }, 10_000);
});

describe("plano 276: ponto de erro do botão Configurações", () => {
  beforeEach(() => {
    localStorage.clear();
    localStorage.setItem("podium.config", JSON.stringify({ addr: "http://127.0.0.1:7420", token: "tok" }));
    FakeWS.reset();
    vi.stubGlobal("WebSocket", FakeWS);
  });
  afterEach(() => vi.unstubAllGlobals());

  it.each(["/v1/auto-resume", "/v1/auto-orchestration", "/v1/automations"])("erro em %s (retomada; orquestração; reinício, troca de conta e via rápida) acende o ponto com a tela fechada", async (parte) => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        const u = String(url);
        if (u.includes(parte)) return json({ error: { code: "interno", message: "quebrou" } }, 500);
        return ok(u);
      }),
    );
    render(<App />);
    await screen.findByText("Revisão pós-Core");
    expect(await screen.findByTestId("ponto-erro")).toBeInTheDocument();
  });

  it("sem erro nenhum, sem ponto", async () => {
    vi.stubGlobal("fetch", vi.fn(async (url: string) => ok(String(url))));
    render(<App />);
    await screen.findByText("Revisão pós-Core");
    expect(screen.queryByTestId("ponto-erro")).toBeNull();
  });
});
