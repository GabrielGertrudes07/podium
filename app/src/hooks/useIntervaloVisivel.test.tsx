import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderHook } from "@testing-library/react";
import { useIntervaloVisivel } from "./useIntervaloVisivel";

function ocultar(h: boolean) {
  Object.defineProperty(document, "hidden", { configurable: true, get: () => h });
  document.dispatchEvent(new Event("visibilitychange"));
}

describe("useIntervaloVisivel", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    ocultar(false);
  });
  afterEach(() => {
    ocultar(false);
    vi.useRealTimers();
  });

  it("roda a cada intervalo com a janela visível", () => {
    const fn = vi.fn();
    renderHook(() => useIntervaloVisivel(fn, 1000));
    vi.advanceTimersByTime(3000);
    expect(fn).toHaveBeenCalledTimes(3);
  });

  it("com a janela oculta não roda nada; ao voltar roda uma vez na hora e retoma", () => {
    const fn = vi.fn();
    renderHook(() => useIntervaloVisivel(fn, 1000));
    ocultar(true);
    vi.advanceTimersByTime(60_000);
    expect(fn).not.toHaveBeenCalled();
    ocultar(false);
    expect(fn).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(2000);
    expect(fn).toHaveBeenCalledTimes(3);
  });

  it("montado com a janela oculta não agenda; ativo=false desliga", () => {
    const fn = vi.fn();
    ocultar(true);
    renderHook(() => useIntervaloVisivel(fn, 1000));
    vi.advanceTimersByTime(5000);
    expect(fn).not.toHaveBeenCalled();
    ocultar(false);
    const g = vi.fn();
    renderHook(() => useIntervaloVisivel(g, 1000, false));
    ocultar(true);
    ocultar(false);
    vi.advanceTimersByTime(5000);
    expect(g).not.toHaveBeenCalled();
  });
});
