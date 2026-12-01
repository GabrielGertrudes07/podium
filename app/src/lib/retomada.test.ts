import { describe, expect, it } from "vitest";
import type { PodiumEvent, Session } from "@contrato/types";
import { aplicarRetomada, seloRetomada } from "./retomada";
import { motivoParada } from "./sessions";

const ev = (n: number, at = "2026-11-29T15:00:00Z"): PodiumEvent => ({
  type: "session.auto_resume",
  at,
  data: { session_id: "s1", n, max: 3, error: "server_error", message: `Retomada automática ${n}/3 após erro de API (server_error).` },
});

describe("aplicarRetomada", () => {
  it("guarda a última retomada de cada sessão e ignora os outros eventos", () => {
    let m = aplicarRetomada({}, ev(1));
    m = aplicarRetomada(m, ev(2, "2026-11-29T15:05:00Z"));
    expect(m.s1).toEqual({ n: 2, max: 3, message: "Retomada automática 2/3 após erro de API (server_error).", at: "2026-11-29T15:05:00Z" });
    const outro: PodiumEvent = { type: "account.updated", at: "x", data: {} as never };
    expect(aplicarRetomada(m, outro)).toBe(m);
  });
});

describe("seloRetomada", () => {
  const r = aplicarRetomada({}, ev(2)).s1;
  const t0 = Date.parse("2026-11-29T15:00:00Z");
  it("mostra n/max e o erro enquanto vale a janela de uma hora", () => {
    expect(seloRetomada(r, t0 + 60_000)).toBe("Retomada automática 2/3 após erro de API (server_error).");
  });
  it("some depois de uma hora (o limite é por hora) e sem retomada", () => {
    expect(seloRetomada(r, t0 + 61 * 60_000)).toBe("");
    expect(seloRetomada(undefined, t0)).toBe("");
  });
});

describe("motivos de parada do plano 42", () => {
  const s = (stopped_reason: string) => ({ status: "parada", stopped_reason }) as Session;
  it.each([
    ["erro_api", "erro de API; retomando sozinha"],
    ["erro_api_definitivo", "erro de API que repetir não resolve"],
    ["limite_conta", "limite da conta; não retoma sozinha"],
    ["limite_retomadas", "retomadas automáticas esgotadas (3 por hora)"],
  ])("%s", (codigo, texto) => expect(motivoParada(s(codigo))).toBe(texto));
});
