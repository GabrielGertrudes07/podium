import { describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { SessionCost } from "@contrato/types";
import { ApiError } from "@/lib/api";
import { CostStore } from "@/lib/costStore";
import { json, row, sessionCost } from "@/test/costFixtures";
import { sess } from "@/test/fixtures";
import { SessionCostPanel } from "./SessionCostPanel";

function setup(session = sess(), get: (id: string) => Promise<SessionCost>) {
  const api = { getCostSummary: vi.fn(), getSessionCost: vi.fn(get) };
  const store = new CostStore(api as never);
  const r = render(<SessionCostPanel store={store} session={session} />);
  return { api, store, session, ...r };
}

describe("SessionCostPanel", () => {
  it("orquestradora: total da API, próprio e executoras separados, e as três quebras", async () => {
    const orq = sess({ orchestrator: true, cost_usd: 3.92, context_tokens: 128000 });
    setup(orq, async (id) =>
      sessionCost({
        session_id: id,
        total_usd: 5.24,
        by_model: [row({ key: "claude-opus-5-5", model: "claude-opus-5-5", cost_usd: 3.92, tokens_in: 100, tokens_out: 100, tokens_cache: 800 })],
        by_executor: [row({ key: "k1", label: "04a · migrations", cost_usd: 0.84 }), row({ key: "k2", label: "04b · testes", cost_usd: 0.31 }), row({ key: "k3", label: "04c", cost_usd: 0.12 }), row({ key: "k4", label: "04d", cost_usd: 0.05 })],
        by_task: [row({ key: "t1", label: "Ler README e montar o plano 04", cost_usd: 1.46 })],
      }),
    );
    expect(await screen.findByTestId("total-usd")).toHaveTextContent("US$ 5,24");
    expect(screen.getByTestId("own-usd")).toHaveTextContent("US$ 3,92");
    expect(screen.getByTestId("executors-usd")).toHaveTextContent("US$ 1,32");
    expect(screen.getByText("Executoras (4)")).toBeInTheDocument();
    const porModelo = screen.getByRole("region", { name: "Por modelo" });
    expect(within(porModelo).getByText("US$ 3,92")).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Por executora" })).getAllByTestId("cost-row")).toHaveLength(4);
    expect(within(screen.getByRole("region", { name: "Por tarefa" })).getByText("Ler README e montar o plano 04")).toBeInTheDocument();
    expect(screen.getByTestId("context-meter")).toHaveAttribute("data-band", "atencao"); // 128 mil de 200 mil = 64%
  });

  it("sessão normal não mostra o bloco de executoras nem o próprio/executoras", async () => {
    setup(sess({ orchestrator: false }), async (id) => sessionCost({ session_id: id, total_usd: 0.38, by_model: [row({ key: "m", cost_usd: 0.38 })] }));
    await screen.findByTestId("total-usd");
    expect(screen.queryByRole("region", { name: "Por executora" })).toBeNull();
    expect(screen.queryByTestId("own-usd")).toBeNull();
  });

  it("sessão sem custo: zero explícito e listas vazias com texto", async () => {
    setup(sess(), async (id) => sessionCost({ session_id: id }));
    expect(await screen.findByText(/ainda não gastou nada: US\$ 0,00/)).toBeInTheDocument();
    expect(screen.getByTestId("total-usd")).toHaveTextContent("US$ 0,00");
    expect(screen.getByText("Nenhum modelo usado ainda.")).toBeInTheDocument();
  });

  it("404: mensagem clara, tela não quebra; tentar de novo refaz o pedido", async () => {
    const { api } = setup(sess(), async () => {
      throw new ApiError(404, "not_found", "sessão não encontrada");
    });
    expect(await screen.findByRole("alert")).toHaveTextContent("não tem custo registrado para esta sessão (404)");
    await userEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    expect(api.getSessionCost).toHaveBeenCalledTimes(2);
  });

  it("reabrir o painel da mesma sessão não duplica a requisição", async () => {
    const s = sess();
    const { api, store, unmount } = setup(s, async (id) => sessionCost({ session_id: id, total_usd: 1 }));
    await screen.findByTestId("total-usd");
    unmount();
    render(<SessionCostPanel store={store} session={s} />);
    expect(await screen.findByTestId("total-usd")).toHaveTextContent("US$ 1,00");
    expect(api.getSessionCost).toHaveBeenCalledTimes(1);
    void json;
  });
});
