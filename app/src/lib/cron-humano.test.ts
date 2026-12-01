import { describe, expect, it } from "vitest";
import { cronHumano } from "./cron-humano";

describe("cronHumano", () => {
  it.each([
    ["0 8 * * 1-5", "seg a sex, 8h"],
    ["0 8 * * *", "todo dia, 8h"],
    ["30 9 * * *", "todo dia, 9h30"],
    ["0 */2 * * *", "a cada 2 h"],
    ["*/15 * * * *", "a cada 15 min"],
    ["0 * * * *", "a cada hora"],
    ["0 9 1 * *", "dia 1 de cada mês, 9h"],
    ["0 9 1,15 * *", "dias 1 e 15 de cada mês, 9h"],
    ["0 8 * * 0,6", "sáb e dom, 8h"],
    ["0 8,18 * * 1", "seg, 8h e 18h"],
    ["0 8 * * 7", "dom, 8h"],
    ["", "sem agenda"],
    ["quando eu quiser", "quando eu quiser"],
    ["0 8 * 3 *", "0 8 * 3 *"],
    ["0 25 * * *", "0 25 * * *"],
  ])("%s → %s", (cron, esperado) => {
    expect(cronHumano(cron)).toBe(esperado);
  });
});
