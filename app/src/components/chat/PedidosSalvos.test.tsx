// Plano 111: atalho /pedido no compositor (chips no celular) e "Enviar para…" nas respostas.
import { describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ComponentProps } from "react";
import { Compositor } from "./Compositor";
import { AcoesResposta } from "./AcoesResposta";

const pedidos = [{ atalho: "rev", texto: "revise {pr}", preenchido: "revise {pr} (parada)" }];

function montar(p: Partial<ComponentProps<typeof Compositor>> = {}) {
  const props: ComponentProps<typeof Compositor> = {
    session: { id: "s1", agent: "claude", model: "sonnet", effort: "low", folder: "/tmp" },
    rodando: false, parando: false, fila: [], onEnviar: vi.fn(async () => true), onParar: vi.fn(), onCancelarFila: vi.fn(),
    copiar: vi.fn(), pedidos, ...p,
  };
  render(<Compositor {...props} />);
  return screen.getByRole("textbox", { name: "Mensagem para a sessão" }) as HTMLTextAreaElement;
}

describe("pedidos no compositor", () => {
  it("/re abre a lista e escolher insere o texto preenchido, com a variável sem valor visível", async () => {
    const caixa = montar();
    await userEvent.type(caixa, "/re");
    await userEvent.click(await screen.findByRole("option", { name: /^\/rev\s?revise/ }));
    expect(caixa.value).toBe("revise {pr} (parada)");
  });
  it("no celular os pedidos viram chips acima do campo", async () => {
    const caixa = montar({ celular: true });
    await userEvent.click(screen.getByRole("button", { name: "/rev" }));
    expect(caixa.value).toBe("revise {pr} (parada)");
  });
  it("no desktop não há chips", () => {
    montar();
    expect(screen.queryByTestId("chips-pedidos")).toBeNull();
  });
});

describe("Enviar para…", () => {
  const base = { id: "s1:1:x", texto: "trecho da resposta", ts: "2026-11-30T17:55:00Z", ultima: false, rodando: false };
  it("lista as sessões e envia; sessão ocupada avisa que entrou na fila", async () => {
    const enviar = vi.fn(async () => ({ queued: true }));
    render(<AcoesResposta {...base} enviarPara={{ listar: async () => [{ id: "d1", title: "Destino" }], enviar }} />);
    await userEvent.click(screen.getByRole("button", { name: "Enviar para…" }));
    await userEvent.click(await screen.findByRole("option", { name: "Destino" }));
    expect(enviar).toHaveBeenCalledWith("d1", "trecho da resposta");
    await waitFor(() => expect(screen.getByRole("status").textContent).toBe("Entrou na fila de Destino."));
  });
  it("sem sessão viva o seletor diz isso", async () => {
    render(<AcoesResposta {...base} enviarPara={{ listar: async () => [], enviar: vi.fn() }} />);
    await userEvent.click(screen.getByRole("button", { name: "Enviar para…" }));
    expect(await screen.findByText("Nenhuma outra sessão viva.")).toBeTruthy();
  });
});
