import { describe, expect, it } from "vitest";
import type { PodiumEvent } from "@contrato/types";
import { aplicarConsumo, seloConsumo, textoOrcamento } from "./consumo";

const AT = "2026-11-29T12:00:00Z";
const orc = (level: "aviso" | "esgotado", id = "s1"): PodiumEvent => ({ type: "session.budget", at: AT, data: { session_id: id, level, used_usd: 4, budget_usd: 5, pct: 80, message: "Orçamento em 80%." } });
const rot: PodiumEvent = { type: "session.rotation", at: AT, data: { session_id: "s1", context_tokens: 160_000, ceiling: 150_000, handover_path: "/p/ESTADO_ATUAL-abc.md", message: "Contexto passou do teto." } };

describe("avisos de consumo", () => {
  it("guarda o último aviso por sessão e deixa os outros eventos passarem", () => {
    let m = aplicarConsumo({}, orc("aviso"));
    expect(m.s1).toMatchObject({ tipo: "orcamento", nivel: "aviso", message: "Orçamento em 80%." });
    m = aplicarConsumo(m, orc("esgotado"));
    expect(m.s1?.nivel).toBe("esgotado");
    m = aplicarConsumo(m, rot);
    expect(m.s1).toMatchObject({ tipo: "rotacao", message: "Contexto passou do teto." });
    const igual = aplicarConsumo(m, { type: "session.status", at: AT, data: { session_id: "s1", status: "parada", previous: "ativa" } });
    expect(igual).toBe(m);
  });

  it("o selo só vale na última hora e o esgotado é grave", () => {
    const m = aplicarConsumo({}, orc("esgotado"));
    const t = Date.parse(AT);
    expect(seloConsumo(m.s1, t + 59 * 60_000)).toEqual({ message: "Orçamento em 80%.", grave: true });
    expect(seloConsumo(m.s1, t + 61 * 60_000)).toBeUndefined();
    expect(seloConsumo(aplicarConsumo({}, orc("aviso")).s1, t)?.grave).toBe(false);
    expect(seloConsumo(undefined, t)).toBeUndefined();
  });

  it("o texto do orçamento tem palavra, não só cor", () => {
    expect(textoOrcamento("sem_orcamento", 0)).toBe("sem orçamento");
    expect(textoOrcamento("ok", 42.4)).toBe("em dia (42%)");
    expect(textoOrcamento("aviso", 85)).toBe("perto do fim (85%)");
    expect(textoOrcamento("esgotado", 100)).toBe("esgotado (100%)");
  });
});
