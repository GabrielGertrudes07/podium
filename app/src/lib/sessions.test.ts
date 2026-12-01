import { describe, expect, it } from "vitest";
import type { PodiumEvent } from "@contrato/types";
import { sess } from "@/test/fixtures";
import { formatUsd } from "./format";
import { applyEvent, custoTotal, dicaSegundoPlano, esperandoSegundoPlano, filhasParadas, groupRoots, indexSessions, motivoEncerrada, motivoParada, rotuloFilhasParadas, statusExibido, tempoParado } from "./sessions";

describe("applyEvent", () => {
  const a = sess({ status: "ativa", cost_usd: 1 });
  const base = indexSessions([a]);

  it("session.status troca o status e atualiza updated_at", () => {
    const ev: PodiumEvent = { type: "session.status", at: "2026-11-28T12:00:00Z", data: { session_id: a.id, status: "precisa_voce", previous: "ativa" } };
    const r = applyEvent(base, ev);
    expect(r[a.id].status).toBe("precisa_voce");
    expect(r[a.id].updated_at).toBe("2026-11-28T12:00:00Z");
    expect(base[a.id].status).toBe("ativa"); // imutável
  });

  it("session.created adiciona e cost.updated troca o custo", () => {
    const b = sess();
    let r = applyEvent(base, { type: "session.created", at: "x", data: b });
    expect(Object.keys(r)).toHaveLength(2);
    r = applyEvent(r, { type: "cost.updated", at: "x", data: { session_id: a.id, cost_usd: 2.5, today_usd: 9, context_tokens: 128000 } });
    expect(r[a.id].cost_usd).toBe(2.5);
    expect(r[a.id].context_tokens).toBe(128000); // medidor de contexto atualiza pelo evento
  });

  it("cost.updated de daemon antigo (sem context_tokens) não zera o contexto", () => {
    const x = sess({ context_tokens: 70000 });
    const r = applyEvent({ [x.id]: x }, { type: "cost.updated", at: "x", data: { session_id: x.id, cost_usd: 1, today_usd: 2 } } as unknown as PodiumEvent);
    expect(r[x.id].context_tokens).toBe(70000);
  });

  it("session.updated com git null mantém o git conhecido (o daemon não lê git a cada evento)", () => {
    const git = { branch: "podium/x", ahead: 0, behind: 0, dirty: 4, worktree: null, pr: null, degradado: null };
    const x = sess({ git });
    const r = applyEvent({ [x.id]: x }, { type: "session.updated", at: "x", data: { ...x, title: "novo", git: null } });
    expect(r[x.id].title).toBe("novo");
    expect(r[x.id].git?.dirty).toBe(4);
  });

  it("evento de sessão desconhecida ou tipo desconhecido não quebra nem muda o estado", () => {
    const ev = { type: "session.status", at: "x", data: { session_id: "nao-existe", status: "parada", previous: "ativa" } } as PodiumEvent;
    expect(applyEvent(base, ev)).toBe(base);
    expect(applyEvent(base, { type: "tipo.novo", at: "x", data: {} } as unknown as PodiumEvent)).toBe(base);
  });
});

describe("groupRoots", () => {
  const w = sess({ area: "trabalho", orchestrator: true, title: "Revisão pós-Core" });
  const p = sess({ area: "pessoal", title: "Podium" });
  const kid = sess({ parent_id: w.id, cost_usd: 0.84, title: "04a" });
  const dead = sess({ status: "encerrada", area: "trabalho" });
  const map = indexSessions([w, p, kid, dead]);

  it("lista única (sem separar por área), só raízes vivas, mais recente primeiro", () => {
    const g = groupRoots(map);
    expect(g).toHaveLength(1);
    expect(g[0].sessions.map((s) => s.id).sort()).toEqual([w.id, p.id].sort());
  });
  it("sem raiz viva não há grupo; a conta filtra", () => {
    expect(groupRoots(indexSessions([dead]))).toEqual([]);
    expect(groupRoots(map, "nenhuma")).toEqual([]);
  });
});

describe("statusExibido e custoTotal (plano 16)", () => {
  it("orquestradora parada com filha viva é exibida ativa; as demais ficam como estão", () => {
    const o = sess({ orchestrator: true, status: "parada", children_active: 1 });
    expect(statusExibido(o)).toBe("ativa");
    expect(statusExibido({ ...o, children_active: 0 })).toBe("parada");
    expect(statusExibido({ ...o, status: "precisa_voce" })).toBe("precisa_voce");
    expect(statusExibido({ ...o, orchestrator: false })).toBe("parada");
    expect(statusExibido({ ...o, status: "encerrada" })).toBe("encerrada");
  });
  it("custoTotal usa o valor do daemon; sem ele, o custo próprio (daemon antigo)", () => {
    expect(custoTotal(sess({ cost_usd: 0.446, cost_total_usd: 1.143 }))).toBeCloseTo(1.143);
    expect(custoTotal(sess({ cost_usd: 0.446 }))).toBeCloseTo(0.446);
  });
  it("session.updated troca children_active e cost_total_usd da mãe (sem polling)", () => {
    const o = sess({ orchestrator: true, status: "parada", children_active: 0, cost_total_usd: 0.446 });
    const ev: PodiumEvent = { type: "session.updated", at: "2026-11-28T12:00:00Z", data: { ...o, children_active: 2, cost_total_usd: 1.143 } };
    const next = applyEvent(indexSessions([o]), ev);
    expect(statusExibido(next[o.id])).toBe("ativa");
    expect(custoTotal(next[o.id])).toBeCloseTo(1.143);
  });
});

describe("formatUsd", () => {
  it("usa US$ e vírgula", () => {
    expect(formatUsd(0.8)).toBe("US$ 0,80");
    expect(formatUsd(12.345)).toBe("US$ 12,35");
  });
});

describe("motivo da parada (plano 18)", () => {
  it("session.status leva o motivo e o limpa quando volta a trabalhar", () => {
    const a = sess({ status: "ativa" });
    let r = applyEvent({ [a.id]: a }, { type: "session.status", at: "x", data: { session_id: a.id, status: "parada", previous: "ativa", stopped_reason: "daemon_reiniciou" } });
    expect(motivoParada(r[a.id])).toBe("daemon reiniciou");
    r = applyEvent(r, { type: "session.status", at: "y", data: { session_id: a.id, status: "ativa", previous: "parada" } });
    expect(motivoParada(r[a.id])).toBe("");
  });

  it("só mostra motivo para sessão parada e conhecido; daemon antigo (sem o campo) não mostra nada", () => {
    expect(motivoParada(sess({ status: "ativa", stopped_reason: "fim_do_turno" }))).toBe("");
    expect(motivoParada(sess({ status: "parada" }))).toBe("");
    expect(motivoParada(sess({ status: "parada", stopped_reason: "fim_do_turno" }))).toBe("fim do turno");
  });

  it("plano 29: motivoEncerrada só fala de 'concluido' em sessão encerrada", () => {
    expect(motivoEncerrada(sess({ status: "encerrada", stopped_reason: "concluido" }))).toBe("concluída: encerrou sozinha");
    expect(motivoEncerrada(sess({ status: "encerrada", stopped_reason: "" }))).toBe("");
    expect(motivoEncerrada(sess({ status: "parada", stopped_reason: "concluido" }))).toBe("");
  });
});

describe("plano 21: aviso de filha parada", () => {
  it("filhasParadas só conta para orquestradora e trata daemon antigo (sem o campo) como zero", () => {
    expect(filhasParadas(sess({ orchestrator: true, children_stopped: 2 }))).toBe(2);
    expect(filhasParadas(sess({ orchestrator: true }))).toBe(0);
    expect(filhasParadas(sess({ orchestrator: false, children_stopped: 3 }))).toBe(0);
  });

  it("rotuloFilhasParadas escreve singular e plural, e some com zero", () => {
    expect(rotuloFilhasParadas(0)).toBe("");
    expect(rotuloFilhasParadas(1)).toBe("1 filha parada");
    expect(rotuloFilhasParadas(3)).toBe("3 filhas paradas");
  });

  it("tempoParado conta a partir de stopped_at; vazio se não está parada ou o daemon não informa", () => {
    const agora = new Date("2026-11-28T12:30:00Z");
    expect(tempoParado(sess({ status: "parada", stopped_at: "2026-11-28T12:29:40Z" }), agora)).toBe("agora há pouco");
    expect(tempoParado(sess({ status: "parada", stopped_at: "2026-11-28T12:18:00Z" }), agora)).toBe("há 12 min");
    expect(tempoParado(sess({ status: "parada", stopped_at: "2026-11-28T10:00:00Z" }), agora)).toBe("há 2 h 30 min");
    expect(tempoParado(sess({ status: "parada", stopped_at: "2026-11-27T12:00:00Z" }), agora)).toBe("há 1 d 0 h");
    expect(tempoParado(sess({ status: "parada" }), agora)).toBe("");
    expect(tempoParado(sess({ status: "ativa", stopped_at: "2026-11-28T12:18:00Z" }), agora)).toBe("");
  });

  it("session.status marca stopped_at ao parar e limpa ao voltar a trabalhar", () => {
    const a = sess({ status: "ativa" });
    let r = applyEvent({ [a.id]: a }, { type: "session.status", at: "2026-11-28T12:00:00Z", data: { session_id: a.id, status: "parada", previous: "ativa" } });
    expect(r[a.id].stopped_at).toBe("2026-11-28T12:00:00Z");
    r = applyEvent(r, { type: "session.status", at: "2026-11-28T12:05:00Z", data: { session_id: a.id, status: "parada", previous: "parada" } });
    expect(r[a.id].stopped_at).toBe("2026-11-28T12:00:00Z"); // já parada: mantém o instante da parada
    r = applyEvent(r, { type: "session.status", at: "2026-11-28T12:10:00Z", data: { session_id: a.id, status: "ativa", previous: "parada" } });
    expect(r[a.id].stopped_at).toBe("");
  });
});

describe("plano 62: esperando segundo plano", () => {
  const agora = new Date("2026-11-28T12:30:00Z");
  const fundo = (extra = {}) => sess({ status: "parada", stopped_reason: "background", stopped_detail: "preflight", stopped_at: "2026-11-28T12:18:00Z", ...extra });

  it("DEFEITO: parada por background aparece como ativa (trabalho), não como parada; parada de verdade segue parada", () => {
    expect(esperandoSegundoPlano(fundo())).toBe(true);
    expect(statusExibido(fundo())).toBe("ativa");
    expect(statusExibido(sess({ status: "parada", stopped_reason: "fim_do_turno" }))).toBe("parada");
    expect(esperandoSegundoPlano(sess({ status: "ativa", stopped_reason: "background" }))).toBe(false);
  });

  it("dica diz o que espera e há quanto tempo; sem rótulo cai no texto genérico; fora do estado é vazia", () => {
    expect(dicaSegundoPlano(fundo(), agora)).toBe("esperando: preflight · há 12 min");
    expect(dicaSegundoPlano(fundo({ stopped_detail: "" }), agora)).toBe("esperando uma tarefa de segundo plano · há 12 min");
    expect(dicaSegundoPlano(sess({ status: "parada", stopped_reason: "fim_do_turno" }), agora)).toBe("");
  });

  it("DEFEITO: o fim da espera (background → fim_do_turno) reinicia o relógio da parada; background → background mantém", () => {
    const a = fundo();
    let r = applyEvent({ [a.id]: a }, { type: "session.status", at: "2026-11-28T12:25:00Z", data: { session_id: a.id, status: "parada", previous: "parada", stopped_reason: "background", stopped_detail: "preflight +1" } });
    expect(r[a.id].stopped_at).toBe("2026-11-28T12:18:00Z");
    expect(r[a.id].stopped_detail).toBe("preflight +1");
    r = applyEvent(r, { type: "session.status", at: "2026-11-28T12:29:00Z", data: { session_id: a.id, status: "parada", previous: "parada", stopped_reason: "fim_do_turno" } });
    expect(r[a.id].stopped_at).toBe("2026-11-28T12:29:00Z");
    expect(r[a.id].stopped_reason).toBe("fim_do_turno");
    expect(r[a.id].stopped_detail).toBe("");
  });

  it("ativa → parada(background) guarda o rótulo e o instante", () => {
    const a = sess({ status: "ativa" });
    const r = applyEvent({ [a.id]: a }, { type: "session.status", at: "2026-11-28T12:00:00Z", data: { session_id: a.id, status: "parada", previous: "ativa", stopped_reason: "background", stopped_detail: "preflight" } });
    expect(r[a.id]).toMatchObject({ status: "parada", stopped_reason: "background", stopped_detail: "preflight", stopped_at: "2026-11-28T12:00:00Z" });
  });
});
