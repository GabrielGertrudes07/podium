import { describe, expect, it } from "vitest";
import { act, render } from "@testing-library/react";
import { useState } from "react";
import { LinhaMemo } from "./LinhaMemo";
import { intervaloDoTick, segundosParaExpirar } from "./ProximoTurno";

describe("LinhaMemo", () => {
  it("evento de uma sessão não renderiza a linha de outra", () => {
    const contagem: Record<string, number> = { a: 0, b: 0 };
    let atualizar: (v: { a: string; b: string }) => void = () => {};
    function Lista() {
      const [m, setM] = useState({ a: "x", b: "y" });
      atualizar = setM;
      return (
        <>
          {(["a", "b"] as const).map((id) => (
            <LinhaMemo key={id} deps={[m[id]]} render={() => { contagem[id]++; return <i>{m[id]}</i>; }} />
          ))}
        </>
      );
    }
    const { container } = render(<Lista />);
    expect(contagem).toEqual({ a: 1, b: 1 });
    act(() => atualizar({ a: "novo", b: "y" }));
    expect(contagem).toEqual({ a: 2, b: 1 });
    expect(container.textContent).toBe("novoy");
  });
});

describe("intervaloDoTick", () => {
  const base = { ttl_cache: 300, custo_proximo_turno_estimado: { quente: 1, frio: 2 } } as never;
  const agora = Date.parse("2026-01-01T00:00:00Z");
  const com = (faltaS: number) => ({ ...(base as object), ultimo_uso: new Date(agora - (300 - faltaS) * 1000).toISOString() }) as never;
  it("longe do limite 1 min, perto 1 s, expirado ou sem contagem nenhum", () => {
    expect(segundosParaExpirar(com(200), agora)).toBe(200);
    expect(intervaloDoTick(com(200), agora)).toBe(60_000);
    expect(intervaloDoTick(com(30), agora)).toBe(1000);
    expect(intervaloDoTick(com(0), agora)).toBeNull();
    expect(intervaloDoTick(undefined, agora)).toBeNull();
  });
});
