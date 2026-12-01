import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { AvisoCacheFrioView, cacheFrioAgora } from "./AvisoCacheFrio";

const FRIO = "2026-11-30T12:00:00Z";
const t0 = Date.parse(FRIO);
const base = { status: "parada" as const, context_tokens: 100_000, cache_frio_desde: FRIO, custo_retomar_usd: 0.25 };

describe("AvisoCacheFrio", () => {
  it("só aparece depois do TTL, com contexto > 50 mil e sessão parada", () => {
    expect(cacheFrioAgora(base, t0 - 1000)).toBe(false); // ainda quente
    expect(cacheFrioAgora(base, t0)).toBe(true);
    expect(cacheFrioAgora({ ...base, context_tokens: 50_000 }, t0 + 1)).toBe(false); // contexto pequeno
    expect(cacheFrioAgora({ ...base, status: "ativa" }, t0 + 1)).toBe(false);
    expect(cacheFrioAgora({ ...base, cache_frio_desde: undefined }, t0 + 1)).toBe(false); // daemon antigo
  });
  it("mostra a linha com o custo e o botão; some quando a sessão volta a trabalhar", () => {
    const onNova = vi.fn();
    const { rerender } = render(<AvisoCacheFrioView s={base} agora={t0 + 1} onNovaComResumo={onNova} />);
    expect(screen.getByTestId("aviso-cache-frio").textContent).toContain("Cache frio: retomar custa ~US$ 0,25. Se for assunto novo, abra sessão nova.");
    fireEvent.click(screen.getByRole("button", { name: "Nova sessão com resumo" }));
    expect(onNova).toHaveBeenCalledOnce();
    rerender(<AvisoCacheFrioView s={{ ...base, status: "ativa" }} agora={t0 + 1} onNovaComResumo={onNova} />);
    expect(screen.queryByTestId("aviso-cache-frio")).toBeNull();
  });
  it("não bloqueia: é só texto e botão, sem nada que desabilite o envio", () => {
    const { container } = render(<AvisoCacheFrioView s={base} agora={t0 + 1} />);
    expect(container.querySelectorAll("button").length).toBe(0); // sem onNovaComResumo, nem botão
    expect(screen.getByTestId("aviso-cache-frio")).toBeTruthy();
  });
  it("fica dentro da coluna do compositor (mesmas classes), não solto na borda", () => {
    render(<AvisoCacheFrioView s={base} agora={t0 + 1} />);
    const coluna = screen.getByTestId("aviso-cache-frio").closest('[data-testid="coluna-chat"]');
    expect(coluna).not.toBeNull();
    expect(coluna!.className).toContain("px-5");
    expect(coluna!.firstElementChild!.className).toContain("mx-auto");
    expect(coluna!.firstElementChild!.className).toContain("max-w-[720px]");
  });
  it("não aparece com tarefa em segundo plano: o agente retoma sozinho", () => {
    const { rerender } = render(<AvisoCacheFrioView s={base} agora={t0 + 1} emSegundoPlano={2} />);
    expect(screen.queryByTestId("aviso-cache-frio")).toBeNull();
    rerender(<AvisoCacheFrioView s={base} agora={t0 + 1} emSegundoPlano={0} />);
    expect(screen.getByTestId("aviso-cache-frio")).toBeTruthy();
  });
});
