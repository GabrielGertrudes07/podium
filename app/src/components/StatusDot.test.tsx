import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { StatusDot } from "./StatusDot";

describe("StatusDot: motivo da parada (plano 18)", () => {
  it("mostra 'parou: …' no tooltip e para o leitor de tela quando há motivo", () => {
    const { container } = render(<StatusDot status="parada" motivo="daemon reiniciou" />);
    expect(container.firstElementChild).toHaveAttribute("title", "parou: daemon reiniciou");
    expect(screen.getByText(", parou: daemon reiniciou")).toHaveClass("sr-only");
  });

  it("sem motivo, não põe tooltip", () => {
    const { container } = render(<StatusDot status="parada" />);
    expect(container.firstElementChild).not.toHaveAttribute("title");
  });
});
