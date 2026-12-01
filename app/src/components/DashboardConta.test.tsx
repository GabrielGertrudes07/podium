import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { CostSummary } from "@contrato/types";
import { COST_NO_ACCOUNT } from "@contrato/types";
import { ApiError } from "@/lib/api";
import { CostStore } from "@/lib/costStore";
import { indexSessions } from "@/lib/sessions";
import { row, summary } from "@/test/costFixtures";
import { conta, sess } from "@/test/fixtures";
import { Dashboard } from "./Dashboard";

const kid = sess({ title: "04a · migrations" });
const map = indexSessions([kid]);
const contas = [
  conta({
    id: "principal",
    name: "Principal",
    window_5h: { used_pct: 45, resets_at: "2026-11-29T02:30:00Z" },
    window_7d: { used_pct: 63, resets_at: "2026-12-01T12:00:00Z" },
  }),
  conta({ id: "trabalho", name: "Trabalho" }),
];

const porConta = [
  row({ key: "principal", label: "principal", tokens_in: 1000, tokens_out: 1000, tokens_cache: 0, cost_usd: 75 }),
  row({ key: "trabalho", label: "trabalho", tokens_in: 500, tokens_out: 500, tokens_cache: 0, cost_usd: 20 }),
  row({ key: COST_NO_ACCOUNT, label: "Sem conta", tokens_in: 100, tokens_out: 100, tokens_cache: 0, cost_usd: 5 }),
];

/** Resumo de todas as contas e o da conta "trabalho" (o que a API devolveria com ?account=trabalho). */
function api(account?: string): CostSummary {
  if (!account)
    return summary({
      by_day: [
        { date: "2026-11-27", cost_usd: 40, by_account: { principal: 30, trabalho: 10 } },
        { date: "2026-11-28", cost_usd: 60, by_account: { principal: 45, trabalho: 10, [COST_NO_ACCOUNT]: 5 } },
      ],
      by_account: porConta,
      by_session: [
        row({ key: kid.id, label: "04a", session_id: kid.id, cost_usd: 3, account: "principal" }),
        row({ key: "ext1", label: "terminal", cost_usd: 1, account: COST_NO_ACCOUNT }),
        row({ key: "ext2", label: "antiga", cost_usd: 0.5 }),
      ],
    });
  return summary({
    totals: { today_usd: 10, last_7d_usd: 20, month_projection_usd: 60, tokens_today: 1000, cold_cache_usd: 0 },
    by_day: [{ date: "2026-11-28", cost_usd: 10 }],
    by_account: porConta,
    by_session: [row({ key: "s9", label: "relatorio", cost_usd: 2, account: account })],
  });
}

function setup(
  getCostSummary: (d: number, a?: string) => Promise<CostSummary> = async (_d, a) => api(a),
  over: Partial<Parameters<typeof Dashboard>[0]> = {},
) {
  const apiMock = { getCostSummary: vi.fn(getCostSummary), getSessionCost: vi.fn() };
  const store = new CostStore(apiMock as never, { debounceMs: 10 });
  const props = {
    store,
    map,
    days: 30 as const,
    onDays: vi.fn(),
    cap: 600 as number | null,
    onCap: vi.fn(),
    onOpenSession: vi.fn(),
    contas,
    ...over,
  };
  const r = render(<Dashboard {...props} />);
  return { api: apiMock, store, props, ...r };
}

describe("Dashboard por conta (plano 66)", () => {
  beforeEach(() => localStorage.clear());

  it("seletor lista Todas, as contas cadastradas e 'Sem conta' quando há uso sem conta", async () => {
    setup();
    const sel = await screen.findByRole("combobox", { name: "Conta" });
    expect(
      within(sel)
        .getAllByRole("option")
        .map((o) => o.textContent),
    ).toEqual(["Todas", "Principal", "Trabalho", "Sem conta"]);
    expect(sel).toHaveValue("");
  });

  it("'Todas': gráfico empilhado com legenda por conta e cartão 'Por conta' com custo, tokens e cota real", async () => {
    setup();
    expect(await screen.findAllByTestId("day-stack")).toHaveLength(2);
    const legenda = screen.getByTestId("legenda-contas");
    expect(within(legenda).getByText("Principal")).toBeInTheDocument();
    expect(within(legenda).getByText("Sem conta")).toBeInTheDocument();
    const cartao = screen.getByRole("region", { name: "Por conta" });
    const [principal, trabalho, sem] = within(cartao).getAllByTestId("custo-conta");
    expect(within(principal).getByText("US$ 75,00")).toBeInTheDocument();
    expect(principal).toHaveTextContent("2 mil tokens");
    expect(principal).toHaveTextContent("75% do total");
    expect(principal).toHaveTextContent("5 h 45%");
    expect(principal).toHaveTextContent("semana 63%");
    expect(within(trabalho).getByText("US$ 20,00")).toBeInTheDocument();
    expect(within(sem).getByText("Sem conta")).toBeInTheDocument();
    expect(sem).not.toHaveTextContent(/semana/); // sem conta não tem cota
  });

  it("sessões mais caras mostram a conta no texto secundário; sem conta atribuída não inventa nome", async () => {
    setup();
    const linhas = await screen.findAllByTestId("cost-row");
    const da = (txt: string) => linhas.find((l) => l.textContent?.includes(txt))!;
    expect(da("04a")).toHaveTextContent(/^.*Principal · /);
    expect(da("terminal")).toHaveTextContent(/Sem conta · /);
    expect(da("antiga")).not.toHaveTextContent(/Principal|Trabalho|Sem conta/);
  });

  it("escolher uma conta pede o resumo dela, lembra a escolha, troca o gráfico para barras simples e explica o teto", async () => {
    const { api: a } = setup();
    await screen.findAllByTestId("day-stack");
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Conta" }), "trabalho");
    await waitFor(() => expect(a.getCostSummary).toHaveBeenCalledWith(30, "trabalho"));
    await waitFor(() => expect(screen.getAllByTestId("day-bar")).toHaveLength(1));
    expect(screen.queryByTestId("day-stack")).toBeNull();
    expect(localStorage.getItem("podium.cost_conta")).toBe("trabalho");
    const hoje = screen.getByRole("group", { name: "Hoje" });
    expect(within(hoje).getByText("US$ 10,00")).toBeInTheDocument();
    expect(hoje).toHaveTextContent(/só a conta Trabalho; o teto diário vale para todas as contas/);
    expect(hoje).not.toHaveTextContent(/% do teto/);
    expect(await screen.findByText("relatorio")).toBeInTheDocument();
    // o cartão "Por conta" segue mostrando todas (é o mapa de onde escolher)
    expect(within(screen.getByRole("region", { name: "Por conta" })).getAllByTestId("custo-conta")).toHaveLength(3);
  });

  it("clicar na conta do cartão 'Por conta' escolhe a conta; clicar de novo volta para Todas", async () => {
    setup();
    const cartao = await screen.findByRole("region", { name: "Por conta" });
    await userEvent.click(within(cartao).getByRole("button", { name: /Mostrar só a conta Trabalho/ }));
    expect(screen.getByRole("combobox", { name: "Conta" })).toHaveValue("trabalho");
    const ativo = await within(screen.getByRole("region", { name: "Por conta" })).findByRole("button", {
      name: /Mostrando a conta Trabalho/,
    });
    expect(ativo).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(ativo);
    expect(screen.getByRole("combobox", { name: "Conta" })).toHaveValue("");
  });

  it("conta lembrada volta a valer ao abrir; conta lembrada que sumiu volta para Todas", async () => {
    localStorage.setItem("podium.cost_conta", "trabalho");
    const { api: a } = setup();
    await waitFor(() => expect(a.getCostSummary).toHaveBeenCalledWith(30, "trabalho"));
    expect(await screen.findByRole("combobox", { name: "Conta" })).toHaveValue("trabalho");
    localStorage.setItem("podium.cost_conta", "removida");
    setup(async (_d, acc) => api(acc), { contas: [] });
    await waitFor(() => expect(localStorage.getItem("podium.cost_conta")).toBe(""));
  });

  it("conta sem uso no período: mensagem própria, não a de 'ainda não há gasto'", async () => {
    setup(async (_d, a) =>
      a
        ? summary({
            totals: { today_usd: 0, last_7d_usd: 0, month_projection_usd: 0, tokens_today: 0, cold_cache_usd: 0 },
            by_day: [{ date: "2026-11-28", cost_usd: 0 }],
            by_account: porConta,
          })
        : api(),
    );
    await screen.findByRole("region", { name: "Por conta" });
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Conta" }), "trabalho");
    expect(await screen.findByText(/A conta Trabalho não teve uso nos últimos 30 dias/)).toBeInTheDocument();
    expect(screen.queryByText(/Ainda não há gasto registrado/)).toBeNull();
  });

  it("ao trocar de conta os números anteriores ficam esmaecidos até chegar o novo (sem tela em branco)", async () => {
    let solta: (s: CostSummary) => void = () => {};
    setup((_d, a) => (a ? new Promise<CostSummary>((r) => (solta = r)) : Promise.resolve(api())));
    await screen.findByRole("region", { name: "Por conta" });
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Conta" }), "trabalho");
    expect(await screen.findByText(/Carregando a conta Trabalho…/)).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Por conta" })).toBeInTheDocument(); // dado anterior ainda na tela
    solta(api("trabalho"));
    await waitFor(() => expect(screen.queryByText(/Carregando a conta Trabalho…/)).toBeNull());
  });

  it("troca de conta: indicador inline com spinner só após 150 ms e some ao terminar", async () => {
    let solta: (s: CostSummary) => void = () => {};
    setup((_d, a) => (a ? new Promise<CostSummary>((r) => (solta = r)) : Promise.resolve(api())));
    await screen.findByRole("region", { name: "Por conta" });
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Conta" }), "trabalho");
    expect(screen.queryByTestId("spinner")).toBeNull(); // dentro dos 150 ms nada aparece
    expect(await screen.findByText(/Carregando a conta Trabalho…/)).toBeInTheDocument();
    expect(screen.getByTestId("spinner")).toBeInTheDocument();
    expect(screen.getByText(/Carregando a conta Trabalho…/)).toHaveAttribute("role", "status");
    solta(api("trabalho"));
    await waitFor(() => expect(screen.queryByTestId("spinner")).toBeNull());
  });

  it("erro ao carregar uma conta: mensagem com Tentar de novo que repete o pedido da MESMA conta", async () => {
    let falha = true;
    const { api: a } = setup(async (_d, acc) => {
      if (acc && falha) throw new ApiError(500, "internal", "O daemon falhou.");
      return api(acc);
    });
    await screen.findByRole("region", { name: "Por conta" });
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Conta" }), "trabalho");
    expect(await screen.findByRole("alert")).toHaveTextContent("O daemon falhou.");
    falha = false;
    await userEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    await waitFor(() => expect(a.getCostSummary.mock.calls.filter((c) => c[1] === "trabalho").length).toBeGreaterThanOrEqual(2));
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  });

  it("daemon antigo (sem by_account): sem gráfico empilhado, cartão 'Por conta' vazio com texto, seletor só com Todas e as cadastradas", async () => {
    setup(async () => summary());
    expect(await screen.findByText("Nenhum uso por conta no período.")).toBeInTheDocument();
    expect(screen.queryByTestId("day-stack")).toBeNull();
    const sel = screen.getByRole("combobox", { name: "Conta" });
    expect(
      within(sel)
        .getAllByRole("option")
        .map((o) => o.textContent),
    ).toEqual(["Todas", "Principal", "Trabalho"]);
  });
});
