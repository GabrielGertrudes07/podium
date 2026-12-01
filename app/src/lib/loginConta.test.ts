import { describe, expect, it } from "vitest";
import { sess } from "@/test/fixtures";
import { ehSessaoDeLogin, PREFIXO_LOGIN } from "./loginConta";

// O login agora é pelo daemon (plano 72); sessões de login abertas antes ainda são reconhecidas para encerrar quando o login termina.
describe("sessão de login antiga (plano 64)", () => {
  it("ehSessaoDeLogin só vale para sessão viva, solta, com o título do login", () => {
    expect(ehSessaoDeLogin(sess({ title: `${PREFIXO_LOGIN}X`, status: "ativa" }))).toBe(true);
    expect(ehSessaoDeLogin(sess({ title: `${PREFIXO_LOGIN}X`, status: "encerrada" }))).toBe(false);
    expect(ehSessaoDeLogin(sess({ title: `${PREFIXO_LOGIN}X`, parent_id: "mae" }))).toBe(false);
    expect(ehSessaoDeLogin(sess({ title: "Outra coisa" }))).toBe(false);
  });
});
