import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { Spinner } from "./Spinner";

describe("Spinner", () => {
  it("é decorativo, gira e para com movimento reduzido", () => {
    render(<Spinner />);
    const s = screen.getByTestId("spinner");
    expect(s).toHaveAttribute("aria-hidden", "true");
    expect(s.getAttribute("class")).toContain("animate-spin");
    expect(s.getAttribute("class")).toContain("motion-reduce:animate-none");
  });
  it("tamanhos sm (14px) e md (18px)", () => {
    const { rerender } = render(<Spinner />);
    expect(screen.getByTestId("spinner")).toHaveAttribute("width", "14");
    rerender(<Spinner tamanho="md" />);
    expect(screen.getByTestId("spinner")).toHaveAttribute("width", "18");
  });
});
