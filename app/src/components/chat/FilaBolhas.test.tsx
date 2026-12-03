import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { FilaBolhas } from "./FilaBolhas";

const fila = [{ id: "m1", texto: "oi", anexos: 0 }] as never;
const base = { fila, rodando: true, parando: false, onCancelar: vi.fn(), onEditar: vi.fn() };

describe("FilaBolhas (plano 239 na fila em bolhas)", () => {
  it("com pergunta aberta explica por que a fila espera", () => {
    render(<FilaBolhas {...base} esperaPergunta />);
    expect(screen.getByTestId("fila-motivo").textContent).toBe("espera a sua resposta à pergunta");
  });
  it("sem pergunta aberta não mostra o motivo", () => {
    render(<FilaBolhas {...base} />);
    expect(screen.queryByTestId("fila-motivo")).toBeNull();
  });
});
