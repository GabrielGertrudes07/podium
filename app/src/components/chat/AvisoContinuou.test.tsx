import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { AvisoContinuou } from "./AvisoContinuou";

describe("AvisoContinuou: o Entendi vale por sessão nova", () => {
  it("fechado, não volta ao desmontar e montar de novo a mesma sessão", async () => {
    const { unmount } = render(<AvisoContinuou sessaoId="nova-1" />);
    await userEvent.click(screen.getByRole("button", { name: "Entendi" }));
    expect(screen.queryByTestId("continuou-em-nova")).toBeNull();
    unmount();
    render(<AvisoContinuou sessaoId="nova-1" />);
    expect(screen.queryByTestId("continuou-em-nova")).toBeNull();
  });

  it("outra sessão que também continuou ainda mostra o cartão", async () => {
    const { rerender } = render(<AvisoContinuou sessaoId="nova-1" />);
    await userEvent.click(screen.getByRole("button", { name: "Entendi" }));
    rerender(<AvisoContinuou sessaoId="nova-2" />);
    expect(screen.getByTestId("continuou-em-nova")).toBeInTheDocument();
  });
});
