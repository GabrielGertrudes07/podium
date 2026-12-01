import { describe, expect, it } from "vitest";
import type { ChatAskEvent, ChatQuestion } from "@contrato/types";
import { alternarOpcao, alternarOutro, erroDaDecisao, escreverOutro, montarRespostas, permissoesEscolhidas, previaEmFoco, respondida, textoResolvido, todasRespondidas, type RespostasPergunta } from "./decisao";

const unica: ChatQuestion = { question: "Qual banco?", options: [{ label: "SQLite", preview: "CREATE TABLE x;" }, { label: "Postgres" }] };
const multi: ChatQuestion = { question: "Quais checagens?", multi_select: true, options: [{ label: "lint" }, { label: "tipos" }, { label: "testes" }] };

describe("respostas de pergunta", () => {
  it("pergunta incompleta não habilita o envio: todas precisam de resposta", () => {
    const resp: RespostasPergunta = { 0: alternarOpcao(undefined, unica, "SQLite") };
    expect(todasRespondidas([unica, multi], resp)).toBe(false);
    expect(todasRespondidas([unica, multi], { ...resp, 1: alternarOpcao(undefined, multi, "lint") })).toBe(true);
  });

  it("'Outro' vazio não conta como resposta; com texto, entra como o texto digitado", () => {
    let r = alternarOutro(undefined, unica, true);
    expect(respondida(r)).toBe(false);
    r = escreverOutro(r, unica, "  MariaDB ");
    expect(respondida(r)).toBe(true);
    expect(montarRespostas([unica], { 0: r })).toEqual({ "Qual banco?": "MariaDB" });
  });

  it("rádio troca a escolha e solta o 'Outro'; caixa de seleção junta com ', ' e mantém o 'Outro'", () => {
    let r = alternarOpcao(undefined, unica, "SQLite");
    r = alternarOpcao(r, unica, "Postgres");
    expect(r.escolhidas).toEqual(["Postgres"]);
    r = alternarOutro(r, unica, true);
    expect(r.escolhidas).toEqual([]);

    let m = alternarOpcao(undefined, multi, "lint");
    m = alternarOpcao(m, multi, "testes");
    m = escreverOutro(m, multi, "e2e");
    expect(montarRespostas([multi], { 0: m })).toEqual({ "Quais checagens?": "lint, testes, e2e" });
    m = alternarOpcao(m, multi, "lint"); // desmarcar
    expect(montarRespostas([multi], { 0: m })).toEqual({ "Quais checagens?": "testes, e2e" });
  });

  it("digitar no 'Outro' de uma pergunta de rádio solta a opção marcada (uma resposta só)", () => {
    const r = escreverOutro(alternarOpcao(undefined, unica, "SQLite"), unica, "MariaDB");
    expect(montarRespostas([unica], { 0: r })).toEqual({ "Qual banco?": "MariaDB" });
  });

  it("prévia: mostra a da opção marcada ou a que está com o foco", () => {
    expect(previaEmFoco(unica, undefined, null)).toBe("");
    expect(previaEmFoco(unica, undefined, "SQLite")).toBe("CREATE TABLE x;");
    expect(previaEmFoco(unica, alternarOpcao(undefined, unica, "Postgres"), "Postgres")).toBe("");
  });
});

describe("Permitir sempre", () => {
  const sugestoes = [
    { label: "Nesta sessão", raw: { destination: "session", rules: ["Bash(ls)"] } },
    { label: "Em todos os projetos", raw: { destination: "userSettings", rules: ["Bash(ls)"] } },
  ];
  it("só o destino escolhido vai ao daemon; sem escolha, nada", () => {
    expect(permissoesEscolhidas(sugestoes, 0)).toEqual([sugestoes[0].raw]);
    expect(permissoesEscolhidas(sugestoes, 1)).toEqual([sugestoes[1].raw]);
    expect(permissoesEscolhidas(sugestoes, null)).toEqual([]);
    expect(permissoesEscolhidas(sugestoes, 7)).toEqual([]);
  });
});

describe("cartão decidido e erros", () => {
  const ask = (kind: ChatAskEvent["kind"]): ChatAskEvent => ({ queue_id: "q", kind });
  it("texto por tipo e por quem decidiu", () => {
    expect(textoResolvido(ask("permission"), { queue_id: "q", decision: "aprovar", by: "dono" })).toBe("Permitido por você");
    expect(textoResolvido(ask("permission"), { queue_id: "q", decision: "negar", by: "orquestradora:abc" })).toBe("Negado pela orquestradora");
    expect(textoResolvido(ask("plan"), { queue_id: "q", decision: "aprovar", by: "dono" })).toBe("Plano aprovado por você");
    expect(textoResolvido(ask("question"), { queue_id: "q", decision: "aprovar", by: "terminal" })).toBe("Respondido no terminal");
  });
  it("409 already_decided explica; outro erro usa a mensagem do daemon", () => {
    expect(erroDaDecisao("already_decided", "x")).toMatch(/já foi decidido/);
    expect(erroDaDecisao("boom", "falhou feio")).toBe("falhou feio");
    expect(erroDaDecisao(undefined, undefined)).toMatch(/Tente de novo/);
  });
});
