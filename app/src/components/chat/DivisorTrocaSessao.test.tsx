// Plano 199: o divisor "Trocou de sessão" mostra de → para, a hora em America/Sao_Paulo e o motivo.
import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import type { SessionAnterior } from "@contrato/types";
import { DivisorTrocaSessao, horaDaTroca } from "./DivisorTrocaSessao";

const item = (p: Partial<SessionAnterior> = {}): SessionAnterior => ({ id: "a", title: "PLANO 7", para_id: "b", para_title: "PLANO 7 (continuação)", trocou_em: "2026-12-02T17:05:00Z", motivo: "contexto", disponivel: true, ...p });

describe("DivisorTrocaSessao", () => {
  it("de → para, hora de Brasília (UTC-3) e motivo teto de contexto", () => {
    render(<DivisorTrocaSessao item={item()} />);
    const d = screen.getByTestId("divisor-troca-sessao");
    expect(d.getAttribute("role")).toBe("separator");
    const t = d.textContent ?? "";
    expect(t).toContain("Trocou de sessão");
    expect(t).toContain("“PLANO 7” → “PLANO 7 (continuação)”");
    expect(t).toContain("02/12 às 14:05"); // 17:05 UTC = 14:05 em America/Sao_Paulo
    expect(t).toContain("teto de contexto");
  });

  it("motivo renovada e sessão sem título", () => {
    render(<DivisorTrocaSessao item={item({ motivo: "renovada", title: "" })} />);
    const t = screen.getByTestId("divisor-troca-sessao").textContent ?? "";
    expect(t).toContain("sessão renovada");
    expect(t).toContain("“sessão anterior” →");
  });

  it("hora inválida não quebra: some do divisor", () => {
    expect(horaDaTroca("lixo")).toBe("");
    render(<DivisorTrocaSessao item={item({ trocou_em: "lixo" })} />);
    expect(screen.getByTestId("divisor-troca-sessao").textContent).not.toContain("undefined");
  });
});
