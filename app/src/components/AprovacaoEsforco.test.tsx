import { describe, expect, it, vi, type Mock } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Esforco, EsforcoDecisao } from "@contrato/types";
import { ApiError } from "@/lib/api";
import { esforco, plano } from "@/test/esforcoFixtures";
import { Aprovacao } from "./AprovacaoEsforco";

const aguardando = (planos = [plano(1)], extra: Partial<Esforco> = {}) =>
  esforco({
    state: "aguardando_aprovacao",
    pending: "plano",
    proposal: {
      version: 3, kind: "plano", summary: "Três planos", plans: planos, total_usd: 15,
      questions: [{ text: "Qual banco?", options: [{ label: "Postgres" }, { label: "SQLite", recommended: true, trade_off: "mais simples" }] }],
    },
    ...extra,
  });

function monta(e: Esforco, decideEffort: Mock<(id: string, acao: "approve" | "adjust" | "reject", corpo: EsforcoDecisao) => Promise<Esforco>> = vi.fn(async () => esforco({ state: "cortando_orcamento" })), toque = false) {
  const onAtualizado = vi.fn();
  const onReload = vi.fn();
  render(<Aprovacao e={e} api={{ decideEffort }} onAtualizado={onAtualizado} onReload={onReload} toque={toque} />);
  return { decideEffort, onAtualizado, onReload };
}

describe("Aprovacao (plano 175: movida da tela Esforços)", () => {
  it("aprovar manda a versão do cartão e as respostas (a recomendada já marcada)", async () => {
    const { decideEffort, onAtualizado } = monta(aguardando());
    expect(screen.getByRole("radio", { name: /SQLite/ })).toBeChecked();
    await userEvent.click(screen.getByRole("radio", { name: /Postgres/ }));
    await userEvent.click(screen.getByRole("button", { name: "Aprovar" }));
    await waitFor(() => expect(onAtualizado).toHaveBeenCalled());
    expect(decideEffort).toHaveBeenCalledWith("e1", "approve", { version: 3, confirm_critical: false, answers: [{ question: 0, option: "Postgres" }] });
  });

  it("plano Crítico: Aprovar fica travado até marcar a confirmação, e ela vai no corpo", async () => {
    const { decideEffort } = monta(aguardando([plano(1), plano(2, "critico")]));
    const aprovar = screen.getByRole("button", { name: "Aprovar" });
    expect(aprovar).toBeDisabled();
    await userEvent.click(screen.getByRole("checkbox", { name: /Crítico/ }));
    expect(aprovar).toBeEnabled();
    await userEvent.click(aprovar);
    await waitFor(() => expect(decideEffort).toHaveBeenCalled());
    expect(decideEffort.mock.calls[0][2]).toMatchObject({ version: 3, confirm_critical: true });
  });

  it("ajustar sem texto não chama o daemon; com texto manda o pedido", async () => {
    const { decideEffort } = monta(aguardando());
    await userEvent.click(screen.getByRole("button", { name: "Ajustar" })); // abre o campo
    await userEvent.click(screen.getByRole("button", { name: "Ajustar" })); // sem texto
    expect(screen.getByRole("alert")).toHaveTextContent(/o que deve mudar/i);
    expect(decideEffort).not.toHaveBeenCalled();
    await userEvent.type(screen.getByRole("textbox"), "cortar o plano 2");
    await userEvent.click(screen.getByRole("button", { name: "Ajustar" }));
    await waitFor(() => expect(decideEffort).toHaveBeenCalledWith("e1", "adjust", { version: 3, text: "cortar o plano 2" }));
  });

  it("versão velha (409 stale_version) avisa, relê o esforço e não registra a decisão", async () => {
    const dec = vi.fn(async () => {
      throw new ApiError(409, "stale_version", "versão velha");
    });
    const { onReload, onAtualizado } = monta(aguardando(), dec as never);
    await userEvent.click(screen.getByRole("button", { name: "Aprovar" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/mudou enquanto você olhava/);
    expect(onReload).toHaveBeenCalled();
    expect(onAtualizado).not.toHaveBeenCalled();
  });

  it("recusar manda o motivo opcional; no celular os botões têm alvo de toque grande", async () => {
    const { decideEffort } = monta(aguardando(), undefined, true);
    expect(screen.getByRole("button", { name: "Recusar" }).className).toMatch(/min-h-\[44px\]/);
    await userEvent.click(screen.getByRole("button", { name: "Recusar" }));
    await waitFor(() => expect(decideEffort).toHaveBeenCalledWith("e1", "reject", { version: 3 }));
  });

});
