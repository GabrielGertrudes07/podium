import { describe, expect, it } from "vitest";
import { execucao, funcionario } from "@/test/funcionarioFixtures";
import { aplicarFiltro, contarFiltros, estadoVivo, precisaDeMim } from "./estado";

const AGORA = new Date("2026-12-02T12:00:00Z");
const ativo = funcionario({ id: "a", nome: "Ativo" });
const atrasado = funcionario({ id: "b", nome: "Atrasado", proxima_execucao: "2026-12-02T10:00:00Z" });
const pausadoAuto = funcionario({ id: "c", nome: "Pausado auto", estado: "pausado", motivo_pausa: "3 falhas seguidas" });
const pausadoDono = funcionario({ id: "d", nome: "Pausado dono", estado: "pausado" });
const rascunho = funcionario({ id: "e", nome: "Rascunho", estado: "rascunho", proxima_execucao: undefined });
const rodando = funcionario({ id: "f", nome: "Rodando" });
const falhou = funcionario({ id: "g", nome: "Falhou", falhas_seguidas: 2 });
const alerta = funcionario({ id: "h", nome: "Alerta" });
const todos = [ativo, atrasado, pausadoAuto, pausadoDono, rascunho, rodando, falhou, alerta];
const ultimas = {
  a: execucao({ funcionario_id: "a", estado: "entregue" }),
  f: execucao({ funcionario_id: "f", estado: "rodando", iniciou_em: "2026-12-02T11:58:00Z" }),
  g: execucao({ funcionario_id: "g", estado: "falhou_definitiva", motivo: "script saiu com código 1" }),
  h: execucao({ funcionario_id: "h", estado: "entregue", alertas: "custo 3× a média" }),
};
const ids = (l: { id: string }[]) => l.map((x) => x.id);

describe("estadoVivo: sempre ponto + texto, nunca só cor", () => {
  it("rodando traz o texto e a hora de início em São Paulo", () => {
    const e = estadoVivo(rodando, ultimas.f, AGORA);
    expect(e).toMatchObject({ chave: "rodando", rotulo: "rodando", tom: "run" });
    expect(e.detalhe).toBe("desde 08:58");
  });
  it("falhou mostra o motivo e as falhas seguidas", () => {
    const e = estadoVivo(falhou, ultimas.g, AGORA);
    expect(e).toMatchObject({ chave: "falhou", rotulo: "falhou", tom: "err" });
    expect(e.detalhe).toBe("2 seguidas");
    expect(e.linha).toBe("script saiu com código 1");
  });
  it("entregue com alerta vira atenção e leva o texto do alerta", () => {
    const e = estadoVivo(alerta, ultimas.h, AGORA);
    expect(e).toMatchObject({ chave: "alerta", rotulo: "entregue com alerta", tom: "wait", linha: "custo 3× a média" });
  });
  it("atrasado vence a última execução; rascunho e pausado têm texto próprio", () => {
    expect(estadoVivo(atrasado, ultimas.a, AGORA)).toMatchObject({ chave: "atrasado", rotulo: "atrasado", tom: "wait" });
    expect(estadoVivo(rascunho, null, AGORA)).toMatchObject({ chave: "rascunho", rotulo: "rascunho", tom: "idle" });
    expect(estadoVivo(pausadoAuto, null, AGORA)).toMatchObject({ chave: "pausado", rotulo: "pausado", linha: "3 falhas seguidas" });
  });
  it("sem execução ainda: 'ainda não rodou', sem inventar estado", () => {
    expect(estadoVivo(ativo, null, AGORA)).toMatchObject({ chave: "nunca", rotulo: "ainda não rodou", tom: "idle" });
  });
});

describe("filtros do painel", () => {
  it("todos: tudo que não está aposentado", () => {
    expect(ids(aplicarFiltro(todos, ultimas, "todos", AGORA))).toEqual(["a", "b", "c", "d", "e", "f", "g", "h"]);
  });
  it("precisam de mim: atrasado, falhou, entregue com alerta e pausa automática (não a pausa do dono)", () => {
    expect(ids(aplicarFiltro(todos, ultimas, "precisam", AGORA))).toEqual(["b", "c", "g", "h"]);
    expect(precisaDeMim(pausadoDono, null, AGORA)).toBe(false);
  });
  it("rodando: só quem tem execução em andamento", () => {
    expect(ids(aplicarFiltro(todos, ultimas, "rodando", AGORA))).toEqual(["f"]);
  });
  it("pausados: todo pausado, automático ou do dono", () => {
    expect(ids(aplicarFiltro(todos, ultimas, "pausados", AGORA))).toEqual(["c", "d"]);
  });
  it("rascunhos: só rascunho", () => {
    expect(ids(aplicarFiltro(todos, ultimas, "rascunhos", AGORA))).toEqual(["e"]);
  });
  it("contagens batem com cada filtro e com os contadores do topo", () => {
    expect(contarFiltros(todos, ultimas, AGORA)).toEqual({ todos: 8, precisam: 4, rodando: 1, pausados: 2, rascunhos: 1, falharam: 1 });
  });
});
