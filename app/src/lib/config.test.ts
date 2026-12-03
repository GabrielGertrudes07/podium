import { afterEach, describe, expect, it } from "vitest";
import { loadConfig } from "./config";

describe("loadConfig", () => {
  afterEach(() => localStorage.clear());

  // Plano 165: o ditado saiu; configuração salva por versão antiga (com chaves de voz) segue carregando.
  it("config antiga com chave de voz carrega sem erro e mantém endereço e token", async () => {
    localStorage.setItem("podium.config", JSON.stringify({ addr: "127.0.0.1:7421", token: "t", voz: { modelo: "ggml-small" }, vozAtiva: true }));
    const cfg = await loadConfig();
    expect(cfg?.addr).toBe("127.0.0.1:7421");
    expect(cfg?.token).toBe("t");
  });
});
