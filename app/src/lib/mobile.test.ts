import { describe, expect, it } from "vitest";
import { sess } from "@/test/fixtures";
import { indexSessions } from "./sessions";
import { ordenaParaCelular, pertoDoFim } from "./mobile";

describe("celular: regras", () => {
  it("precisa de você primeiro, depois ativa, parada, encerrada; mais recente dentro do grupo", () => {
    const a = sess({ status: "encerrada", updated_at: "2026-11-29T10:00:00Z" });
    const b = sess({ status: "ativa", updated_at: "2026-11-29T09:00:00Z" });
    const c = sess({ status: "precisa_voce", updated_at: "2026-11-29T08:00:00Z" });
    const d = sess({ status: "ativa", updated_at: "2026-11-29T11:00:00Z" });
    const e = sess({ status: "parada", updated_at: "2026-11-29T12:00:00Z" });
    expect(ordenaParaCelular(indexSessions([a, b, c, d, e])).map((s) => s.id)).toEqual([c.id, d.id, b.id, e.id, a.id]);
  });

  it("o chat só segue o fim se o dono já estava perto dele", () => {
    expect(pertoDoFim({ scrollHeight: 1000, scrollTop: 900, clientHeight: 100 })).toBe(true);
    expect(pertoDoFim({ scrollHeight: 1000, scrollTop: 200, clientHeight: 100 })).toBe(false);
  });
});
