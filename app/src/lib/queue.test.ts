import { describe, expect, it, vi } from "vitest";
import type { Decision, PodiumEvent, QueueItem } from "@contrato/types";
import { pedido } from "@/test/fixtures";
import { ApiError } from "./api";
import { aplicaEvento, daLista, decidivel, decideLote, ehVirar, emLote, exigeConfirmacaoExtra, FILA_VAZIA, MAX_FECHADOS, motivoTexto, textoResumo } from "./queue";

const ev = (type: "queue.added" | "queue.decided", data: QueueItem): PodiumEvent => ({ type, at: "2026-11-28T12:00:00Z", data });

describe("exigeConfirmacaoExtra (risco alto)", () => {
  const tabela: { nome: string; riscos: ("baixo" | "medio" | "alto")[]; decisao: Decision; quer: boolean }[] = [
    { nome: "só baixo, aprovar", riscos: ["baixo"], decisao: "aprovar", quer: false },
    { nome: "médio, aprovar", riscos: ["medio"], decisao: "aprovar", quer: false },
    { nome: "alto, aprovar", riscos: ["alto"], decisao: "aprovar", quer: true },
    { nome: "um alto no meio do lote, aprovar", riscos: ["baixo", "alto", "medio"], decisao: "aprovar", quer: true },
    { nome: "alto, negar não pede (negar é o lado seguro)", riscos: ["alto"], decisao: "negar", quer: false },
    { nome: "lista vazia", riscos: [], decisao: "aprovar", quer: false },
  ];
  it.each(tabela)("$nome", ({ riscos, decisao, quer }) => {
    expect(exigeConfirmacaoExtra(riscos.map((risk) => pedido({ risk })), decisao)).toBe(quer);
  });
});

describe("aplicaEvento", () => {
  it("queue.added entra na fila e repetido não duplica", () => {
    const a = pedido();
    const s1 = aplicaEvento(FILA_VAZIA, ev("queue.added", a));
    const s2 = aplicaEvento(s1, ev("queue.added", a));
    expect(s2.pendentes).toHaveLength(1);
  });

  it("queue.decided tira da fila; decisão do dono não vai para 'fechados', expiração vai", () => {
    const a = pedido();
    const b = pedido();
    let s = daLista([a, b]);
    s = aplicaEvento(s, ev("queue.decided", { ...a, status: "aprovado", reason: "dono" }));
    expect(s.pendentes.map((i) => i.id)).toEqual([b.id]);
    expect(s.fechados).toEqual([]);
    s = aplicaEvento(s, ev("queue.decided", { ...b, status: "negado", reason: "expirou" }));
    expect(s.pendentes).toEqual([]);
    expect(s.fechados.map((i) => i.reason)).toEqual(["expirou"]);
  });

  it("queue.added atrasado depois da decisão não reabre o item", () => {
    const a = pedido();
    const fechado = { ...a, status: "negado" as const, reason: "terminal" };
    const s = aplicaEvento(aplicaEvento(FILA_VAZIA, ev("queue.decided", fechado)), ev("queue.added", a));
    expect(s.pendentes).toEqual([]);
  });

  it("guarda só os últimos fechados e a fila segue na ordem de chegada", () => {
    let s = FILA_VAZIA;
    for (let i = 0; i < MAX_FECHADOS + 3; i++) s = aplicaEvento(s, ev("queue.decided", { ...pedido(), status: "negado", reason: "expirou" }));
    expect(s.fechados).toHaveLength(MAX_FECHADOS);
    const tarde = pedido({ created_at: "2026-11-28T13:00:00Z" });
    const cedo = pedido({ created_at: "2026-11-28T11:00:00Z" });
    expect(daLista([tarde, cedo]).pendentes.map((i) => i.id)).toEqual([cedo.id, tarde.id]);
  });

  it("eventos de outros tipos são ignorados", () => {
    const s = daLista([pedido()]);
    expect(aplicaEvento(s, { type: "cost.updated", at: "x", data: { session_id: "s", cost_usd: 1, today_usd: 1, context_tokens: 0 } })).toBe(s);
  });
});

describe("decidivel", () => {
  it("pergunta não se decide pelo Podium e item fechado não é decidível", () => {
    expect(decidivel(pedido())).toBe(true);
    expect(decidivel(pedido({ kind: "pergunta" }))).toBe(false);
    expect(decidivel(pedido({ status: "aprovado" }))).toBe(false);
  });
});

describe("decideLote", () => {
  it("um item falhar não desfaz nem trava os outros; 409 é 'já decidido', não falha", async () => {
    const [a, b, c, d] = [pedido(), pedido(), pedido(), pedido()];
    const chamadas: string[] = [];
    const api = {
      decideQueue: vi.fn(async (id: string) => {
        chamadas.push(id);
        if (id === b.id) throw new ApiError(409, "already_decided", "já decidido");
        if (id === c.id) throw new ApiError(0, "network", "Não consegui falar com o daemon.");
        return { ...(id === a.id ? a : d), status: "aprovado" as const, reason: "dono" };
      }),
    };
    const r = await decideLote(api, [a.id, b.id, c.id, d.id], "aprovar");
    expect(chamadas).toEqual([a.id, b.id, c.id, d.id]); // todos tentados, na ordem
    expect({ ok: r.decididos, ja: r.jaDecididos, falhas: r.falhas }).toEqual({ ok: 2, ja: 1, falhas: 1 });
    expect(textoResumo(r, "aprovar")).toBe("2 aprovados · 1 já estava decidido em outro lugar · 1 com falha (continuam na fila)");
  });

  it("resumo no singular e para negar", async () => {
    const a = pedido();
    const r = await decideLote({ decideQueue: async () => ({ ...a, status: "negado" as const }) }, [a.id], "negar");
    expect(textoResumo(r, "negar")).toBe("1 negado");
  });
});

describe("pedido para virar orquestradora (plano 71)", () => {
  it("é decidível, mas fica fora do lote e da seleção", () => {
    const v = pedido({ kind: "virar_orquestradora" });
    expect(ehVirar(v)).toBe(true);
    expect(decidivel(v)).toBe(true);
    expect(emLote(v)).toBe(false);
    expect(emLote(pedido({ kind: "aprovacao" }))).toBe(true);
    expect(emLote(pedido({ kind: "pedido_orquestradora" }))).toBe(true);
    expect(emLote(pedido({ kind: "virar_orquestradora", status: "aprovado" }))).toBe(false);
    expect(ehVirar(pedido({ kind: "aprovacao" }))).toBe(false);
  });

  it("vencido diz que a sessão continua sozinha; os outros motivos não mudam", () => {
    expect(motivoTexto("expirou", "virar_orquestradora")).toContain("continua sozinha");
    expect(motivoTexto("expirou", "aprovacao")).toBe("expirou sem resposta e foi negado");
    expect(motivoTexto("expirou")).toBe("expirou sem resposta e foi negado");
    expect(motivoTexto("dono", "virar_orquestradora")).toBe("decidido por você");
  });
});

describe("decididos recentes (plano 41)", () => {
  it("guarda o item decidido (qualquer motivo), o mais novo primeiro, sem repetir", () => {
    const a = pedido();
    const b = pedido();
    let s = aplicaEvento(aplicaEvento(FILA_VAZIA, ev("queue.added", a)), ev("queue.added", b));
    s = aplicaEvento(s, ev("queue.decided", { ...a, status: "aprovado", reason: "dono" }));
    s = aplicaEvento(s, ev("queue.decided", { ...b, status: "negado", reason: "expirou" }));
    s = aplicaEvento(s, ev("queue.decided", { ...a, status: "aprovado", reason: "dono" }));
    expect(s.decididos?.map((d) => d.id)).toEqual([a.id, b.id]);
  });

  it("queue.added atrasado depois da decisão do dono não reabre o item", () => {
    const a = pedido();
    const s = aplicaEvento(aplicaEvento(FILA_VAZIA, ev("queue.decided", { ...a, status: "aprovado", reason: "dono" })), ev("queue.added", a));
    expect(s.pendentes).toEqual([]);
  });
});
