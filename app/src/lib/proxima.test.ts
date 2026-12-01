import { describe, expect, it } from "vitest";
import { sess } from "@/test/fixtures";
import { marcador, naoLida, proximaQuePrecisa } from "./proxima";

describe("Espaço: próxima sessão que precisa de você", () => {
  it("DEFEITO: pula para precisa_voce antes de parada não lida; cíclico; ignora ativa, encerrada e lidas", () => {
    const ativa = sess({ status: "ativa" });
    const enc = sess({ status: "encerrada" });
    const parada = sess({ status: "parada", stopped_at: "2026-11-29T10:00:00Z" });
    const lida = sess({ status: "parada", stopped_at: "2026-11-29T09:00:00Z" });
    const a = sess({ status: "precisa_voce", updated_at: "2026-11-29T10:30:00Z" });
    const b = sess({ status: "precisa_voce", updated_at: "2026-11-29T10:10:00Z" });
    const todas = [ativa, enc, parada, lida, a, b];
    const lidas = { [lida.id]: marcador(lida) };
    // quem espera há mais tempo vem primeiro: b, a, depois a parada não lida
    expect(proximaQuePrecisa(todas, ativa.id, lidas)?.id).toBe(b.id);
    expect(proximaQuePrecisa(todas, b.id, lidas)?.id).toBe(a.id);
    expect(proximaQuePrecisa(todas, a.id, lidas)?.id).toBe(parada.id);
    expect(proximaQuePrecisa(todas, parada.id, lidas)?.id).toBe(b.id); // dá a volta
  });

  it("sem ninguém esperando devolve null; a única que espera é ela mesma quando já é a atual", () => {
    expect(proximaQuePrecisa([sess({ status: "ativa" }), sess({ status: "encerrada" })], null, {})).toBeNull();
    const so = sess({ status: "precisa_voce" });
    expect(proximaQuePrecisa([so], so.id, {})?.id).toBe(so.id);
  });

  it("parada vira lida pelo marcador e volta a ser não lida quando para de novo", () => {
    const s = sess({ status: "parada", stopped_at: "2026-11-29T10:00:00Z" });
    expect(naoLida(s, {})).toBe(true);
    expect(naoLida(s, { [s.id]: marcador(s) })).toBe(false);
    expect(naoLida({ ...s, stopped_at: "2026-11-29T11:00:00Z" }, { [s.id]: marcador(s) })).toBe(true);
  });

  it("executora parada não conta (a orquestradora confere); precisa_voce da executora conta; órfã é raiz", () => {
    const mae = sess({ orchestrator: true, status: "ativa" });
    const filhaParada = sess({ status: "parada", parent_id: mae.id });
    const filhaEspera = sess({ status: "precisa_voce", parent_id: mae.id });
    const orfaParada = sess({ status: "parada", parent_id: mae.id, orphan: true });
    const r = [mae, filhaParada, filhaEspera, orfaParada];
    expect(proximaQuePrecisa(r, null, {})?.id).toBe(filhaEspera.id);
    expect(proximaQuePrecisa(r, filhaEspera.id, {})?.id).toBe(orfaParada.id);
  });
});

describe("plano 62: esperando segundo plano não pede o dono", () => {
  it("DEFEITO: parada por background não é não lida nem entra na fila; ao virar fim_do_turno entra", () => {
    const fundo = sess({ status: "parada", stopped_reason: "background", stopped_at: "2026-11-29T10:00:00Z" });
    expect(naoLida(fundo, {})).toBe(false);
    expect(proximaQuePrecisa([fundo], null, {})).toBeNull();
    const fim = { ...fundo, stopped_reason: "fim_do_turno", stopped_at: "2026-11-29T10:20:00Z" };
    expect(naoLida(fim, {})).toBe(true);
    expect(proximaQuePrecisa([fim], null, {})?.id).toBe(fim.id);
  });
});

describe("marcar como não lida (plano 43)", () => {
  it("DEFEITO: parada já lida volta a contar e entra na fila", async () => {
    const { marcarNaoLida, filaQuePrecisa } = await import("./proxima");
    const s = sess({ status: "parada", stopped_at: "2026-11-29T10:00:00Z" });
    const l = { [s.id]: marcador(s) };
    expect(filaQuePrecisa([s], l)).toHaveLength(0);
    marcarNaoLida(l, s.id);
    expect(naoLida(s, l)).toBe(true);
    expect(filaQuePrecisa([s], l).map((x) => x.id)).toEqual([s.id]);
  });
});
