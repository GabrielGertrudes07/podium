import { describe, expect, it } from "vitest";
import type { PodiumEvent, QueueItem } from "@contrato/types";
import { acompanhando, rotuloAcompanhando, statusExibido } from "./sessions";
import { destinoDaRotacao, ehTroca, moverRascunho, pedidoDaTroca, registrarContinuacao, tipoDeTroca } from "./troca";
import { pedido, sess } from "@/test/fixtures";

const CONTINUAR = 'Mandar "continue" à sessão parada no meio do trabalho: O contexto chegou ao limite e compactar já não adianta; continuar numa sessão nova com este resumo? ESTADO: /p/ESTADO_ATUAL-abcd1234.md';
const TROCAR = "Trocar a orquestradora quando o contexto dela encher: o contexto passou do teto; handover em /p/ESTADO_ATUAL-abcd1234.md";

const troca = (p: Partial<QueueItem> = {}) => pedido({ kind: "automacao", command: CONTINUAR, ...p });
const rotated = (old_id: string, new_id: string): PodiumEvent => ({ type: "session.rotated", at: "2026-11-30T12:00:00Z", data: { old_id, new_id, title: "x", message: "" } });

describe("reconhecer o item de troca (plano 91.11)", () => {
  it("continuar_sessao por limite de contexto e trocar_orquestradora são troca", () => {
    expect(tipoDeTroca(troca())).toBe("continuar_sessao");
    expect(tipoDeTroca(troca({ command: TROCAR }))).toBe("trocar_orquestradora");
  });
  it("'mandar continue' sem falar do limite do contexto, outra automação e aprovação comum NÃO são troca", () => {
    expect(ehTroca(troca({ command: 'Mandar "continue" à sessão parada no meio do trabalho: a sessão parou' }))).toBe(false);
    expect(ehTroca(troca({ command: "Abrir as executoras dos planos aprovados: x" }))).toBe(false);
    expect(ehTroca(pedido({ kind: "aprovacao", command: TROCAR }))).toBe(false);
  });
  it("pedidoDaTroca tira o rótulo do tipo e fica o texto do daemon", () => {
    expect(pedidoDaTroca(troca())).toMatch(/^O contexto chegou ao limite e compactar já não adianta/);
  });
});

describe("destino da rotação (evento session.rotated)", () => {
  it("quem olhava a antiga vai para a nova", () => {
    expect(destinoDaRotacao(rotated("old", "new"), "old")).toBe("new");
  });
  it("quem olhava outra sessão (ou nenhuma) não é arrastado", () => {
    expect(destinoDaRotacao(rotated("old", "new"), "outra")).toBeNull();
    expect(destinoDaRotacao(rotated("old", "new"), null)).toBeNull();
  });
  it("outro evento ou evento sem id novo não navega", () => {
    expect(destinoDaRotacao({ type: "session.status", at: "x", data: { session_id: "old", status: "parada", previous: "ativa" } } as PodiumEvent, "old")).toBeNull();
    expect(destinoDaRotacao(rotated("old", ""), "old")).toBeNull();
  });
});

describe("continuação da sessão (plano 22)", () => {
  it("o evento registra de onde a nova veio, para qualquer sessão, e repetir o evento não muda o mapa", () => {
    const m1 = registrarContinuacao({}, rotated("old", "new"));
    expect(m1).toEqual({ new: { antigaId: "old" } });
    expect(registrarContinuacao(m1, rotated("old", "new"))).toBe(m1);
  });
  it("evento de outro tipo ou sem id não registra", () => {
    const vazio = {};
    expect(registrarContinuacao(vazio, rotated("old", ""))).toBe(vazio);
    expect(registrarContinuacao(vazio, { type: "session.status", at: "x", data: { session_id: "old", status: "parada", previous: "ativa" } } as PodiumEvent)).toBe(vazio);
  });
  it("o texto não enviado da antiga vai para a nova; se a nova já tem texto, ele fica", () => {
    const rasc: Record<string, string> = { old: "rascunho do dono" };
    const ler = (id: string) => rasc[id] ?? "";
    const gravar = (id: string, t: string) => void (rasc[id] = t);
    const apagar = (id: string) => void delete rasc[id];
    moverRascunho(rotated("old", "new"), ler, gravar, apagar);
    expect(rasc).toEqual({ new: "rascunho do dono" });
    const rasc2: Record<string, string> = { old: "a", new: "b" };
    moverRascunho(rotated("old", "new"), (id) => rasc2[id] ?? "", (id, t) => void (rasc2[id] = t), (id) => void delete rasc2[id]);
    expect(rasc2).toEqual({ old: "a", new: "b" });
  });
});

describe("rascunho em envio durante a troca (revisão do PR #160, item 1)", () => {
  const montar = (rasc: Record<string, string>) => ({
    ler: (id: string) => rasc[id] ?? "",
    gravar: (id: string, t: string) => void (rasc[id] = t),
    apagar: (id: string) => void delete rasc[id],
  });
  it("o texto que está sendo enviado à antiga (já entregue à nova) NÃO volta como rascunho da nova", () => {
    const rasc: Record<string, string> = { old: "mensagem já enviada" };
    const { ler, gravar, apagar } = montar(rasc);
    const envio = { texto: "mensagem já enviada" } as { texto: string; rotacionadoPara?: string };
    moverRascunho(rotated("old", "new"), ler, gravar, apagar, (id) => (id === "old" ? envio : null));
    expect(rasc).toEqual({ old: "mensagem já enviada" }); // nada na nova
    expect(envio.rotacionadoPara).toBe("new"); // o Compositor sabe para onde levar o texto se o envio falhar
  });
  it("texto diferente do que está em envio (o dono digitou mais) continua indo para a nova", () => {
    const rasc: Record<string, string> = { old: "enviada e mais um pouco" };
    const { ler, gravar, apagar } = montar(rasc);
    moverRascunho(rotated("old", "new"), ler, gravar, apagar, () => ({ texto: "enviada" }));
    expect(rasc).toEqual({ new: "enviada e mais um pouco" });
  });
});

describe("acompanhando N (plano 07 N)", () => {
  it("orquestradora parada com executoras vivas: 'acompanhando N' e aparece como ativa", () => {
    const s = sess({ orchestrator: true, status: "parada", children_active: 3, alive_children: 3 });
    expect(acompanhando(s)).toBe(3);
    expect(rotuloAcompanhando(3)).toBe("acompanhando 3");
    expect(statusExibido(s)).toBe("ativa");
  });
  it("verde falso: mãe parada cuja única filha viva está parada ou esperando o dono NÃO é ativa nem 'acompanhando'", () => {
    const mae = sess({ orchestrator: true, status: "parada", children_active: 0, children_stopped: 1, alive_children: 1 });
    expect(acompanhando(mae)).toBe(0);
    expect(statusExibido(mae)).toBe("parada");
    const esperandoDono = sess({ orchestrator: true, status: "parada", children_active: 0, children_stopped: 0, alive_children: 1 });
    expect(statusExibido(esperandoDono)).toBe("parada");
    expect(statusExibido({ ...mae, status: "precisa_voce" })).toBe("precisa_voce");
    expect(statusExibido(sess({ orchestrator: true, status: "parada", children_active: 1, children_stopped: 1, alive_children: 2 }))).toBe("ativa");
  });
  it("sem executoras vivas, daemon antigo, sessão ativa ou sessão comum: não acompanha", () => {
    expect(acompanhando(sess({ orchestrator: true, status: "parada", alive_children: 0 }))).toBe(0);
    expect(acompanhando(sess({ orchestrator: true, status: "parada" }))).toBe(0);
    expect(acompanhando(sess({ orchestrator: true, status: "ativa", alive_children: 2 }))).toBe(0);
    expect(acompanhando(sess({ orchestrator: false, status: "parada", alive_children: 2 }))).toBe(0);
    expect(statusExibido(sess({ orchestrator: true, status: "parada", alive_children: 0 }))).toBe("parada");
    expect(rotuloAcompanhando(0)).toBe("");
  });
});
