import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { conta } from "@/test/fixtures";
import { CotaPorConta } from "./CotaPorConta";

describe("CotaPorConta", () => {
  it("mostra a cota real de cada janela e nenhuma estimativa", () => {
    render(<CotaPorConta contas={[conta({ id: "principal", name: "principal", window_5h: { used_pct: 45, resets_at: "2026-11-29T02:30:00Z" }, window_7d: { used_pct: 75.4, resets_at: "2026-12-01T12:00:00Z" } })]} />);
    expect(screen.getByTestId("conta-5h-principal")).toHaveTextContent("usado 45%");
    expect(screen.getByTestId("conta-7d-principal")).toHaveTextContent("usado 75%");
    expect(document.body.textContent).not.toMatch(/calibrando|estimativa|fora de sessões|~\d/i);
  });

  it("janela sem leitura (resets_at de 1970): 'sem dado', sem número inventado", () => {
    render(<CotaPorConta contas={[conta({ id: "z", name: "z", window_5h: { used_pct: 0, resets_at: "1970-01-01T00:00:00Z" } })]} />);
    expect(screen.getByTestId("conta-5h-z")).toHaveTextContent("sem dado");
    expect(screen.getByTestId("conta-5h-z")).not.toHaveTextContent("usado");
  });

  it("plano 80: conta com leitura e janela de 5 h sem reinício (null): 'sem janela ativa', não 'sem dado' nem 1970", () => {
    render(<CotaPorConta contas={[conta({ id: "g2", name: "g2", window_5h: { used_pct: 0, resets_at: null } })]} />);
    expect(screen.getByTestId("conta-5h-g2")).toHaveTextContent("sem janela ativa");
    expect(screen.getByTestId("conta-5h-g2")).not.toHaveTextContent(/sem dado|1970|usado/);
    expect(screen.getByTestId("conta-7d-g2")).toHaveTextContent("usado");
  });

  it("plano 80: conta sem leitura nenhuma (tudo null, updated_at de 1970): 'sem dado'", () => {
    render(<CotaPorConta contas={[conta({ id: "n", name: "n", updated_at: "1970-01-01T00:00:00Z", window_5h: { used_pct: 0, resets_at: null } })]} />);
    expect(screen.getByTestId("conta-5h-n")).toHaveTextContent("sem dado");
  });

  it("sem contas: aviso, sem lista vazia", () => {
    render(<CotaPorConta contas={[]} />);
    expect(screen.getByText(/Nenhuma conta com leitura/)).toBeInTheDocument();
  });
});
