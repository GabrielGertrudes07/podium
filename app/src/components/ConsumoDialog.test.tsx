import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ConsumoDialog } from "./ConsumoDialog";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };
let puts: unknown[];
let getStatus = 200;

beforeEach(() => {
  puts = [];
  getStatus = 200;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_url: string, init?: RequestInit) => {
      if (getStatus !== 200) return new Response(JSON.stringify({ error: { code: "not_found", message: "x" } }), { status: getStatus });
      if (init?.method === "PUT") {
        const b = JSON.parse(String(init.body));
        puts.push(b);
        return new Response(JSON.stringify(b), { status: 200 });
      }
      return new Response(JSON.stringify({ budget_tolerance: 1, context_ceiling: 150_000 }), { status: 200 });
    }),
  );
});
afterEach(() => vi.unstubAllGlobals());

describe("ConsumoDialog (plano 59A)", () => {
  it("carrega os ajustes, só habilita Salvar com mudança válida e grava os dois valores", async () => {
    const onClose = vi.fn();
    const u = userEvent.setup();
    render(<ConsumoDialog cfg={cfg} onClose={onClose} />);
    const tol = await screen.findByLabelText(/Tolerância do orçamento/);
    await waitFor(() => expect(tol).toHaveValue("1"));
    const salvar = screen.getByRole("button", { name: "Salvar" });
    expect(salvar).toBeDisabled(); // nada mudou
    await u.clear(tol);
    await u.type(tol, "2");
    expect(salvar).toBeDisabled();
    expect(screen.getByText("A tolerância fica entre 1 e 1,5.")).toBeInTheDocument();
    await u.clear(tol);
    await u.type(tol, "1,2");
    const teto = screen.getByLabelText(/Teto de contexto/);
    await u.clear(teto);
    await u.type(teto, "50000");
    expect(salvar).toBeDisabled();
    expect(screen.getByText(/entre 100 mil e 1 milhão/)).toBeInTheDocument();
    await u.clear(teto);
    await u.type(teto, "200000");
    await u.click(salvar);
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(puts).toEqual([{ budget_tolerance: 1.2, context_ceiling: 200_000 }]);
  });

  it("daemon antigo: explica que precisa reiniciar o podiumd e não deixa salvar", async () => {
    getStatus = 404;
    render(<ConsumoDialog cfg={cfg} onClose={() => undefined} />);
    expect(await screen.findByRole("alert")).toHaveTextContent(/reinicie o podiumd/);
    expect(screen.getByRole("button", { name: "Salvar" })).toBeDisabled();
  });
});
