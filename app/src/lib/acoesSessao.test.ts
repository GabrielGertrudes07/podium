// Plano 38: regras de abrir PR, abrir no editor e mover de conta. Expectativas escritas à mão.
import { afterEach, describe, expect, it } from "vitest";
import type { GitState, Session } from "@contrato/types";
import { conta, sess } from "@/test/fixtures";
import {
  acompanharMover,
  conferirMoverAposReconexao,
  destinosDeConta,
  EDITOR_PADRAO,
  lerEditor,
  modoDeMover,
  motivoDoDestino,
  motivoNaoMover,
  motivoSemPR,
  pastaParaEditor,
  rotuloMovendo,
  salvarEditor,
  textoFalhaAoMover,
  urlDePR,
} from "./acoesSessao";

const git = (over: Partial<GitState> = {}): GitState => ({ branch: "x", dirty: 0, ahead: 0, behind: 0, worktree: null, pr: null, degradado: null, ...over }) as GitState;
const pr = (url: string) => ({ number: 38, state: "aberto" as const, url, checks: { state: "ok" as const, total: 1, failing: 0, pending: 0 } });

describe("urlDePR e motivoSemPR", () => {
  it("aceita só PR do github.com", () => {
    expect(urlDePR("https://github.com/o/r/pull/38")).toBe("https://github.com/o/r/pull/38");
    expect(urlDePR("https://github.com/o/r/pull/38/")).toBe("https://github.com/o/r/pull/38");
  });
  it.each(["", "http://github.com/o/r/pull/1", "https://github.com.evil.com/o/r/pull/1", "https://evil.com/o/r/pull/1", "https://github.com/o/r/issues/1", "javascript:alert(1)", "https://u:p@github.com/o/r/pull/1"])(
    "recusa %s",
    (u) => expect(urlDePR(u)).toBe(""),
  );
  it("recusa vazio e nulo", () => {
    expect(urlDePR(null)).toBe("");
    expect(urlDePR(undefined)).toBe("");
  });
  it("sem PR: diz que a sessão não tem PR aberto", () => {
    expect(motivoSemPR({ title: "Plano 38", git: null })).toBe("“Plano 38” não tem PR aberto.");
    expect(motivoSemPR({ title: "Plano 38", git: git() })).toBe("“Plano 38” não tem PR aberto.");
  });
  it("PR com URL de outro site: não abre e explica", () => {
    expect(motivoSemPR({ title: "t", git: git({ pr: pr("https://evil.com/o/r/pull/38") }) })).toBe("O PR #38 tem um endereço que não é de github.com; não abri.");
  });
  it("PR bom: sem motivo", () => {
    expect(motivoSemPR({ title: "t", git: git({ pr: pr("https://github.com/o/r/pull/38") }) })).toBe("");
  });
});

describe("pastaParaEditor", () => {
  it("prefere o worktree da sessão", () => {
    const g = git({ worktree: { path: "/wt/a", branch: "b", removable: true, blockers: [] } });
    expect(pastaParaEditor({ folder: "/repo", git: g })).toBe("/wt/a");
  });
  it("sem worktree, a pasta da sessão", () => {
    expect(pastaParaEditor({ folder: "/repo", git: git() })).toBe("/repo");
    expect(pastaParaEditor({ folder: "/repo", git: null })).toBe("/repo");
  });
});

describe("editor escolhido", () => {
  afterEach(() => localStorage.clear());
  it("padrão é o code; guarda a escolha; valor estranho volta ao padrão", () => {
    expect(lerEditor()).toBe(EDITOR_PADRAO);
    expect(EDITOR_PADRAO).toBe("code");
    salvarEditor("zed");
    expect(lerEditor()).toBe("zed");
    localStorage.setItem("podium.editor", "rm -rf");
    expect(lerEditor()).toBe("code");
  });
});

describe("motivoNaoMover", () => {
  it("encerrada pode (retoma)", () => expect(motivoNaoMover({ title: "A", status: "encerrada" })).toBe(""));
  it("ativa pode (plano 52: o daemon interrompe, troca e retoma)", () => expect(motivoNaoMover({ title: "A", status: "ativa" })).toBe(""));
  it("já em mudança de conta: recusa (o daemon tem uma operação só)", () => expect(motivoNaoMover({ title: "A", status: "parada", moving_to: "trabalho" })).toBe("“A” já está sendo movida para a conta trabalho. Espere terminar."));
  it("esperando o dono é recusada", () => expect(motivoNaoMover({ title: "A", status: "precisa_voce" })).toBe("“A” espera uma resposta sua. Responda antes de mover de conta."));
  it("parada sem executoras pode", () => expect(motivoNaoMover({ title: "A", status: "parada" })).toBe(""));
  it("com executoras vivas pode (plano 57): quem move decide pelo modo, nunca por recusa", () => {
    expect(motivoNaoMover({ title: "A", status: "parada" })).toBe("");
    expect(motivoNaoMover({ title: "A", status: "ativa" })).toBe("");
  });
});

describe("destinosDeConta e motivoDoDestino", () => {
  const a = conta({ id: "principal" });
  const b = conta({ id: "trabalho" });
  const o = conta({ id: "openai-1", provider: "openai" });
  it("marca a conta atual e a de outro provedor, com motivo", () => {
    const d = destinosDeConta({ account: "principal", agent: "claude" }, [a, b, o]);
    expect(d.map((x) => [x.conta.id, x.motivo])).toEqual([
      ["principal", "É a conta atual da sessão."],
      ["trabalho", ""],
      ["openai-1", "Claude Code usa conta Anthropic; esta é OpenAI."],
    ]);
  });
  it("conta igual é recusada na conferência final", () => {
    expect(motivoDoDestino({ account: "principal", agent: "claude" }, a)).toBe("É a conta atual da sessão: escolha outra.");
  });
  it("outro provedor é recusado na conferência final", () => {
    expect(motivoDoDestino({ account: "principal", agent: "claude" }, o)).toBe("Claude Code usa conta Anthropic; esta é OpenAI.");
  });
  it("sem destino pede para escolher; destino bom passa", () => {
    expect(motivoDoDestino({ account: "principal", agent: "claude" }, undefined)).toBe("Escolha a conta de destino.");
    expect(motivoDoDestino({ account: "principal", agent: "claude" }, b)).toBe("");
  });
});

describe("modoDeMover e textoFalhaAoMover", () => {
  it("encerrada retoma; parada encerra e retoma; trabalhando interrompe e move pelo daemon", () => {
    expect(modoDeMover(sess({ status: "encerrada" }))).toBe("retomar");
    expect(modoDeMover(sess({ status: "parada" }))).toBe("encerrar-e-retomar");
    expect(modoDeMover(sess({ status: "ativa" }))).toBe("interromper-e-mover");
    // plano 57: com executoras vivas a tela não encerra (seria recusado): o daemon move e as filhas seguem vivas
    expect(modoDeMover(sess({ status: "parada" }), 2)).toBe("mover");
    expect(modoDeMover(sess({ status: "ativa" }), 2)).toBe("interromper-e-mover");
    expect(modoDeMover(sess({ status: "encerrada" }), 2)).toBe("retomar");
  });
  it("plano 64: executora parada (tem mãe) vai pelo daemon: ele esconde o encerramento do meio da troca e a mãe não vê 'filha encerrada'", () => {
    expect(modoDeMover(sess({ status: "parada", parent_id: "mae-1" }))).toBe("mover");
    expect(modoDeMover(sess({ status: "ativa", parent_id: "mae-1" }))).toBe("interromper-e-mover");
    expect(modoDeMover(sess({ status: "encerrada", parent_id: "mae-1" }))).toBe("retomar");
    expect(modoDeMover(sess({ status: "parada", parent_id: null }))).toBe("encerrar-e-retomar");
  });
  it("rotuloMovendo: só enquanto há mudança em curso, com a conta curta", () => {
    expect(rotuloMovendo(sess({}))).toBe("");
    expect(rotuloMovendo(sess({ moving_to: "trabalho@example.com" }))).toBe("movendo para trabalho…");
  });
  const AT = "2026-11-29T12:00:00Z";
  const upd = (s: Session) => ({ type: "session.updated" as const, at: AT, data: s });
  it("acompanharMover: guarda o destino, avisa quando a conta bate e some do mapa", () => {
    const a = sess({ id: "s1", title: "A", account: "principal", moving_to: "trabalho" });
    const r1 = acompanharMover({}, upd(a));
    expect(r1).toEqual({ visto: { s1: "trabalho" }, aviso: "" });
    expect(acompanharMover(r1.visto, upd(a))).toEqual({ visto: { s1: "trabalho" }, aviso: "" }); // repetido: nada novo
    const r2 = acompanharMover(r1.visto, upd({ ...a, account: "trabalho", moving_to: undefined, status: "ativa" }));
    expect(r2).toEqual({ visto: {}, aviso: "“A” voltou na conta trabalho." });
    expect(acompanharMover({}, upd({ ...a, moving_to: undefined })).aviso).toBe(""); // sem mover em curso: calado
  });
  it("acompanharMover: moving_to some sem a conta mudar (falha) não avisa sucesso; move_failed traz o erro do daemon", () => {
    const a = sess({ id: "s1", title: "A", account: "principal" });
    expect(acompanharMover({ s1: "trabalho" }, upd(a))).toEqual({ visto: {}, aviso: "" });
    const falha = acompanharMover({ s1: "trabalho" }, { type: "session.move_failed", at: AT, data: { session_id: "s1", account: "trabalho", error: "Não parou em 60 s.", ended: false } });
    expect(falha).toEqual({ visto: {}, aviso: "Não parou em 60 s." });
  });
  it("falha só na retomada: diz que encerrou e onde está", () => {
    expect(textoFalhaAoMover({ titulo: "A", destino: "trabalho@example.com", encerrouSemRetomar: true, erro: "Sem cota.", cota: true })).toBe(
      "Encerrei “A”, mas não consegui retomar na conta trabalho. Sem cota. A conta está sem cota agora; tente de novo quando renovar. Ela está no Histórico: retome de lá.",
    );
  });
  it("falha antes de encerrar: nada mudou", () => {
    expect(textoFalhaAoMover({ titulo: "A", destino: "trabalho", encerrouSemRetomar: false, erro: "Fora do ar.", cota: false })).toBe("Não consegui mover “A” para a conta trabalho. Fora do ar.");
  });
});

describe("conferirMoverAposReconexao (nit do plano 52: move_failed perdido na queda do SSE)", () => {
  const a = sess({ id: "s1", title: "A", account: "principal", status: "ativa" });
  it("terminou na conta de destino: avisa o sucesso e para de acompanhar", () => {
    expect(conferirMoverAposReconexao({ s1: "trabalho" }, [{ ...a, account: "trabalho" }])).toEqual({ visto: {}, aviso: "“A” voltou na conta trabalho." });
  });
  it("ainda movendo: segue acompanhando, sem aviso", () => {
    expect(conferirMoverAposReconexao({ s1: "trabalho" }, [{ ...a, moving_to: "trabalho" }])).toEqual({ visto: { s1: "trabalho" }, aviso: "" });
  });
  it("sem moving_to e na conta de origem (falha perdida): avisa que não sabe, em vez de calar", () => {
    const r = conferirMoverAposReconexao({ s1: "trabalho" }, [a]);
    expect(r.visto).toEqual({});
    expect(r.aviso).toContain("não sei se deu certo");
    expect(r.aviso).toContain("conta principal");
  });
  it("encerrada sem retomar: manda para o Histórico; sessão que sumiu e nada em curso: calado", () => {
    expect(conferirMoverAposReconexao({ s1: "trabalho" }, [{ ...a, status: "encerrada" }]).aviso).toContain("veja o Histórico");
    expect(conferirMoverAposReconexao({ s1: "trabalho" }, [])).toEqual({ visto: {}, aviso: "" });
    expect(conferirMoverAposReconexao({}, [a])).toEqual({ visto: {}, aviso: "" });
  });
});
