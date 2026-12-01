import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import type { Account } from "@contrato/types";
import { conta } from "@/test/fixtures";
import { limparContas } from "@/lib/accountsCache";
import { faixaUso } from "@/lib/accounts";
import { ContasView } from "./ContasView";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };
const EPOCH = "1970-01-01T00:00:00Z";

function servir(items: Account[]) {
  vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ items }), { status: 200 })));
}

beforeEach(() => limparContas());
afterEach(() => vi.unstubAllGlobals());

describe("faixaUso", () => {
  it.each([
    [0, "normal"],
    [84.9, "normal"],
    [85, "atencao"],
    [94.9, "atencao"],
    [95, "critico"],
    [100, "critico"],
  ])("%s%% → %s", (pct, faixa) => expect(faixaUso(pct)).toBe(faixa));
});

describe("aba Contas", () => {
  it("mostra 5 h e 7 d de cada conta, com a faixa em texto e o reset em horário de São Paulo", async () => {
    servir([
      conta({ id: "principal", name: "principal", window_5h: { used_pct: 97, resets_at: "2026-11-28T20:00:00Z" }, window_7d: { used_pct: 40, resets_at: "2026-12-01T12:00:00Z" } }),
      conta({ id: "trabalho", name: "trabalho", window_5h: { used_pct: 88, resets_at: "2026-11-28T20:00:00Z" } }),
    ]);
    render(<ContasView cfg={cfg} />);
    const g = await screen.findByRole("listitem", { name: "Conta principal" });
    const h5 = within(g).getByTestId("janela-5 h");
    expect(h5).toHaveAttribute("data-faixa", "critico");
    expect(h5).toHaveTextContent("97% · crítico");
    expect(h5).toHaveTextContent("renova");
    expect(h5).toHaveTextContent("17:00"); // 20:00Z = 17:00 em São Paulo
    expect(within(g).getByTestId("janela-7 d")).toHaveTextContent("40%");
    expect(within(g).getByTestId("janela-7 d")).not.toHaveTextContent("normal");
    expect(within(screen.getByRole("listitem", { name: "Conta trabalho" })).getByTestId("janela-5 h")).toHaveTextContent("88% · atenção");
  });

  it("resets_at de 1970 vira 'sem dado', sem barra cheia nem vazia enganosa", async () => {
    servir([conta({ id: "codex", name: "codex", provider: "openai", window_5h: { used_pct: 0, resets_at: EPOCH }, window_7d: { used_pct: 100, resets_at: EPOCH } })]);
    render(<ContasView cfg={cfg} />);
    const c = await screen.findByRole("listitem", { name: "Conta codex" });
    for (const j of ["5 h", "7 d"]) {
      expect(within(c).getByTestId(`janela-${j}`)).toHaveTextContent("sem dado");
    }
    expect(within(c).queryByRole("progressbar")).not.toBeInTheDocument();
    expect(c).not.toHaveTextContent("100%");
  });

  it("plano 80: leitura boa com 5 h sem reinício (null) mostra 'sem janela ativa' e a 7 d normal", async () => {
    servir([conta({ id: "g2", name: "g2", window_5h: { used_pct: 0, resets_at: null }, window_7d: { used_pct: 12, resets_at: "2026-12-01T12:00:00Z" } })]);
    render(<ContasView cfg={cfg} />);
    const c = await screen.findByRole("listitem", { name: "Conta g2" });
    expect(within(c).getByTestId("janela-5 h")).toHaveTextContent("sem janela ativa");
    expect(within(c).getByTestId("janela-7 d")).toHaveTextContent("12%");
    expect(c.textContent).not.toMatch(/1970|Invalid/);
  });

  it("falha sem cache mostra o erro com 'Tentar de novo'", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ error: { code: "x", message: "daemon fora" } }), { status: 500 })));
    render(<ContasView cfg={cfg} />);
    await waitFor(() => expect(screen.getByRole("button", { name: "Tentar de novo" })).toBeInTheDocument());
  });

  it("agrupa por provedor com cabeçalho e não mostra seção vazia", async () => {
    servir([
      conta({ id: "a", name: "a" }),
      conta({ id: "x", name: "x", provider: "openai" }),
      conta({ id: "b", name: "b" }),
    ]);
    render(<ContasView cfg={cfg} />);
    const claude = await screen.findByRole("region", { name: "Claude Code" });
    expect(within(claude).getAllByRole("listitem").map((l) => l.getAttribute("aria-label"))).toEqual(["Conta a", "Conta b"]);
    expect(within(screen.getByRole("region", { name: "Codex" })).getAllByRole("listitem")).toHaveLength(1);
  });

  it("sem conta do Codex, a seção Codex não aparece", async () => {
    servir([conta()]);
    render(<ContasView cfg={cfg} />);
    await screen.findByRole("region", { name: "Claude Code" });
    expect(screen.queryByRole("region", { name: "Codex" })).not.toBeInTheDocument();
  });

  it("'· normal' não aparece; '· atenção' e '· crítico' sim", async () => {
    servir([conta({ window_5h: { used_pct: 14, resets_at: "2026-11-28T20:00:00Z" }, window_7d: { used_pct: 96, resets_at: "2026-12-01T12:00:00Z" } })]);
    render(<ContasView cfg={cfg} />);
    const c = await screen.findByRole("listitem", { name: "Conta principal" });
    expect(within(c).getByTestId("janela-5 h")).toHaveTextContent(/^5 h14%/);
    expect(c.textContent).not.toContain("normal");
    expect(within(c).getByTestId("janela-7 d")).toHaveTextContent("96% · crítico");
  });

  it("motivo longo: no máximo 2 linhas, com title e texto completo no DOM", async () => {
    servir([conta({ id: "cx", name: "cx", provider: "openai", quota_reason: "stale" })]);
    render(<ContasView cfg={cfg} />);
    const m = await screen.findByTestId("motivo-cota");
    expect(m).toHaveClass("line-clamp-2");
    expect(m.getAttribute("title")).toBe(m.textContent);
    expect(m).toHaveTextContent("A última leitura do Codex é de uma janela que já virou");
  });
});
