// Painel lateral do chat (plano 168): deriva, das entradas que o app já tem, o último TodoWrite (Progresso) (Progresso). Função pura, sem chamada ao daemon; nada aqui confia no formato do input.
import type { Entrada } from "./estado";

export type SituacaoTarefa = "pendente" | "andamento" | "concluida";
export interface Tarefa {
  texto: string;
  situacao: SituacaoTarefa;
}
export interface Progresso {
  tarefas: Tarefa[];
}

function obj(v: unknown): Record<string, unknown> {
  return v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : {};
}
function str(v: unknown): string {
  return typeof v === "string" ? v : "";
}

export function tarefasDoTodo(input: unknown): Tarefa[] {
  const todos = obj(input).todos;
  if (!Array.isArray(todos)) return [];
  const saida: Tarefa[] = [];
  for (const t of todos) {
    const o = obj(t);
    const status = str(o.status);
    const situacao: SituacaoTarefa = status === "completed" ? "concluida" : status === "in_progress" ? "andamento" : "pendente";
    const texto = (situacao === "andamento" ? str(o.activeForm) || str(o.content) : str(o.content) || str(o.activeForm)).trim();
    if (texto) saida.push({ texto, situacao });
  }
  return saida;
}

export function derivarProgresso(entradas: Entrada[]): Progresso {
  let tarefas: Tarefa[] = [];
  for (const e of entradas) {
    if (e.tipo !== "tool") continue;
    if (e.name === "TodoWrite") {
      const t = tarefasDoTodo(e.input);
      if (t.length > 0) tarefas = t;
    }
  }
  return { tarefas };
}

export function temConteudo(p: Progresso): boolean {
  return p.tarefas.length > 0;
}
