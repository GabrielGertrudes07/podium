import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { RotationInfo, SessionBudget } from "@contrato/types";
import { OrcamentoSessao } from "./OrcamentoSessao";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };
const semOrc: SessionBudget = { session_id: "s1", state: "sem_orcamento", budget_usd: null, base_usd: null, max_raise_usd: null, used_usd: 1.2, pct: 0 };
const rotOk: RotationInfo = { session_id: "s1", state: "ok", context_tokens: 40_000, ceiling: 150_000, handover_path: "/p/ESTADO_ATUAL-s1.md", handover_exists: false, handover_bytes: 0, handover_updated_at: "", resume_prompt: "Leia o arquivo" };

let orc: SessionBudget;
let rot: RotationInfo;
let chamadas: { method: string; path: string; body: unknown }[];
let rotaStatus = 200;

beforeEach(() => {
  orc = semOrc;
  rot = rotOk;
  chamadas = [];
  rotaStatus = 200;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const path = new URL(String(url)).pathname;
      const method = init?.method ?? "GET";
      chamadas.push({ method, path, body: init?.body ? JSON.parse(String(init.body)) : undefined });
      if (rotaStatus !== 200) return new Response(JSON.stringify({ error: { code: "not_found", message: "x" } }), { status: rotaStatus });
      if (path.endsWith("/rotation")) return new Response(JSON.stringify(rot), { status: 200 });
      if (method === "PUT") {
        const v = (JSON.parse(String(init?.body)) as { budget_usd: number }).budget_usd;
        orc = { ...semOrc, state: "ok", budget_usd: v, base_usd: v, max_raise_usd: v, pct: (semOrc.used_usd / v) * 100 };
      }
      if (method === "DELETE") orc = semOrc;
      return new Response(JSON.stringify(orc), { status: 200 });
    }),
  );
});
afterEach(() => vi.unstubAllGlobals());

const montar = (encerrada = false) => render(<OrcamentoSessao cfg={cfg} sessionId="s1" custoUsd={1.2} contextTokens={40_000} encerrada={encerrada} />);

describe("OrcamentoSessao (plano 59A)", () => {
  it("sem orçamento: mostra o estado, define pelo campo (vírgula aceita) e depois troca e tira", async () => {
    const u = userEvent.setup();
    montar();
    expect(await screen.findByTestId("orcamento-estado")).toHaveTextContent("Sem orçamento");
    const definir = screen.getByRole("button", { name: "Definir" });
    expect(definir).toBeDisabled();
    await u.type(screen.getByLabelText("Novo orçamento em dólares"), "5,5");
    await u.click(definir);
    await waitFor(() => expect(screen.getByTestId("orcamento-estado")).toHaveAttribute("data-estado", "ok"));
    expect(chamadas.find((c) => c.method === "PUT")).toMatchObject({ path: "/v1/sessions/s1/budget", body: { budget_usd: 5.5 } });
    expect(screen.getByTestId("orcamento-estado")).toHaveTextContent("US$ 1,20 de US$ 5,50");
    await u.click(screen.getByRole("button", { name: "Tirar orçamento" }));
    await waitFor(() => expect(screen.getByTestId("orcamento-estado")).toHaveAttribute("data-estado", "sem_orcamento"));
    expect(chamadas.some((c) => c.method === "DELETE" && c.path === "/v1/sessions/s1/budget")).toBe(true);
  });

  it("orçamento esgotado explica que a sessão foi mandada parar e que subir o valor a libera", async () => {
    orc = { ...semOrc, state: "esgotado", budget_usd: 1, base_usd: 1, max_raise_usd: 1, pct: 120 };
    montar();
    expect(await screen.findByTestId("orcamento-estado")).toHaveTextContent(/esgotado \(120%\).*parar no fim do turno/);
  });

  it("rotação avisada mostra o arquivo de estado e copia o prompt de retomada", async () => {
    const copiar = vi.fn(async () => undefined);
    rot = { ...rotOk, state: "avisada", context_tokens: 160_000 };
    const u = userEvent.setup(); // o setup instala um clipboard próprio: o de mentira entra depois
    Object.defineProperty(navigator, "clipboard", { value: { writeText: copiar }, configurable: true });
    montar();
    const bloco = await screen.findByTestId("rotacao-sessao");
    expect(bloco).toHaveAttribute("data-estado", "avisada");
    expect(bloco).toHaveTextContent("passou do teto");
    expect(bloco).toHaveTextContent("ESTADO_ATUAL-s1.md");
    expect(bloco).toHaveTextContent("ainda não gravado");
    await u.click(screen.getByRole("button", { name: "Copiar prompt de retomada" }));
    expect(copiar).toHaveBeenCalledWith("Leia o arquivo");
  });

  it("rotação abaixo do teto não mostra arquivo nem prompt", async () => {
    montar();
    const bloco = await screen.findByTestId("rotacao-sessao");
    expect(bloco).toHaveTextContent("abaixo do teto");
    expect(screen.queryByRole("button", { name: /Copiar prompt/ })).not.toBeInTheDocument();
  });

  it("sessão encerrada não oferece editar o orçamento", async () => {
    montar(true);
    await screen.findByTestId("orcamento-estado");
    expect(screen.queryByRole("button", { name: "Definir" })).not.toBeInTheDocument();
  });

  it("daemon antigo (rotas 404) não mostra nada", async () => {
    rotaStatus = 404;
    const { container } = montar();
    await waitFor(() => expect(chamadas.length).toBeGreaterThanOrEqual(2));
    await waitFor(() => expect(container).toBeEmptyDOMElement());
  });
});
