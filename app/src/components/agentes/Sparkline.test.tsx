import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { Sparkline } from "./Sparkline";

describe("Sparkline", () => {
  it("desenha uma linha por ponto e descreve a série em texto (não só o desenho)", () => {
    render(<Sparkline valores={[0, 1, 2, 4]} rotulo="Custo dos últimos 4 dias: US$ 7,00" />);
    const img = screen.getByRole("img", { name: "Custo dos últimos 4 dias: US$ 7,00" });
    const pontos = img.querySelector("polyline")!.getAttribute("points")!.split(" ");
    expect(pontos).toHaveLength(4);
    // o maior valor fica no topo (y menor) e o zero na base
    const y = pontos.map((p) => Number(p.split(",")[1]));
    expect(y[3]).toBeLessThan(y[0]!);
  });
  it("tudo zero: linha reta na base, sem dividir por zero", () => {
    render(<Sparkline valores={[0, 0, 0]} rotulo="x" />);
    const pts = screen.getByRole("img").querySelector("polyline")!.getAttribute("points")!;
    expect(pts).not.toMatch(/NaN|Infinity/);
  });
  it("menos de 2 pontos não renderiza nada", () => {
    const { container } = render(<Sparkline valores={[3]} rotulo="x" />);
    expect(container).toBeEmptyDOMElement();
  });
});
