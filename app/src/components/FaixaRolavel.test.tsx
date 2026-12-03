import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { FaixaRolavel } from "./FaixaRolavel";

function medidas(el: HTMLElement, cw: number, sw: number) {
  Object.defineProperty(el, "clientWidth", { configurable: true, value: cw });
  Object.defineProperty(el, "scrollWidth", { configurable: true, value: sw });
}

function montar(cw: number, sw: number) {
  render(
    <FaixaRolavel role="tablist" aria-label="faixa">
      {Array.from({ length: 12 }, (_, i) => (
        <button key={i} role="tab">{`Item ${i}`}</button>
      ))}
    </FaixaRolavel>,
  );
  const faixa = screen.getByRole("tablist");
  medidas(faixa, cw, sw);
  fireEvent.scroll(faixa);
  return faixa;
}

describe("FaixaRolavel", () => {
  it("sem overflow não mostra setas", () => {
    montar(500, 500);
    expect(screen.queryByTestId("faixa-seta-direita")).toBeNull();
    expect(screen.queryByTestId("faixa-seta-esquerda")).toBeNull();
  });

  it("com itens maiores que a largura, a seta da direita aparece e rola a faixa", () => {
    const faixa = montar(300, 900);
    const dir = screen.getByTestId("faixa-seta-direita");
    expect(screen.queryByTestId("faixa-seta-esquerda")).toBeNull();
    let pedido: ScrollToOptions | undefined;
    faixa.scrollBy = ((o: ScrollToOptions) => { pedido = o; }) as typeof faixa.scrollBy;
    fireEvent.click(dir);
    expect(pedido?.left).toBeGreaterThan(0);
  });

  it("seta da esquerda aparece depois de rolar", () => {
    const faixa = montar(300, 900);
    faixa.scrollLeft = 200;
    fireEvent.scroll(faixa);
    expect(screen.getByTestId("faixa-seta-esquerda")).toBeTruthy();
    expect(screen.getByTestId("faixa-seta-direita")).toBeTruthy();
  });

  it("roda vertical (deltaY) rola a faixa na horizontal e é consumida", () => {
    const faixa = montar(300, 900);
    const ok = fireEvent.wheel(faixa, { deltaY: 120 });
    expect(faixa.scrollLeft).toBe(120);
    expect(ok).toBe(false); // preventDefault chamado
  });

  it("roda não é interceptada no fim da faixa", () => {
    const faixa = montar(300, 900);
    faixa.scrollLeft = 600;
    const ok = fireEvent.wheel(faixa, { deltaY: 120 });
    expect(ok).toBe(true);
  });
});

describe("FaixaRolavel: teclado", () => {
  it("focar um item (Tab/setas) o traz para a vista com scrollIntoView", () => {
    montar(300, 900);
    const itens = screen.getAllByRole("tab");
    const alvo = itens[10];
    let chamado: ScrollIntoViewOptions | undefined;
    alvo.scrollIntoView = ((o?: ScrollIntoViewOptions) => { chamado = o; }) as typeof alvo.scrollIntoView;
    alvo.focus();
    expect(chamado).toEqual({ block: "nearest", inline: "nearest" });
  });
});
