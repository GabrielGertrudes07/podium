import { afterEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { DesfazerAviso, TEMPO_DESFAZER_MS } from "./DesfazerAviso";

describe("DesfazerAviso (plano 19, item E)", () => {
  afterEach(() => vi.useRealTimers());

  it("dura 8 s: some sozinho no tempo e não antes", () => {
    vi.useFakeTimers();
    const onExpirar = vi.fn();
    render(<DesfazerAviso texto="Encerrada." onDesfazer={() => {}} onExpirar={onExpirar} />);
    expect(TEMPO_DESFAZER_MS).toBe(8000);
    expect(screen.getByRole("status")).toHaveTextContent("Encerrada.");
    act(() => void vi.advanceTimersByTime(7999));
    expect(onExpirar).not.toHaveBeenCalled();
    act(() => void vi.advanceTimersByTime(1));
    expect(onExpirar).toHaveBeenCalledTimes(1);
  });

  it("Desfazer chama a ação e não deixa o aviso expirar depois", () => {
    vi.useFakeTimers();
    const onDesfazer = vi.fn();
    const onExpirar = vi.fn();
    render(<DesfazerAviso texto="Encerrada." onDesfazer={onDesfazer} onExpirar={onExpirar} />);
    fireEvent.click(screen.getByRole("button", { name: "Desfazer" }));
    expect(onDesfazer).toHaveBeenCalledTimes(1);
    act(() => void vi.advanceTimersByTime(20_000));
    expect(onExpirar).not.toHaveBeenCalled();
  });

  it("o botão tem alvo de 44 px", () => {
    render(<DesfazerAviso texto="Encerrada." onDesfazer={() => {}} onExpirar={() => {}} />);
    expect(screen.getByRole("button", { name: "Desfazer" }).className).toMatch(/min-h-\[44px\]/);
  });
});
