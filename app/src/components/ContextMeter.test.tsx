import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { ContextMeter } from "./ContextMeter";

describe("ContextMeter", () => {
  it.each([
    [40_000, "claude-opus-5-5", "normal", "20% · 40 mil"],
    [128_000, "claude-opus-5-5", "atencao", "64% · 128 mil"],
    [180_000, "claude-sonnet-5-5", "critico", "90% · 180 mil"],
  ])("%s tokens (%s) → faixa %s com texto %s", (tok, model, faixa, texto) => {
    render(<ContextMeter tokens={tok} model={model} />);
    expect(screen.getByTestId("context-meter")).toHaveAttribute("data-band", faixa);
    expect(screen.getByTestId("context-meter")).toHaveTextContent(texto.split(" · ")[0]!);
    expect(screen.getByRole("meter")).toHaveAttribute("aria-valuenow", String(tok));
  });

  it("modelo sem limite conhecido mostra só o total (plano 23, item B): sem barra, sem 'sem referência' na tela, nunca 0%", () => {
    render(<ContextMeter tokens={96_000} model="gpt-6.2-astra" />);
    const m = screen.getByTestId("context-meter");
    expect(m).toHaveAttribute("data-band", "sem_referencia");
    expect(screen.getByTestId("contexto-valor")).toHaveTextContent("96 mil");
    expect(screen.queryByRole("meter")).not.toBeInTheDocument();
    expect(m).not.toHaveTextContent("0%");
    expect(screen.queryByText(/sem referência/)).not.toBeInTheDocument(); // o texto técnico fica só para o leitor de tela e o tooltip
    expect(m).toHaveAttribute("title", expect.stringContaining("não tem limite de contexto conhecido"));
  });

  it("a faixa não é só cor: o texto (atenção, renove) vai no leitor de tela e no tooltip, não na tela", () => {
    const { rerender } = render(<ContextMeter tokens={130_000} model="claude-opus-5-5" />);
    expect(screen.getByRole("meter")).toHaveAttribute("aria-valuetext", expect.stringContaining("atenção"));
    expect(screen.getByTestId("context-meter")).toHaveAttribute("title", expect.stringContaining("atenção"));
    rerender(<ContextMeter tokens={180_000} model="claude-opus-5-5" />);
    expect(screen.getByRole("meter")).toHaveAttribute("aria-valuetext", expect.stringContaining("renove"));
    expect(screen.queryByText(/renove|atenção/)).not.toBeInTheDocument();
  });

  it.each([
    [100_000, "bg-muted-foreground"], // 50%: neutra
    [119_000, "bg-muted-foreground"], // 59,5%: ainda neutra
    [120_000, "bg-wait"], // 60%: âmbar
    [170_000, "bg-wait"], // 85%: ainda âmbar
    [171_000, "bg-err"], // 85,5%: vermelha
  ])("cor da barra por faixa: %s tokens → %s", (tok, cls) => {
    render(<ContextMeter tokens={tok} model="claude-opus-5-5" />);
    expect(screen.getByRole("meter").firstElementChild!.className).toContain(cls);
  });

  // Plano 84 (R2-1): sem rótulo o iniciante não sabe do que é "64%".
  it("a porcentagem tem o rótulo 'Contexto' escrito e o tooltip explica o que é", () => {
    render(<ContextMeter tokens={128_000} model="claude-opus-5-5" />);
    const m = screen.getByTestId("context-meter");
    expect(m.textContent).toBe("Contexto 64%");
    expect(m).toHaveAttribute("title", expect.stringContaining("Quanto da memória da conversa já foi usada."));
    expect(screen.getByRole("meter")).toHaveAttribute("aria-valuetext", expect.stringContaining("Quanto da memória da conversa já foi usada."));
  });

  it("modelo sem limite: 'Contexto 96 mil', com a mesma explicação", () => {
    render(<ContextMeter tokens={96_000} model="gpt-6.2-astra" />);
    expect(screen.getByTestId("context-meter").textContent).toBe("Contexto 96 mil");
    expect(screen.getByTestId("context-meter")).toHaveAttribute("title", expect.stringContaining("Quanto da memória da conversa já foi usada."));
  });
});
