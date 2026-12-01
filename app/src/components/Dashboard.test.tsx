import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { CostSummary } from "@contrato/types";
import { ApiError } from "@/lib/api";
import { CostStore } from "@/lib/costStore";
import { indexSessions } from "@/lib/sessions";
import { row, summary } from "@/test/costFixtures";
import { conta, sess } from "@/test/fixtures";
import { Dashboard } from "./Dashboard";

const kid = sess({ title: "04a · migrations" });
const map = indexSessions([kid]);

function setup(getCostSummary: (d: number) => Promise<CostSummary>, over: Partial<Parameters<typeof Dashboard>[0]> = {}) {
  const api = { getCostSummary: vi.fn(getCostSummary), getSessionCost: vi.fn() };
  const store = new CostStore(api as never, { debounceMs: 10 });
  const props = { store, map, days: 30 as const, onDays: vi.fn(), cap: 600 as number | null, onCap: vi.fn(), onOpenSession: vi.fn(), ...over };
  const r = render(<Dashboard {...props} />);
  return { api, store, props, ...r };
}

describe("Dashboard", () => {
  beforeEach(() => localStorage.clear());
  afterEach(() => vi.restoreAllMocks());

  it("mostra exatamente os números da API (sem recalcular), na fixture escrita à mão", async () => {
    setup(async () =>
      summary({
        by_session: [row({ key: kid.id, label: "04a · migrations", session_id: kid.id, model: "claude-sonnet-5-5", tokens_in: 100, tokens_out: 200, tokens_cache: 700, cost_usd: 0.84 })],
      }),
    );
    const hoje = await screen.findByRole("group", { name: "Hoje" });
    expect(within(hoje).getByText("US$ 123,45")).toBeInTheDocument();
    expect(within(hoje).getByText(/412 mil tokens/)).toBeInTheDocument();
    // plano 79 (P6): o US$ lidera e os tokens ficam por último, em segundo plano
    expect(within(hoje).getByTestId("stat-fundo")).toHaveTextContent("412 mil tokens");
    expect(hoje.textContent?.endsWith("412 mil tokens")).toBe(true);
    expect(within(screen.getByRole("group", { name: "Últimos 7 dias" })).getByText("US$ 1.234,50")).toBeInTheDocument();
    expect(within(screen.getByRole("group", { name: "Projeção do mês" })).getByText("US$ 6.496,15")).toBeInTheDocument();
    expect(screen.getAllByTestId("day-bar")).toHaveLength(3);
    const linha = screen.getByRole("button", { name: /Abrir a sessão 04a/ });
    expect(within(linha).getByText("US$ 0,84")).toBeInTheDocument();
    expect(within(linha).getByText(/1 mil tokens/)).toBeInTheDocument();
  });

  it("sessão sem vínculo mostra o nome da sessão e a pasta como texto secundário; nome longo com título completo no hover", async () => {
    const longo = "PLANO 04 - Central Rust lote 1 com um nome bem comprido que não cabe na linha do painel";
    setup(async () =>
      summary({
        by_session: [row({ key: "93994b82", label: longo, project: "MIGRACAO-RUST", model: "claude-sonnet-5-5", tokens_in: 1, tokens_out: 1, tokens_cache: 1, cost_usd: 3 })],
      }),
    );
    const linha = (await screen.findAllByTestId("cost-row")).find((el) => el.textContent?.includes("PLANO 04"))!;
    const nome = within(linha).getByText(longo);
    expect(nome).toHaveAttribute("title", longo);
    expect(nome.className).toContain("truncate");
    expect(nome.className).not.toMatch(/uppercase/);
    expect(within(linha).getByText(/^MIGRACAO-RUST · claude-sonnet-5-5 · /)).toBeInTheDocument();
  });

  it("cota real por conta continua; nenhuma estimativa de % do plano (plano 34)", async () => {
    setup(async () => summary({ by_session: [] }), { contas: [conta({ id: "principal", name: "principal", window_5h: { used_pct: 45, resets_at: "2026-11-29T02:30:00Z" } })] });
    expect(await screen.findByTestId("conta-5h-principal")).toHaveTextContent("usado 45%");
    expect(screen.queryByText(/Plano por conta/)).toBeNull();
    expect(document.body.textContent).not.toMatch(/calibrando|sem estimativa|fora de sessões/i);
  });

  it("linha de sessão abre a sessão (link)", async () => {
    const { props } = setup(async () => summary({ by_session: [row({ key: kid.id, label: "04a", session_id: kid.id, cost_usd: 1 })] }));
    await userEvent.click(await screen.findByRole("button", { name: /Abrir a sessão 04a/ }));
    expect(props.onOpenSession).toHaveBeenCalledWith(kid.id);
  });

  it("alertas aparecem com texto e link para a sessão; sem sessão conhecida não há link", async () => {
    const { props } = setup(async () =>
      summary({
        alerts: [
          { kind: "contexto_alto", session_id: kid.id, message: "A sessão “04a” está com 160 mil tokens de contexto." },
          { kind: "modelo_sem_preco", session_id: null, message: "O modelo x não tem preço." },
        ],
      }),
    );
    const itens = await screen.findAllByTestId("alert");
    expect(itens).toHaveLength(2);
    expect(itens[0]).toHaveTextContent("Contexto alto. A sessão “04a” está com 160 mil tokens de contexto.");
    expect(itens[1]).toHaveTextContent("Modelo sem preço.");
    expect(within(itens[1]!).queryByRole("button")).toBeNull();
    await userEvent.click(within(itens[0]!).getByRole("button", { name: "Abrir sessão" }));
    expect(props.onOpenSession).toHaveBeenCalledWith(kid.id);
  });

  it("sem alertas: 'Nada a avisar'", async () => {
    setup(async () => summary());
    expect(await screen.findByText("Nada a avisar.")).toBeInTheDocument();
  });

  it("erro 401: estado de erro com texto e botão; a tela não quebra; tentar de novo recupera", async () => {
    let falha = true;
    const { api } = setup(async () => {
      if (falha) throw new ApiError(401, "unauthorized", "Token inválido.");
      return summary();
    });
    expect(await screen.findByRole("alert")).toHaveTextContent(/Token recusado/);
    expect(screen.getByRole("heading", { name: "Custo" })).toBeInTheDocument();
    falha = false;
    await userEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    expect(await screen.findByRole("group", { name: "Hoje" })).toBeInTheDocument();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(api.getCostSummary).toHaveBeenCalledTimes(2);
  });

  it("resumo parcial avisa que está importando (e mostra o que já tem)", async () => {
    setup(async () => summary({ importing: true }));
    expect(await screen.findByText(/Importando o histórico/)).toBeInTheDocument();
    expect(await screen.findByRole("group", { name: "Hoje" })).toBeInTheDocument();
  });

  it("daemon que não responde mostra o erro de tempo esgotado com Tentar de novo", async () => {
    setup(async () => {
      throw new ApiError(0, "timeout", "O daemon demorou demais para responder.");
    });
    expect(await screen.findByRole("alert")).toHaveTextContent("demorou demais");
    expect(screen.getByRole("button", { name: "Tentar de novo" })).toBeInTheDocument();
  });

  it("primeira carga: spinner junto do esqueleto só depois de 150 ms, com um único status para leitor de tela", async () => {
    vi.useFakeTimers();
    try {
      let solta!: (s: CostSummary) => void;
      setup(() => new Promise<CostSummary>((r) => (solta = r)));
      expect(screen.queryByTestId("spinner")).toBeNull();
      expect(screen.queryByTestId("skeleton")).toBeNull();
      await act(async () => {
        await vi.advanceTimersByTimeAsync(160);
      });
      expect(screen.getByTestId("spinner")).toBeInTheDocument();
      expect(screen.getAllByTestId("skeleton").length).toBeGreaterThan(0);
      expect(screen.getAllByRole("status")).toHaveLength(1);
      expect(screen.getByTestId("spinner").parentElement).toHaveAttribute("aria-hidden", "true");
      await act(async () => {
        solta(summary());
        await vi.advanceTimersByTimeAsync(20);
      });
      expect(screen.queryByTestId("spinner")).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("resposta rápida não mostra spinner nem esqueleto", async () => {
    setup(async () => summary());
    await screen.findByRole("group", { name: "Hoje" });
    expect(screen.queryByTestId("spinner")).toBeNull();
    expect(screen.queryByTestId("skeleton")).toBeNull();
  });

  it("carregando mostra texto; sem dados ainda mostra texto explicativo (não tela em branco)", async () => {
    let solta!: (s: CostSummary) => void;
    setup(() => new Promise<CostSummary>((r) => (solta = r)));
    expect(screen.getByRole("status")).toHaveTextContent("Carregando custo…");
    solta(summary({ totals: { today_usd: 0, last_7d_usd: 0, month_projection_usd: 0, tokens_today: 0, cold_cache_usd: 0 }, by_day: [{ date: "2026-11-28", cost_usd: 0 }] }));
    expect(await screen.findByText(/Ainda não há gasto registrado/)).toBeInTheDocument();
    expect(screen.getAllByText("US$ 0,00").length).toBeGreaterThan(0);
  });

  it("trocar o período chama onDays e lembra a escolha", async () => {
    const { props } = setup(async () => summary());
    await screen.findByRole("group", { name: "Hoje" });
    await userEvent.click(screen.getByRole("button", { name: "90 dias" }));
    expect(props.onDays).toHaveBeenCalledWith(90);
    expect(localStorage.getItem("podium.cost_days")).toBe("90");
    expect(screen.getByRole("button", { name: "30 dias" })).toHaveAttribute("aria-pressed", "true");
  });

  it("período livre: digitar 45 dias aplica; fora de 1–90 volta ao valor anterior; Hoje e Este mês são atalhos", async () => {
    const { props } = setup(async () => summary());
    await screen.findByRole("group", { name: "Hoje" });
    const campo = screen.getByLabelText("Número de dias");
    await userEvent.clear(campo);
    await userEvent.type(campo, "45{Enter}");
    expect(props.onDays).toHaveBeenLastCalledWith(45);
    expect(localStorage.getItem("podium.cost_days")).toBe("45");
    await userEvent.clear(campo);
    await userEvent.type(campo, "200{Enter}");
    expect(props.onDays).toHaveBeenCalledTimes(1);
    expect(campo).toHaveValue(30);
    await userEvent.click(screen.getByRole("button", { name: "Hoje" }));
    expect(props.onDays).toHaveBeenLastCalledWith(1);
    await userEvent.click(screen.getByRole("button", { name: "Este mês" }));
    expect(props.onDays).toHaveBeenCalledTimes(3);
  });

  it("teto: o texto do cartão acompanha o limite e sem teto diz isso; salvar envia o texto digitado", async () => {
    const { props } = setup(async () => summary(), { cap: 150 });
    expect(await screen.findByText(/82% do teto \(perto do teto\)/)).toBeInTheDocument(); // 123,45 / 150 = 82,3%
    await userEvent.clear(screen.getByLabelText("Teto diário (US$)"));
    await userEvent.type(screen.getByLabelText("Teto diário (US$)"), "300,50");
    await userEvent.click(screen.getByRole("button", { name: "Salvar" }));
    expect(props.onCap).toHaveBeenCalledWith("300,50");
  });

  it("achado da revisão: teto inválido mostra erro e não grava nem desliga o aviso", async () => {
    const { props } = setup(async () => summary(), { cap: 150 });
    await screen.findByRole("group", { name: "Hoje" });
    await userEvent.clear(screen.getByLabelText("Teto diário (US$)"));
    await userEvent.type(screen.getByLabelText("Teto diário (US$)"), "abc");
    await userEvent.click(screen.getByRole("button", { name: "Salvar" }));
    expect(screen.getByRole("alert")).toHaveTextContent("Digite um número maior que zero");
    expect(props.onCap).not.toHaveBeenCalled();
    await userEvent.clear(screen.getByLabelText("Teto diário (US$)")); // vazio é válido: sem teto
    await userEvent.click(screen.getByRole("button", { name: "Salvar" }));
    expect(props.onCap).toHaveBeenCalledWith("");
  });

  it("sem teto: sem aviso no cartão", async () => {
    setup(async () => summary(), { cap: null });
    expect(await screen.findByText(/sem teto configurado/)).toBeInTheDocument();
  });

  it("cost.updated muda o 'Hoje' na hora e revalida uma vez", async () => {
    const { api, store } = setup(async () => summary());
    await screen.findByRole("group", { name: "Hoje" });
    store.onEvent({ type: "cost.updated", at: "x", data: { session_id: "s", cost_usd: 1, today_usd: 130, context_tokens: 1 } });
    expect(await within(screen.getByRole("group", { name: "Hoje" })).findByText("US$ 130,00")).toBeInTheDocument();
    await waitFor(() => expect(api.getCostSummary).toHaveBeenCalledTimes(2));
  });
});

describe("Dashboard · tokens ao longo do tempo (plano 39)", () => {
  beforeEach(() => localStorage.clear());
  afterEach(() => vi.restoreAllMocks());

  it("mostra o gráfico de linha por tipo e troca para modelo sem pedir outro resumo", async () => {
    const { api } = setup(async () => summary());
    const card = await screen.findByRole("region", { name: /Tokens ao longo do tempo · 3 dias/ });
    expect(within(card).getAllByTestId("tokens-linha")).toHaveLength(4);
    await userEvent.setup().click(within(card).getByRole("radio", { name: "Por modelo" }));
    expect(within(card).getAllByTestId("tokens-linha")).toHaveLength(2); // Opus e Sonnet
    expect(api.getCostSummary).toHaveBeenCalledTimes(1);
  });

  it("em \"Hoje\" (1 dia) o título e o eixo passam a ser por hora", async () => {
    setup(
      async () => summary({ tokens_series: { granularity: "hour", points: [{ t: "2026-11-28T10", by_type: { input: 1, cache_read: 2, cache_write: 3, output: 4 }, by_account: {}, by_model: {} }] } }),
      { days: 1 },
    );
    const card = await screen.findByRole("region", { name: "Tokens ao longo do tempo · hoje" });
    expect(within(card).getByText("Por hora (hoje, horário de São Paulo)")).toBeInTheDocument();
  });

  it("sem uso no período, o card mostra o estado vazio", async () => {
    setup(async () => summary({ tokens_series: { granularity: "day", points: [{ t: "2026-11-28", by_type: { input: 0, cache_read: 0, cache_write: 0, output: 0 }, by_account: {}, by_model: {} }] } }));
    expect(await screen.findByTestId("tokens-vazio")).toBeInTheDocument();
  });
});
