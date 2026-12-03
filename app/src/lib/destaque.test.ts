import { describe, expect, it, vi } from "vitest";
import { destacarMensagem, termosDoAchado } from "./destaque";

function conversa() {
  const raiz = document.createElement("div");
  raiz.innerHTML = `
    <div data-testid="msg-usuario">Preciso trocar o certificado do servidor</div>
    <div data-testid="msg-assistente">Certificado trocado e nginx reiniciado</div>
    <div data-testid="msg-assistente">Outra coisa</div>`;
  raiz.querySelectorAll<HTMLElement>("div").forEach((d) => (d.scrollIntoView = vi.fn()));
  return raiz;
}

describe("destaque da mensagem achada (plano 147)", () => {
  it("usa as palavras marcadas no trecho e ignora acento e caixa", () => {
    expect(termosDoAchado("troquei o «Certificado» e reiniciei o «nginx»", "x")).toEqual(["certificado", "nginx"]);
    expect(termosDoAchado("sem marca", "Câmera galpão")).toEqual(["camera", "galpao"]);
  });

  it("marca e rola até a mensagem com todos os termos, respeitando quem falou", () => {
    const raiz = conversa();
    expect(destacarMensagem(raiz, ["certificado"], "agente")).toBe(true);
    const marcadas = raiz.querySelectorAll('[data-achado="true"]');
    expect(marcadas).toHaveLength(1);
    expect(marcadas[0].textContent).toContain("nginx"); // a do agente, não a do dono (mesma palavra)
    expect((marcadas[0] as HTMLElement).scrollIntoView).toHaveBeenCalled();
  });

  it("devolve false quando a mensagem não está carregada na tela", () => {
    expect(destacarMensagem(conversa(), ["backup"], "dono")).toBe(false);
    expect(destacarMensagem(conversa(), [], "dono")).toBe(false);
  });
});
