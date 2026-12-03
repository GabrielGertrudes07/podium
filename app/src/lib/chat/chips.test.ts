import { describe, expect, it } from "vitest";
import { ehPerguntaSimNao, entradaDosChips, escolherChips, tarefasAbertas, ultimaResposta, type EntradaChips } from "./chips";
import type { Entrada } from "./estado";

const base: EntradaChips = {
  ocupada: false,
  status: "parada",
  stoppedReason: "fim_do_turno",
  tarefasAbertas: 0,
  prVerde: false,
  prMergeado: false,
  ultimaResposta: "Pronto.",
};
const ids = (e: Partial<EntradaChips>) => escolherChips({ ...base, ...e }).map((c) => c.id);

describe("escolherChips (plano 177): regras por motivo de parada", () => {
  const tabela: { nome: string; e: Partial<EntradaChips>; quer: string[] }[] = [
    { nome: "nada a sugerir", e: {}, quer: [] },
    { nome: "tarefas abertas", e: { tarefasAbertas: 2 }, quer: ["continua", "finaliza"] },
    { nome: "PR verde", e: { prVerde: true }, quer: ["mergeia"] },
    { nome: "mergeou e a resposta fala de deploy", e: { prMergeado: true, ultimaResposta: "Mergeado. Falta o deploy em produção." }, quer: ["deploy"] },
    { nome: "mergeou sem falar de deploy: sem chip de deploy", e: { prMergeado: true, ultimaResposta: "Mergeado." }, quer: [] },
    { nome: "URL local na resposta", e: { ultimaResposta: "Subi em http://localhost:5173/painel" }, quer: ["abre"] },
    { nome: "URL de produção não conta como local", e: { ultimaResposta: "Está em https://exemplo.com.br" }, quer: [] },
    { nome: "pergunta sim ou não", e: { ultimaResposta: "Quer que eu faça o merge agora?" }, quer: ["sim", "nao"] },
    { nome: "pergunta de escolha (A ou B) não é sim/não", e: { ultimaResposta: "Quer A ou B?" }, quer: [] },
    { nome: "tarefas abertas + PR verde + URL", e: { tarefasAbertas: 1, prVerde: true, ultimaResposta: "ver em http://127.0.0.1:3000" }, quer: ["continua", "finaliza", "mergeia", "abre"] },
    { nome: "no máximo 4 chips", e: { tarefasAbertas: 1, prVerde: true, prMergeado: true, ultimaResposta: "Veja em http://localhost:3000 e falta o deploy.\nQuer que eu continue?" }, quer: ["sim", "nao", "continua", "finaliza"] },
    { nome: "agente rodando: sem chips", e: { ocupada: true, tarefasAbertas: 3 }, quer: [] },
    { nome: "sessão ativa: sem chips", e: { status: "ativa", prVerde: true }, quer: [] },
    { nome: "parada por limite da conta: sem chips", e: { stoppedReason: "limite_conta", prVerde: true }, quer: [] },
    { nome: "parada sem motivo conhecido (daemon antigo) vale como fim de turno", e: { stoppedReason: undefined, prVerde: true }, quer: ["mergeia"] },
    { nome: "encerrada: sem chips", e: { status: "encerrada", prVerde: true }, quer: [] },
  ];
  for (const c of tabela) {
    it(c.nome, () => expect(ids(c.e)).toEqual(c.quer));
  }

  it("o texto do chip é a frase enviada", () => {
    expect(escolherChips({ ...base, tarefasAbertas: 1, prVerde: true }).map((c) => c.texto)).toEqual(["Continua", "Finaliza as pendências", "Mergeia"]);
  });
});

describe("ehPerguntaSimNao", () => {
  const sim = ["Posso mergear?", "Quer que eu continue?", "Você quer que eu rode os testes?", "Rodo o preflight (s/n)", "Prefere assim, sim ou não", "**Quer que eu abra o PR?**", "Tudo certo.\n\nQuer que eu faça o deploy?"];
  const nao = ["Pronto.", "Prefere A ou B?", "Qual arquivo?", "Pergunta no meio? mas termina afirmando.", "Quer que eu faça isso. Termino aqui."];
  for (const t of sim) it(`sim/não: "${t}"`, () => expect(ehPerguntaSimNao(t)).toBe(true));
  for (const t of nao) it(`não é sim/não: "${t}"`, () => expect(ehPerguntaSimNao(t)).toBe(false));
});

const txt = (texto: string, i = 0): Entrada => ({ tipo: "texto", key: `t${i}`, seq: i, ts: "", turn: 1, texto, streaming: false });
const todo = (todos: unknown, i = 0): Entrada => ({ tipo: "tool", key: `w${i}`, seq: i, ts: "", turn: 1, id: `w${i}`, name: "TodoWrite", input: { todos }, status: "ok", output: "", truncated: false }) as Entrada;
const user = (texto: string, i = 0): Entrada => ({ tipo: "usuario", key: `u${i}`, seq: i, ts: "", texto, imagens: [], arquivos: [] });

describe("leitura do chat", () => {
  it("tarefasAbertas usa a ÚLTIMA lista do TodoWrite", () => {
    const e = [todo([{ status: "pending" }, { status: "pending" }], 1), todo([{ status: "completed" }, { status: "in_progress" }, { status: "pending" }], 2)];
    expect(tarefasAbertas(e)).toBe(2);
    expect(tarefasAbertas([todo([{ status: "completed" }])])).toBe(0);
    expect(tarefasAbertas([txt("oi")])).toBe(0);
    expect(tarefasAbertas([todo("lixo")])).toBe(0);
  });
  it("ultimaResposta junta o texto do turno atual e para na mensagem do dono", () => {
    expect(ultimaResposta([user("a", 1), txt("velha", 2), user("b", 3), txt("nova 1", 4), txt("nova 2", 5)])).toBe("nova 1\n\nnova 2");
    expect(ultimaResposta([txt("x", 1), user("b", 2)])).toBe("");
  });
  it("entradaDosChips lê PR verde e mergeado do estado de git", () => {
    const pr = (state: string, checks: string) => ({ number: 1, state, url: "u", checks: { state: checks, total: 1, failing: 0, pending: 0 } });
    const mk = (git: unknown) => entradaDosChips({ session: { status: "parada", stopped_reason: "fim_do_turno", git } as never, entradas: [], rodando: false, fila: 0, bloqueado: false });
    expect(mk({ pr: pr("aberto", "ok") })).toMatchObject({ prVerde: true, prMergeado: false });
    expect(mk({ pr: pr("aberto", "falhando") })).toMatchObject({ prVerde: false });
    expect(mk({ pr: pr("mergeado", "ok") })).toMatchObject({ prVerde: false, prMergeado: true });
    expect(mk(null)).toMatchObject({ prVerde: false, prMergeado: false });
  });
});
