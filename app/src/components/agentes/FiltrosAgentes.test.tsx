import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { FiltrosAgentes } from "./FiltrosAgentes";

const contagem = { todos: 5, precisam: 3, rodando: 1, pausados: 0, rascunhos: 1, falharam: 1 };

describe("FiltrosAgentes", () => {
  it("cada filtro é um botão com aria-pressed e a contagem em texto; só o ativo fica pressionado", async () => {
    const onChange = vi.fn();
    render(<FiltrosAgentes valor="todos" contagem={contagem} onChange={onChange} />);
    expect(screen.getByRole("button", { name: /Todos 5/ })).toHaveAttribute("aria-pressed", "true");
    const precisam = screen.getByRole("button", { name: /Precisam de mim 3/ });
    expect(precisam).toHaveAttribute("aria-pressed", "false");
    await userEvent.click(precisam);
    expect(onChange).toHaveBeenCalledWith("precisam");
  });
  it("filtro sem agente some, mas o ativo fica mesmo zerado (para poder sair dele)", () => {
    const { rerender } = render(<FiltrosAgentes valor="todos" contagem={contagem} onChange={vi.fn()} />);
    expect(screen.queryByRole("button", { name: /Pausados/ })).toBeNull();
    rerender(<FiltrosAgentes valor="pausados" contagem={contagem} onChange={vi.fn()} />);
    expect(screen.getByRole("button", { name: /Pausados 0/ })).toHaveAttribute("aria-pressed", "true");
  });
  it("teclado: Tab chega e Enter aciona; no celular o alvo tem 44 px", async () => {
    const onChange = vi.fn();
    render(<FiltrosAgentes valor="todos" contagem={contagem} onChange={onChange} celular />);
    await userEvent.tab();
    await userEvent.tab();
    await userEvent.keyboard("{Enter}");
    expect(onChange).toHaveBeenCalledWith("precisam");
    expect(screen.getByRole("button", { name: /Rodando/ }).className).toContain("min-h-[44px]");
  });
});
