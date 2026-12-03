import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { MarcarPrint } from "./MarcarPrint";

function desenhar(de: [number, number], ate: [number, number]) {
  const c = screen.getByTestId("marcar-canvas");
  c.getBoundingClientRect = () => ({ left: 0, top: 0, width: 100, height: 100, right: 100, bottom: 100, x: 0, y: 0, toJSON() {} });
  fireEvent.pointerDown(c, { clientX: de[0], clientY: de[1], pointerId: 1 });
  fireEvent.pointerMove(c, { clientX: ate[0], clientY: ate[1], pointerId: 1 });
  fireEvent.pointerUp(c, { pointerId: 1 });
}

describe("MarcarPrint", () => {
  it("desenha, desfaz a última, limpa tudo e exporta com a legenda", async () => {
    const exportar = vi.fn(async () => new File(["x"], "a-marcado.png", { type: "image/png" }));
    const onAplicar = vi.fn();
    render(<MarcarPrint src="data:image/png;base64,AA" nome="a.png" onAplicar={onAplicar} onCancelar={() => {}} exportar={exportar} />);
    const img = document.querySelector("img")!;
    Object.defineProperty(img, "naturalWidth", { value: 100 });
    Object.defineProperty(img, "naturalHeight", { value: 100 });
    fireEvent.load(img);
    fireEvent.click(screen.getByText("Círculo"));
    desenhar([10, 10], [50, 50]);
    desenhar([60, 60], [90, 90]);
    expect(screen.getByTestId("marcar-legenda").textContent).toMatch(/^2 marcas: círculo em 30×30; círculo em 75×75$/);
    fireEvent.click(screen.getByText("Desfazer"));
    expect(screen.getByTestId("marcar-legenda").textContent).toBe("1 marca: círculo em 30×30");
    fireEvent.click(screen.getByText("Usar com marcas"));
    await vi.waitFor(() => expect(onAplicar).toHaveBeenCalledWith(expect.any(File), "1 marca: círculo em 30×30"));
    fireEvent.click(screen.getByText("Limpar tudo"));
    expect(screen.getByTestId("marcar-legenda").textContent).toMatch(/Arraste/);
  });

  function montar() {
    render(<MarcarPrint src="data:image/png;base64,AA" nome="a.png" onAplicar={() => {}} onCancelar={() => {}} exportar={vi.fn()} />);
    const img = document.querySelector("img")!;
    Object.defineProperty(img, "naturalWidth", { value: 100 });
    Object.defineProperty(img, "naturalHeight", { value: 100 });
    fireEvent.load(img);
    fireEvent.click(screen.getByText("Texto"));
    const c = screen.getByTestId("marcar-canvas");
    c.getBoundingClientRect = () => ({ left: 0, top: 0, width: 100, height: 100, right: 100, bottom: 100, x: 0, y: 0, toJSON() {} });
    fireEvent.pointerDown(c, { clientX: 20, clientY: 30, pointerId: 1 });
  }

  it("texto: campo inline no ponto tocado, Enter vira marca e window.prompt não é chamado", () => {
    const prompt = vi.spyOn(window, "prompt");
    montar();
    const campo = screen.getByTestId("marcar-texto") as HTMLInputElement;
    expect(campo.style.left).toBe("20px");
    expect(campo.style.top).toBe("30px");
    fireEvent.change(campo, { target: { value: "deslocado aqui" } });
    fireEvent.keyDown(campo, { key: "Enter" });
    expect(screen.queryByTestId("marcar-texto")).toBeNull();
    expect(screen.getByTestId("marcar-legenda").textContent).toBe('1 marca: texto "deslocado aqui" em 20×30');
    expect(prompt).not.toHaveBeenCalled();
    prompt.mockRestore();
  });

  it("texto: Esc cancela sem criar marca", () => {
    montar();
    const campo = screen.getByTestId("marcar-texto");
    fireEvent.change(campo, { target: { value: "x" } });
    fireEvent.keyDown(campo, { key: "Escape" });
    expect(screen.queryByTestId("marcar-texto")).toBeNull();
    expect(screen.getByTestId("marcar-legenda").textContent).toMatch(/Arraste/);
  });
});
