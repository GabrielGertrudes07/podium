import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { Divisoria } from "./Divisoria";

function montar(lado: "esq" | "dir" = "esq") {
  const onMudar = vi.fn();
  const onReset = vi.fn();
  render(<Divisoria lado={lado} rotulo="Largura teste" valor={300} min={220} max={700} onMudar={onMudar} onReset={onReset} />);
  return { onMudar, onReset, alca: screen.getByRole("separator", { name: "Largura teste" }) };
}

describe("Divisoria", () => {
  it("expõe role=separator com aria-valuenow/min/max e recebe foco por teclado", () => {
    const { alca } = montar();
    expect(alca).toHaveAttribute("aria-valuenow", "300");
    expect(alca).toHaveAttribute("aria-valuemin", "220");
    expect(alca).toHaveAttribute("aria-valuemax", "700");
    expect(alca).toHaveAttribute("tabindex", "0");
    expect(alca.className).toMatch(/cursor-col-resize/);
    expect(alca.className).toMatch(/\bw-3\b/); // 12 px ≥ 8 px de alvo
    expect(alca.className).toMatch(/\bhidden\b.*\bmd:flex\b/); // desligada em tela estreita
  });
  it("seta direita/esquerda move 16 px e salva (lateral esquerda)", () => {
    const { alca, onMudar } = montar("esq");
    fireEvent.keyDown(alca, { key: "ArrowRight" });
    fireEvent.keyDown(alca, { key: "ArrowLeft" });
    expect(onMudar).toHaveBeenNthCalledWith(1, 316, true);
    expect(onMudar).toHaveBeenNthCalledWith(2, 284, true);
  });
  it("na lateral direita a seta direita encolhe a coluna (a divisória anda para a direita)", () => {
    const { alca, onMudar } = montar("dir");
    fireEvent.keyDown(alca, { key: "ArrowRight" });
    expect(onMudar).toHaveBeenCalledWith(284, true);
  });
  it("outras teclas não fazem nada", () => {
    const { alca, onMudar } = montar();
    fireEvent.keyDown(alca, { key: "ArrowUp" });
    expect(onMudar).not.toHaveBeenCalled();
  });
  it("arrastar muda sem salvar e soltar salva o valor final", () => {
    const { alca, onMudar } = montar("esq");
    fireEvent.pointerDown(alca, { clientX: 100, pointerId: 1, button: 0 });
    fireEvent.pointerMove(alca, { clientX: 150, pointerId: 1 });
    expect(onMudar).toHaveBeenLastCalledWith(350, false);
    fireEvent.pointerUp(alca, { clientX: 150, pointerId: 1 });
    expect(onMudar).toHaveBeenLastCalledWith(350, true);
  });
  it("arrastar a alça da direita para a esquerda alarga a coluna", () => {
    const { alca, onMudar } = montar("dir");
    fireEvent.pointerDown(alca, { clientX: 500, pointerId: 1, button: 0 });
    fireEvent.pointerMove(alca, { clientX: 450, pointerId: 1 });
    expect(onMudar).toHaveBeenLastCalledWith(350, false);
  });
  it("mover o ponteiro sem ter apertado não faz nada", () => {
    const { alca, onMudar } = montar();
    fireEvent.pointerMove(alca, { clientX: 200, pointerId: 1 });
    expect(onMudar).not.toHaveBeenCalled();
  });
  it("duplo clique volta ao padrão", () => {
    const { alca, onReset } = montar();
    fireEvent.doubleClick(alca);
    expect(onReset).toHaveBeenCalledTimes(1);
  });
});
