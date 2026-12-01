import { describe, expect, it } from "vitest";
import type { GitState } from "@contrato/types";
import { sess } from "@/test/fixtures";
import { comWorktree, preservaGit, seloDoPR, selosDeGit } from "./git";

const base: GitState = { branch: "podium/x", ahead: 0, behind: 0, dirty: 0, worktree: null, pr: null, degradado: null };
const checks = { state: "ok" as const, total: 3, failing: 0, pending: 0 };

describe("seloDoPR", () => {
  it("cada estado tem texto próprio (não só cor)", () => {
    expect(seloDoPR({ number: 7, state: "mergeado", url: "u", checks }).texto).toBe("PR #7 · mergeado");
    expect(seloDoPR({ number: 7, state: "fechado", url: "u", checks }).texto).toBe("PR #7 · fechado");
    expect(seloDoPR({ number: 7, state: "aberto", url: "u", checks }).texto).toBe("PR #7 · checks ok");
    expect(seloDoPR({ number: 7, state: "aberto", url: "u", checks: { state: "pendente", total: 3, failing: 0, pending: 2 } }).texto).toBe("PR #7 · checks rodando");
    expect(seloDoPR({ number: 7, state: "aberto", url: "u", checks: { state: "nenhum", total: 0, failing: 0, pending: 0 } }).texto).toBe("PR #7 · sem checks");
  });

  it("falha de check tem tom de erro e singular/plural certos", () => {
    const um = seloDoPR({ number: 1, state: "aberto", url: "u", checks: { state: "falhando", total: 4, failing: 1, pending: 0 } });
    const dois = seloDoPR({ number: 1, state: "aberto", url: "u", checks: { state: "falhando", total: 4, failing: 2, pending: 0 } });
    expect(um.texto).toBe("PR #1 · 1 check falhando");
    expect(dois.texto).toBe("PR #1 · 2 checks falhando");
    expect(um.tom).toBe("erro");
  });
});

describe("selosDeGit", () => {
  it("sem git não há selo", () => {
    expect(selosDeGit(null)).toEqual([]);
    expect(selosDeGit(undefined)).toEqual([]);
  });

  it("no resumo mostra à frente/atrás; na lista (compacto) só o essencial", () => {
    const g: GitState = { ...base, ahead: 2, behind: 1, dirty: 3 };
    expect(selosDeGit(g).map((s) => s.chave)).toEqual(["branch", "sujo", "ahead", "behind"]);
    expect(selosDeGit(g, true).map((s) => s.chave)).toEqual(["branch", "sujo"]);
  });

  it("worktree e degradado aparecem como selos com texto", () => {
    const g: GitState = { ...base, worktree: { path: "/r/.claude/worktrees/x", branch: "podium/x", removable: false, blockers: [] }, degradado: "gh sem resposta" };
    const s = selosDeGit(g);
    expect(s.find((x) => x.chave === "wt")?.texto).toBe("worktree");
    expect(s.find((x) => x.chave === "degradado")?.dica).toBe("gh sem resposta");
  });
});

describe("preservaGit", () => {
  const velho = sess({ git: { ...base, dirty: 5 } });

  it("evento com git null não apaga o git já conhecido (defeito: selo sumia a cada session.updated)", () => {
    const novo = { ...velho, status: "parada" as const, git: null };
    expect(preservaGit(velho, novo).git?.dirty).toBe(5);
  });

  it("git novo substitui o antigo; sem antigo, fica como veio", () => {
    expect(preservaGit(velho, { ...velho, git: { ...base, dirty: 0 } }).git?.dirty).toBe(0);
    const sem = sess({ git: null });
    expect(preservaGit(undefined, sem)).toBe(sem);
  });
});

describe("comWorktree", () => {
  it("só devolve sessões com worktree do Podium", () => {
    const wt = { path: "/p", branch: "podium/a", removable: true, blockers: [] };
    const a = sess({ git: { ...base, worktree: wt } });
    const b = sess({ git: base });
    const c = sess();
    expect(comWorktree([a, b, c])).toEqual([a]);
  });
});
