import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { BuscaFerramentasPapeis, EXPLICACAO_BUSCA } from "./BuscaFerramentasPapeis";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };
let puts: unknown[];

beforeEach(() => {
  puts = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === "PUT") {
        const b = JSON.parse(String(init.body));
        puts.push(b);
        return new Response(JSON.stringify({ budget_tolerance: 1, context_ceiling: 150000, executor_ceiling: 100000, ...b }), { status: 200 });
      }
      return new Response(JSON.stringify({ budget_tolerance: 1, context_ceiling: 150000, executor_ceiling: 100000, tool_search_papeis: ["revisora", "integradora"] }), { status: 200 });
    }),
  );
});
afterEach(() => vi.unstubAllGlobals());

describe("Busca de ferramentas por papel (plano 60)", () => {
  it("mostra a frase, marca o padrão (revisora e integradora) e grava a lista completa ao ligar a executora", async () => {
    render(<BuscaFerramentasPapeis cfg={cfg} />);
    expect(screen.getByRole("heading", { name: "Busca de ferramentas (economia de tokens)" })).toBeInTheDocument();
    expect(screen.getByText(EXPLICACAO_BUSCA)).toBeInTheDocument();
    const rev = await screen.findByRole("checkbox", { name: "Revisora de PR" });
    expect(rev).toBeChecked();
    expect(screen.getByRole("checkbox", { name: "Integradora" })).toBeChecked();
    const exe = screen.getByRole("checkbox", { name: "Executora de plano" });
    expect(exe).not.toBeChecked();
    await userEvent.click(exe);
    await waitFor(() => expect(puts).toEqual([{ tool_search_papeis: ["revisora", "integradora", "executora"] }]));
    await waitFor(() => expect(screen.getByRole("checkbox", { name: "Executora de plano" })).toBeChecked());
  });

  it("desmarcar todos grava lista vazia (nenhum), não volta ao padrão", async () => {
    render(<BuscaFerramentasPapeis cfg={cfg} />);
    await userEvent.click(await screen.findByRole("checkbox", { name: "Revisora de PR" }));
    await waitFor(() => expect(puts).toHaveLength(1));
    await userEvent.click(screen.getByRole("checkbox", { name: "Integradora" }));
    await waitFor(() => expect(puts[1]).toEqual({ tool_search_papeis: [] }));
    expect(await screen.findByTestId("pref-estado-busca-ferramentas")).toHaveTextContent("Desligada");
  });
});
