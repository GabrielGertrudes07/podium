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
    expect(screen.queryByLabelText("Número de dias")).toBeNull(); // plano 270: o campo fica atrás de "Outro…"
    await userEvent.click(screen.getByRole("button", { name: "Outro período" }));
    const campo = screen.getByLabelText("Número de dias");
    expect(campo).toHaveFocus();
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
    expect(screen.queryByLabelText("Teto diário (US$)")).toBeNull(); // plano 270: o teto mora no cartão Hoje, fechado
    await userEvent.click(screen.getByRole("button", { name: "Alterar teto" }));
    expect(screen.getByLabelText("Teto diário (US$)")).toHaveValue("150");
    await userEvent.clear(screen.getByLabelText("Teto diário (US$)"));
    await userEvent.type(screen.getByLabelText("Teto diário (US$)"), "300,50");
    await userEvent.click(screen.getByRole("button", { name: "Salvar" }));
    expect(props.onCap).toHaveBeenCalledWith("300,50");
    expect(screen.queryByLabelText("Teto diário (US$)")).toBeNull(); // salvar fecha o campo
  });

  it("teto: Cancelar e Esc fecham sem gravar e devolvem o foco ao link", async () => {
    const { props } = setup(async () => summary(), { cap: null });
    await userEvent.click(await screen.findByRole("button", { name: "Definir teto" }));
    await userEvent.type(screen.getByLabelText("Teto diário (US$)"), "99");
    await userEvent.click(screen.getByRole("button", { name: "Cancelar" }));
    expect(screen.queryByLabelText("Teto diário (US$)")).toBeNull();
    expect(screen.getByRole("button", { name: "Definir teto" })).toHaveFocus();
    await userEvent.click(screen.getByRole("button", { name: "Definir teto" }));
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByLabelText("Teto diário (US$)")).toBeNull();
    expect(props.onCap).not.toHaveBeenCalled();
  });

  it("achado da revisão: teto inválido mostra erro e não grava nem desliga o aviso", async () => {
    const { props } = setup(async () => summary(), { cap: 150 });
    await userEvent.click(await screen.findByRole("button", { name: "Alterar teto" }));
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

describe("Dashboard · números do topo (plano 270)", () => {
  beforeEach(() => localStorage.clear());
  afterEach(() => vi.restoreAllMocks());
  const tons = () => screen.getAllByTestId("stat-valor").map((v) => v.getAttribute("data-tom"));

  it("defeito nomeado (todos os números verdes): por padrão os 4 números são neutros, nenhum na cor de 'rodando'", async () => {
    setup(async () => summary()); // teto 600: 123,45 está dentro; contexto regravado 12,50 de 218,95 = 6%
    await screen.findByRole("group", { name: "Hoje" });
    expect(tons()).toEqual(["neutro", "neutro", "neutro", "neutro"]);
    for (const v of screen.getAllByTestId("stat-valor")) expect(v.className).not.toMatch(/text-run|text-done/);
    expect(screen.getByRole("group", { name: "Contexto regravado" })).toHaveTextContent("6% do gasto do período");
    expect(screen.queryByText(/Cache frio/)).toBeNull();
  });

  it("Hoje fica em atenção perto do teto (82%) e em alerta acima dele, sempre com texto", async () => {
    const { unmount } = setup(async () => summary(), { cap: 150 });
    const hoje = await screen.findByRole("group", { name: "Hoje" });
    expect(within(hoje).getByTestId("stat-valor")).toHaveAttribute("data-tom", "atencao");
    expect(hoje).toHaveTextContent("perto do teto");
    unmount();
    setup(async () => summary(), { cap: 100 });
    const hoje2 = await screen.findByRole("group", { name: "Hoje" });
    expect(within(hoje2).getByTestId("stat-valor")).toHaveAttribute("data-tom", "alerta");
    expect(hoje2).toHaveTextContent("teto ultrapassado");
  });

  it("contexto regravado a partir de 10% do gasto do período fica em atenção", async () => {
    setup(async () => summary({ totals: { ...summary().totals, cold_cache_usd: 50 } })); // 50 / 218,95 = 23%
    const card = await screen.findByRole("group", { name: "Contexto regravado" });
    expect(within(card).getByTestId("stat-valor")).toHaveAttribute("data-tom", "atencao");
    expect(card).toHaveTextContent("23% do gasto do período");
  });
});

describe("Dashboard · ao longo do tempo (planos 39 e 270)", () => {
  beforeEach(() => localStorage.clear());
  afterEach(() => vi.restoreAllMocks());

  it("com 2+ dias mostra o gasto por dia em US$; trocar para Tokens mostra as linhas e troca o modo sem pedir outro resumo", async () => {
    const { api } = setup(async () => summary());
    const card = await screen.findByRole("region", { name: "Gasto por dia · 3 dias" });
    expect(within(card).getAllByTestId("day-bar")).toHaveLength(3);
    expect(within(card).getByRole("radio", { name: "US$" })).toBeChecked();
    const u = userEvent.setup();
    await u.click(within(card).getByRole("radio", { name: "Tokens" }));
    const tokens = screen.getByRole("region", { name: "Tokens por dia · 3 dias" });
    expect(within(tokens).queryAllByTestId("day-bar")).toHaveLength(0);
    expect(within(tokens).getAllByTestId("tokens-quadro")).toHaveLength(4);
    expect(localStorage.getItem("podium.dash_unidade")).toBe("tokens");
    await u.click(within(tokens).getByRole("radio", { name: "Por modelo" }));
    expect(within(tokens).getAllByTestId("tokens-linha")).toHaveLength(2); // Opus e Sonnet
    expect(api.getCostSummary).toHaveBeenCalledTimes(1);
  });

  it("defeito nomeado (barra gigante e \"1 dias\"): em Hoje não há barra; o cartão vira uso por hora e nenhum texto diz \"1 dias\"", async () => {
    setup(
      async () =>
        summary({
          by_day: [{ date: "2026-11-28", cost_usd: 123.45 }],
          tokens_series: { granularity: "hour", points: [{ t: "2026-11-28T10", by_type: { input: 1, cache_read: 2, cache_write: 3, output: 4 }, by_account: {}, by_model: {} }] },
        }),
      { days: 1 },
    );
    const card = await screen.findByRole("region", { name: "Uso de hoje, hora a hora" });
    expect(within(card).getByText(/^Por hora \(hoje, horário de São Paulo\)/)).toBeInTheDocument();
    expect(within(card).queryByRole("radio", { name: "US$" })).toBeNull();
    expect(screen.queryAllByTestId("day-bar")).toHaveLength(0);
    expect(screen.queryAllByTestId("day-stack")).toHaveLength(0);
    expect(document.body.textContent).not.toMatch(/\b1 dias\b/);
  });

  it("sem uso no período, o cartão em tokens mostra o estado vazio", async () => {
    localStorage.setItem("podium.dash_unidade", "tokens");
    setup(async () => summary({ tokens_series: { granularity: "day", points: [{ t: "2026-11-28", by_type: { input: 0, cache_read: 0, cache_write: 0, output: 0 }, by_account: {}, by_model: {} }] } }));
    expect(await screen.findByTestId("tokens-vazio")).toBeInTheDocument();
  });
});
