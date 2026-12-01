import { describe, expect, it } from "vitest";
import { modeloPadrao } from "./modelos";
import type { ModelInfo } from "@contrato/types";

const M = (id: string, agent: "claude" | "codex" = "claude") => ({ id, agent, label: id }) as ModelInfo;
const catalogo = [M("claude-opus-5-5"), M("claude-sonnet-5-5"), M("claude-haiku-5-5")];

describe("modeloPadrao (plano 87)", () => {
  it("chat do Claude: o Sonnet, não o primeiro (Opus)", () => expect(modeloPadrao(catalogo, "claude", true)).toBe("claude-sonnet-5-5"));
  it("terminal: segue o primeiro do catálogo", () => expect(modeloPadrao(catalogo, "claude", false)).toBe("claude-opus-5-5"));
  it("catálogo sem Sonnet cai no primeiro; vazio devolve ''", () => {
    expect(modeloPadrao([M("claude-opus-5-5")], "claude", true)).toBe("claude-opus-5-5");
    expect(modeloPadrao([], "claude", true)).toBe("");
  });
  it("Codex nunca procura Sonnet", () => expect(modeloPadrao([M("gpt-6.2-astra", "codex")], "codex", true)).toBe("gpt-6.2-astra"));
});
