import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { ProximoTurnoView, mmss, segundosParaExpirar } from "./ProximoTurno";
import { sessionCost } from "@/test/costFixtures";

const USO = "2026-11-28T14:00:00.000Z";
const t0 = Date.parse(USO);
const base = sessionCost({ session_id: "s", ultimo_uso: USO, ttl_cache: 300, custo_proximo_turno_estimado: { quente: 0.02, frio: 0.25 } });

describe("ProximoTurno", () => {
  it("conta o tempo à mão: 5 min de TTL, 90 s depois faltam 03:30", () => {
    expect(segundosParaExpirar(base, t0 + 90_000)).toBe(210);
    expect(mmss(210)).toBe("03:30");
    expect(segundosParaExpirar(base, t0 + 400_000)).toBe(0);
    expect(segundosParaExpirar({ ultimo_uso: "", ttl_cache: 300 }, t0)).toBeNull();
  });
  it("cache quente mostra o custo quente, a contagem e o rótulo de estimativa", () => {
    render(<ProximoTurnoView c={base} agora={t0 + 90_000} />);
    expect(screen.getByTestId("proximo-turno").textContent).toBe("próximo turno ≈ US$ 0,02 (estimativa; cache expira em 03:30)");
  });
  it("cache expirado mostra o custo frio", () => {
    render(<ProximoTurnoView c={base} agora={t0 + 301_000} />);
    expect(screen.getByTestId("proximo-turno").textContent).toContain("≈ US$ 0,25 (estimativa; cache expirou)");
  });
  it("sem estimativa não renderiza nada", () => {
    const { container } = render(<ProximoTurnoView c={{ ...base, custo_proximo_turno_estimado: null }} agora={t0} />);
    expect(container.firstChild).toBeNull();
  });
});
