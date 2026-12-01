import { describe, expect, it, vi, type Mock } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Esforco, EsforcoDecisao } from "@contrato/types";
import { ApiError } from "@/lib/api";
import { esforco, plano } from "@/test/esforcoFixtures";
import { EsforcosView } from "./EsforcosView";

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
  render(<EsforcosView lista={[e]} carga="ok" message="" api={{ decideEffort }} onAtualizado={onAtualizado} onReload={onReload} toque={toque} />);
  return { decideEffort, onAtualizado, onReload };
}

describe("EsforcosView", () => {
  it("lista vazia explica quando o esforço aparece; erro de carga oferece tentar de novo", async () => {
    const onReload = vi.fn();
    const { rerender } = render(<EsforcosView lista={[]} carga="ok" message="" api={{ decideEffort: vi.fn() }} onAtualizado={vi.fn()} onReload={onReload} />);
    expect(screen.getByTestId("esforcos-vazio")).toBeInTheDocument();
    rerender(<EsforcosView lista={[]} carga="erro" message="daemon fora" api={{ decideEffort: vi.fn() }} onAtualizado={vi.fn()} onReload={onReload} />);
    await userEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    expect(onReload).toHaveBeenCalled();
  });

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

  it("esforço em execução mostra previsto × real, alerta de 80% e as sessões, sem botões de decisão", () => {
    monta(
      esforco({
        proposal: { version: 1, kind: "plano", plans: [plano(1)], total_usd: 5 }, budget_usd: 5, spent_usd: 4.2,
        sessions: [{ session_id: "s1", title: "x", papel: "executar", plan_n: 1, status: "running" as never, ended: false, concluded: false, cost_usd: 4.2, budget_usd: 5, alert: "aviso" }],
      }),
    );
    expect(screen.getByText(/Previsto/)).toHaveTextContent(/Real/);
    expect(screen.getByTestId("alerta-orcamento")).toHaveTextContent("80%");
    expect(screen.getByText(/Executora do plano 1/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Aprovar" })).toBeNull();
  });

  it("esforço em execução mostra a caixa de pedidos quando a API a oferece; aguardando aprovação e API sem a caixa não", async () => {
    const api = { decideEffort: vi.fn(), listarPedidos: vi.fn(async () => []), deixarPedido: vi.fn() };
    const { unmount } = render(<EsforcosView lista={[esforco()]} carga="ok" message="" api={api} onAtualizado={vi.fn()} onReload={vi.fn()} />);
    expect(await screen.findByTestId("caixa-pedidos")).toBeInTheDocument();
    expect(api.listarPedidos).toHaveBeenCalledWith("e1");
    unmount();
    monta(esforco()); // API só de decisão (sem a caixa)
    expect(screen.queryByTestId("caixa-pedidos")).toBeNull();
  });

  it("esforço aguardando aprovação não tem caixa de pedidos (ainda não há orquestradora executando)", () => {
    const api = { decideEffort: vi.fn(), listarPedidos: vi.fn(async () => []), deixarPedido: vi.fn() };
    render(<EsforcosView lista={[aguardando()]} carga="ok" message="" api={api} onAtualizado={vi.fn()} onReload={vi.fn()} />);
    expect(screen.queryByTestId("caixa-pedidos")).toBeNull();
    expect(api.listarPedidos).not.toHaveBeenCalled();
  });
});

describe("EsforcosView: lote e segurar (plano 73)", () => {
  const comPR = (held = false) =>
    esforco({ state: "executando", proposal: { version: 1, kind: "plano", summary: "x", plans: [{ ...plano(1), pr: "#11", held }], total_usd: 5, questions: [] }, lotes: [{ n: 2, prs: [11, 12], opened_at: "2026-12-01T10:00:00Z", merge_requested: false }] });

  it("o botão Segurar chama a API com held=true e entrega o esforço atualizado", async () => {
    const segurarPlano = vi.fn(async () => esforco({ state: "executando" }));
    const onAtualizado = vi.fn();
    render(<EsforcosView lista={[comPR()]} carga="ok" message="" api={{ decideEffort: vi.fn(), segurarPlano }} onAtualizado={onAtualizado} onReload={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Segurar" }));
    await waitFor(() => expect(segurarPlano).toHaveBeenCalledWith(expect.any(String), 1, true));
    expect(onAtualizado).toHaveBeenCalled();
  });

  it("plano segurado mostra o selo e o botão Soltar; o lote aparece como lote, não como rodada", async () => {
    render(<EsforcosView lista={[comPR(true)]} carga="ok" message="" api={{ decideEffort: vi.fn(), segurarPlano: vi.fn() }} onAtualizado={vi.fn()} onReload={vi.fn()} />);
    expect(screen.getByText("PR segurado")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Soltar" })).toBeInTheDocument();
    expect(screen.getByText("Lote 2")).toBeInTheDocument();
    expect(screen.getByText(/#11, #12 · em integração/)).toBeInTheDocument();
  });
});
