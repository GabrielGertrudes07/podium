import { describe, expect, it } from "vitest";
import type { Esforco, PodiumEvent } from "@contrato/types";
import { esforco, plano } from "@/test/esforcoFixtures";
import { alertaDoEsforco, aplicaEventoEsforco, erroDeDecisao, ordenaEsforcos, precisaDoDono, respostasIniciais, temCritico } from "./esforco";


const aguardando = (p: Partial<Esforco> = {}) =>
  esforco({ state: "aguardando_aprovacao", pending: "plano", proposal: { version: 1, kind: "plano", plans: [plano(1)], total_usd: 5 }, ...p });

describe("esforço (plano 59B)", () => {
  it("só espera o dono o esforço aguardando aprovação com proposta; Crítico exige confirmação", () => {
    expect(precisaDoDono(aguardando())).toBe(true);
    expect(precisaDoDono(esforco({ state: "aguardando_aprovacao" }))).toBe(false); // sem proposta não há o que decidir
    expect(precisaDoDono(esforco())).toBe(false);
    expect(temCritico(aguardando())).toBe(false);
    expect(temCritico(aguardando({ proposal: { version: 1, kind: "plano", plans: [plano(1), plano(2, "critico")], total_usd: 10 } }))).toBe(true);
  });

  it("ordena: quem espera o dono primeiro, depois os ativos, depois os fechados; empate pelo mais recente", () => {
    const l = ordenaEsforcos([
      esforco({ id: "a", state: "concluido", updated_at: "2026-11-29T12:00:00Z" }),
      esforco({ id: "b", state: "executando", updated_at: "2026-11-29T09:00:00Z" }),
      aguardando({ id: "c", updated_at: "2026-11-29T08:00:00Z" }),
      esforco({ id: "d", state: "executando", updated_at: "2026-11-29T11:00:00Z" }),
    ]);
    expect(l.map((e) => e.id)).toEqual(["c", "d", "b", "a"]);
  });

  it("evento troca o esforço pelo id, põe o novo na lista e ignora versão mais velha", () => {
    const ev = (e: Esforco, type: "effort.updated" | "effort.approval" = "effort.updated"): PodiumEvent => ({ type, at: e.updated_at, data: e });
    const base = [esforco({ id: "a", state: "planejando", updated_at: "2026-11-29T10:00:00Z" })];
    const novo = aplicaEventoEsforco(base, ev(esforco({ id: "a", state: "aguardando_aprovacao", updated_at: "2026-11-29T10:05:00Z" }), "effort.approval"));
    expect(novo[0].state).toBe("aguardando_aprovacao");
    expect(aplicaEventoEsforco(novo, ev(esforco({ id: "a", state: "planejando", updated_at: "2026-11-29T10:01:00Z" })))[0].state).toBe("aguardando_aprovacao");
    expect(aplicaEventoEsforco(base, ev(esforco({ id: "b" }))).map((e) => e.id)).toEqual(["b", "a"]);
    const outro: PodiumEvent = { type: "session.status", at: "x", data: { id: "s", status: "idle" } as never };
    expect(aplicaEventoEsforco(base, outro)).toBe(base);
  });

  it("alerta: estourou o previsto ou sessão a 100% = esgotado; sessão a 80% = aviso", () => {
    const s = (alert?: "aviso" | "esgotado") => ({ session_id: "s", title: "t", papel: "executar" as const, status: "running" as never, ended: false, concluded: false, cost_usd: 1, alert });
    expect(alertaDoEsforco(esforco())).toBeNull();
    expect(alertaDoEsforco(esforco({ sessions: [s("aviso")] }))).toBe("aviso");
    expect(alertaDoEsforco(esforco({ sessions: [s("aviso"), s("esgotado")] }))).toBe("esgotado");
    expect(alertaDoEsforco(esforco({ over_budget: true }))).toBe("esgotado");
  });

  it("respostas começam na alternativa recomendada, senão na primeira", () => {
    expect(
      respostasIniciais([
        { text: "q0", options: [{ label: "A" }, { label: "B", recommended: true }] },
        { text: "q1", options: [{ label: "C" }, { label: "D" }] },
      ]),
    ).toEqual({ 0: "B", 1: "C" });
    expect(respostasIniciais(undefined)).toEqual({});
  });

  it("mensagem de erro: versão velha manda reconferir; Crítico pede a confirmação; outro erro mostra a do daemon", () => {
    expect(erroDeDecisao("stale_version", "x")).toMatch(/mudou/);
    expect(erroDeDecisao("critico_nao_confirmado", "x")).toMatch(/Crítico/);
    expect(erroDeDecisao("conflict", "já decidido")).toBe("já decidido");
  });
});
