import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { CHIP } from "@/lib/chat/chips";
import { ChipsResposta, SEGURAR_MS } from "./ChipsResposta";

afterEach(() => { cleanup(); vi.useRealTimers(); });
const chips = [CHIP.continua, CHIP.mergeia];

describe("ChipsResposta", () => {
  it("sem chips não desenha nada", () => {
    const { container } = render(<ChipsResposta chips={[]} onEnviar={vi.fn()} onEditar={vi.fn()} />);
    expect(container.firstChild).toBeNull();
  });

  it("toque envia a frase e não edita", () => {
    const onEnviar = vi.fn();
    const onEditar = vi.fn();
    render(<ChipsResposta chips={chips} onEnviar={onEnviar} onEditar={onEditar} />);
    const b = screen.getByRole("button", { name: "Mergeia" });
    fireEvent.pointerDown(b);
    fireEvent.pointerUp(b);
    fireEvent.click(b);
    expect(onEnviar).toHaveBeenCalledWith("Mergeia");
    expect(onEditar).not.toHaveBeenCalled();
  });

  it("segurar edita (e o click seguinte não envia)", () => {
    vi.useFakeTimers();
    const onEnviar = vi.fn();
    const onEditar = vi.fn();
    render(<ChipsResposta chips={chips} onEnviar={onEnviar} onEditar={onEditar} />);
    const b = screen.getByRole("button", { name: "Continua" });
    fireEvent.pointerDown(b);
    act(() => { vi.advanceTimersByTime(SEGURAR_MS + 10); });
    fireEvent.pointerUp(b);
    fireEvent.click(b);
    expect(onEditar).toHaveBeenCalledWith("Continua");
    expect(onEnviar).not.toHaveBeenCalled();
    fireEvent.click(b); // um toque novo depois volta a enviar
    expect(onEnviar).toHaveBeenCalledWith("Continua");
  });

  it("soltar antes do tempo cancela a edição; Shift+clique edita", () => {
    vi.useFakeTimers();
    const onEnviar = vi.fn();
    const onEditar = vi.fn();
    render(<ChipsResposta chips={chips} onEnviar={onEnviar} onEditar={onEditar} />);
    const b = screen.getByRole("button", { name: "Continua" });
    fireEvent.pointerDown(b);
    fireEvent.pointerUp(b);
    act(() => { vi.advanceTimersByTime(SEGURAR_MS * 2); });
    expect(onEditar).not.toHaveBeenCalled();
    fireEvent.click(b, { shiftKey: true });
    expect(onEditar).toHaveBeenCalledWith("Continua");
    expect(onEnviar).not.toHaveBeenCalled();
  });
});
