import { describe, expect, it } from "vitest";
import { sess } from "@/test/fixtures";
import { AVISO_SO_NOVAS, MODOS_ORQUESTRACAO, motivoOrquestradora, rotuloModo, seloOrquestrando } from "./orquestracaoAuto";

describe("orquestração automática (plano 58)", () => {
  it("os 3 modos do daemon, com rótulo e descrição em português", () => {
    expect(MODOS_ORQUESTRACAO.map((m) => m.id)).toEqual(["ligada", "perguntar", "desligada"]);
    expect(MODOS_ORQUESTRACAO.map((m) => m.rotulo)).toEqual(["Ligada", "Perguntar antes", "Desligada"]);
    for (const m of MODOS_ORQUESTRACAO) expect(m.descricao.length).toBeGreaterThan(20);
    expect(rotuloModo("perguntar")).toBe("Perguntar antes");
    expect(AVISO_SO_NOVAS).toMatch(/daqui em diante/);
  });

  it("selo só para sessão orquestradora com motivo; marcada pelo dono ou comum não tem selo", () => {
    expect(seloOrquestrando(sess({ orchestrator: true, orchestrator_reason: "  duas frentes independentes " }))).toBe("Orquestrando: duas frentes independentes");
    expect(seloOrquestrando(sess({ orchestrator: true, orchestrator_reason: "" }))).toBe("");
    expect(seloOrquestrando(sess({ orchestrator: true }))).toBe(""); // daemon antigo: campo ausente
    expect(seloOrquestrando(sess({ orchestrator: false, orchestrator_reason: "sobrou do banco" }))).toBe("");
    expect(motivoOrquestradora(sess({ orchestrator: true, orchestrator_reason: "x" }))).toBe("x");
  });
});
