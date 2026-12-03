// Plano 175: o botão "Voltar ao chat" não pode depender de memória local nem sumir; só explica o motivo quando não dá.
import { describe, expect, it } from "vitest";
import { estadoVoltarAoChat } from "./modo";

const base = { mode: "terminal", agent: "claude", status: "parada" } as const;

describe("estadoVoltarAoChat", () => {
  it.each([
    ["claude parada criada em terminal (sem memória local)", base, { visivel: true, habilitado: true }],
    ["claude trabalhando: visível, desabilitado com motivo", { ...base, status: "trabalhando" }, { visivel: true, habilitado: false }],
    ["claude encerrada: só grava o modo, habilitado", { ...base, status: "encerrada" }, { visivel: true, habilitado: true }],
    ["codex: visível, desabilitado com motivo", { ...base, agent: "codex" }, { visivel: true, habilitado: false }],
    ["já em chat: não aparece", { ...base, mode: "chat" }, { visivel: false, habilitado: false }],
  ])("%s", (_n, s, esperado) => {
    const r = estadoVoltarAoChat(s as never);
    expect(r.visivel).toBe(esperado.visivel);
    expect(r.habilitado).toBe(esperado.habilitado);
    if (esperado.visivel && !esperado.habilitado) expect(r.motivo).toMatch(/\S/);
  });
});
