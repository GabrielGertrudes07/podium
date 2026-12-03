import { describe, expect, it } from "vitest";
import { agendaParaCron, cronParaAgenda, proximasExecucoes, textoAgenda, validarCron, type AgendaAmigavel } from "./agenda";

describe("agendaParaCron (escolha amigável → cron)", () => {
  const casos: [string, AgendaAmigavel, string][] = [
    ["todo dia às 8h", { modo: "diaria", hora: "08:00" }, "0 8 * * *"],
    ["todo dia às 7h30", { modo: "diaria", hora: "07:30" }, "30 7 * * *"],
    ["dias úteis às 18h", { modo: "uteis", hora: "18:00" }, "0 18 * * 1-5"],
    ["toda segunda às 9h", { modo: "semana", dias: [1], hora: "09:00" }, "0 9 * * 1"],
    ["segunda e quinta, ordem trocada e repetida", { modo: "semana", dias: [4, 1, 4], hora: "09:15" }, "15 9 * * 1,4"],
    ["domingo vira 0", { modo: "semana", dias: [0], hora: "10:00" }, "0 10 * * 0"],
    ["a cada hora", { modo: "horas", cada: 1 }, "0 * * * *"],
    ["a cada 4 horas", { modo: "horas", cada: 4 }, "0 */4 * * *"],
    ["sem agenda", { modo: "nenhuma" }, ""],
    ["horário inválido não gera cron", { modo: "diaria", hora: "25:00" }, ""],
    ["semana sem dia não gera cron", { modo: "semana", dias: [], hora: "08:00" }, ""],
  ];
  it.each(casos)("%s", (_nome, agenda, cron) => expect(agendaParaCron(agenda)).toBe(cron));
});

describe("cronParaAgenda (cron → escolha amigável; null = só no modo avançado)", () => {
  const casos: [string, AgendaAmigavel | null][] = [
    ["", { modo: "nenhuma" }],
    ["0 8 * * *", { modo: "diaria", hora: "08:00" }],
    ["5 7 * * *", { modo: "diaria", hora: "07:05" }],
    ["0 8 * * 1-5", { modo: "uteis", hora: "08:00" }],
    ["0 8 * * 1,2,3,4,5", { modo: "uteis", hora: "08:00" }],
    ["0 9 * * 1", { modo: "semana", dias: [1], hora: "09:00" }],
    ["0 9 * * 1,4", { modo: "semana", dias: [1, 4], hora: "09:00" }],
    ["0 9 * * 7", { modo: "semana", dias: [0], hora: "09:00" }],
    ["0 9 * * 0-6", { modo: "diaria", hora: "09:00" }],
    ["0 * * * *", { modo: "horas", cada: 1 }],
    ["0 */6 * * *", { modo: "horas", cada: 6 }],
    ["0 */5 * * *", null], // 5 não divide 24: o intervalo ficaria torto à meia-noite
    ["*/10 * * * *", null],
    ["0 8 1 * *", null], // dia do mês fixo
    ["0 8 * 6 *", null], // mês fixo
    ["0 8,12 * * *", null], // dois horários
    ["0 8 * *", null], // 4 campos
  ];
  it.each(casos)("%j", (cron, esperado) => expect(cronParaAgenda(cron)).toEqual(esperado));

  it("ida e volta: o cron gerado pela escolha volta a ser a mesma escolha", () => {
    const escolhas: AgendaAmigavel[] = [
      { modo: "diaria", hora: "08:00" },
      { modo: "uteis", hora: "17:45" },
      { modo: "semana", dias: [1, 3, 5], hora: "06:00" },
      { modo: "horas", cada: 12 },
    ];
    for (const e of escolhas) expect(cronParaAgenda(agendaParaCron(e))).toEqual(e);
  });
});

describe("textoAgenda", () => {
  const casos: [AgendaAmigavel, string][] = [
    [{ modo: "diaria", hora: "08:00" }, "todo dia às 8h"],
    [{ modo: "uteis", hora: "08:30" }, "dias úteis às 8h30"],
    [{ modo: "semana", dias: [1], hora: "09:00" }, "toda segunda às 9h"],
    [{ modo: "semana", dias: [6], hora: "09:00" }, "todo sábado às 9h"],
    [{ modo: "semana", dias: [4, 1, 0], hora: "09:00" }, "segunda, quinta e domingo, às 9h"],
    [{ modo: "horas", cada: 4 }, "a cada 4 horas"],
    [{ modo: "horas", cada: 1 }, "a cada hora"],
  ];
  it.each(casos)("%j", (a, t) => expect(textoAgenda(a)).toBe(t));
});

describe("validarCron", () => {
  it.each([
    ["", null],
    ["0 8 * * 1-5", null],
    ["*/15 * * * *", null],
    ["0 8 * *", "5 campos"],
    ["61 8 * * *", "minuto"],
    ["0 24 * * *", "hora"],
    ["0 8 32 * *", "dia do mês"],
    ["0 8 * 13 *", "mês"],
    ["0 8 * * x", "dia da semana"],
    ["*/0 * * * *", "passo"],
  ])("%j", (cron, trecho) => {
    const r = validarCron(cron);
    if (trecho === null) expect(r).toBeNull();
    else expect(r).toContain(trecho);
  });
});

describe("proximasExecucoes (relógio de São Paulo, UTC-3)", () => {
  const iso = (ds: Date[] | null) => ds?.map((d) => d.toISOString());
  it("todo dia às 8h: antes das 8h em SP é hoje, depois é amanhã", () => {
    expect(iso(proximasExecucoes("0 8 * * *", new Date("2026-12-02T10:00:00Z"), 2))).toEqual(["2026-12-02T11:00:00.000Z", "2026-12-03T11:00:00.000Z"]); // 07:00 em SP
    expect(iso(proximasExecucoes("0 8 * * *", new Date("2026-12-02T12:00:00Z"), 1))).toEqual(["2026-12-03T11:00:00.000Z"]); // 09:00 em SP
  });
  it("o instante exato da execução não conta como futuro", () => {
    expect(iso(proximasExecucoes("0 8 * * *", new Date("2026-12-02T11:00:00Z"), 1))).toEqual(["2026-12-03T11:00:00.000Z"]);
  });
  it("dia depende do relógio de SP, não do UTC (23h de SP já é o dia seguinte em UTC)", () => {
    // 2026-12-03T01:30Z = 02/12 22:30 em SP; "toda quarta" (02/12 é quarta) às 23h ainda cabe hoje
    expect(iso(proximasExecucoes("0 23 * * 3", new Date("2026-12-03T01:30:00Z"), 1))).toEqual(["2026-12-03T02:00:00.000Z"]);
  });
  it("dias úteis pulam o fim de semana", () => {
    // sexta 04/12 09:00 SP → próxima é segunda 07/12 8h
    expect(iso(proximasExecucoes("0 8 * * 1-5", new Date("2026-12-04T12:00:00Z"), 2))).toEqual(["2026-12-07T11:00:00.000Z", "2026-12-08T11:00:00.000Z"]);
  });
  it("a cada 6 horas (0h, 6h, 12h, 18h de SP) e dia do mês fixo", () => {
    expect(iso(proximasExecucoes("0 */6 * * *", new Date("2026-12-02T10:00:00Z"), 3))).toEqual(["2026-12-02T15:00:00.000Z", "2026-12-02T21:00:00.000Z", "2026-12-03T03:00:00.000Z"]);
    expect(iso(proximasExecucoes("30 9 1 * *", new Date("2026-12-02T10:00:00Z"), 1))).toEqual(["2027-01-01T12:30:00.000Z"]);
  });
  it("dia do mês e dia da semana juntos casam por OU, como o daemon", () => {
    // dia 5 OU sexta, a partir de qua 02/12: sexta 04/12 vem antes do dia 5
    expect(iso(proximasExecucoes("0 8 5 * 5", new Date("2026-12-02T10:00:00Z"), 2))).toEqual(["2026-12-04T11:00:00.000Z", "2026-12-05T11:00:00.000Z"]);
  });
  it("cron inválido ou vazio = null; data impossível = lista vazia", () => {
    expect(proximasExecucoes("lixo", new Date(), 3)).toBeNull();
    expect(proximasExecucoes("", new Date(), 3)).toBeNull();
    expect(proximasExecucoes("0 8 30 2 *", new Date("2026-12-02T10:00:00Z"), 3)).toEqual([]);
  });
});
