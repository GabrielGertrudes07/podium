import { describe, expect, it } from "vitest";
import type { DaemonStatus } from "@contrato/types";
import { pedido, sess } from "@/test/fixtures";
import { itensParaVoce } from "./paraVoce";

const st = (p: Partial<DaemonStatus> = {}): DaemonStatus => ({ version: "x", restart_pending: false, restart_blocked: false, idle_minutes: 10, ...p });

describe("itensParaVoce", () => {
  it("vazio: nada esperando, sem reinício", () => {
    const r = itensParaVoce([], [sess({ status: "parada" })], st());
    expect(r).toMatchObject({ total: 0, reinicioPendente: false, reinicioBloqueado: false });
  });

  it("soma pedidos, sessões precisa_voce e o aviso de reinício", () => {
    const a = sess({ status: "precisa_voce" });
    const r = itensParaVoce([pedido({ kind: "automacao" }), pedido({ kind: "virar_orquestradora" })], [a], st({ restart_pending: true }));
    expect(r.total).toBe(4);
    expect(r.sessoes.map((s) => s.id)).toEqual([a.id]);
  });

  it("sessão precisa_voce que já tem pedido pendente não aparece duas vezes", () => {
    const a = sess({ status: "precisa_voce" });
    const r = itensParaVoce([pedido({ session_id: a.id })], [a], st());
    expect(r.sessoes).toEqual([]);
    expect(r.total).toBe(1);
  });

  it("bloqueia o reinício com sessão ativa na lista OU restart_blocked do daemon", () => {
    expect(itensParaVoce([], [sess({ status: "ativa" })], st({ restart_pending: true })).reinicioBloqueado).toBe(true);
    expect(itensParaVoce([], [sess({ status: "parada" })], st({ restart_pending: true, restart_blocked: true })).reinicioBloqueado).toBe(true);
    expect(itensParaVoce([], [sess({ status: "parada" })], st({ restart_pending: true })).reinicioBloqueado).toBe(false);
  });

  it("daemon antigo sem /v1/status (null): sem aviso de reinício", () => {
    expect(itensParaVoce([], [], null).reinicioPendente).toBe(false);
  });
});
