import { describe, expect, it } from "vitest";
import type { Entrada } from "./estado";
import { derivarProgresso, temConteudo } from "./progresso";

let n = 0;
function tool(name: string, input: unknown): Entrada {
  n++;
  return { tipo: "tool", key: `t-${n}`, seq: n, ts: "", turn: 1, id: `id${n}`, name, input, status: "ok", output: "", truncated: false } as Entrada;
}
const todo = (...t: [string, string][]) => tool("TodoWrite", { todos: t.map(([content, status]) => ({ content, status, activeForm: `Fazendo ${content}` })) });

describe("derivarProgresso", () => {
  it("vazio: sem conteúdo", () => {
    expect(temConteudo(derivarProgresso([]))).toBe(false);
  });
  it("vale o ÚLTIMO TodoWrite, com as três situações (andamento usa a forma ativa)", () => {
    const p = derivarProgresso([todo(["a", "pending"]), todo(["a", "completed"], ["b", "in_progress"], ["c", "pending"])]);
    expect(p.tarefas).toEqual([
      { texto: "a", situacao: "concluida" },
      { texto: "Fazendo b", situacao: "andamento" },
      { texto: "c", situacao: "pendente" },
    ]);
  });
  it("TodoWrite malformado não apaga a lista anterior", () => {
    const p = derivarProgresso([todo(["a", "pending"]), tool("TodoWrite", { todos: "x" })]);
    expect(p.tarefas).toHaveLength(1);
  });
  it("plano 262: só chamadas de conector/skill/arquivo não geram conteúdo de painel", () => {
    const p = derivarProgresso([tool("mcp__podium__esperar", {}), tool("Skill", { skill: "testar" }), tool("Edit", { file_path: "/a/b.ts" })]);
    expect(p).toEqual({ tarefas: [] });
    expect(temConteudo(p)).toBe(false);
  });
});
