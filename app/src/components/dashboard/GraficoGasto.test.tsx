import { describe, expect, it } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { CostDay } from "@contrato/types";
import { BARRA_MAX_PX, GraficoGasto } from "./GraficoGasto";

// 28/11/2026 15h UTC = meio-dia em São Paulo: "hoje" é 2026-11-28
const AGORA = new Date("2026-11-28T15:00:00Z");
const dias: CostDay[] = [
  { date: "2026-11-27", cost_usd: 30, by_account: { a: 10, b: 20 } },
  { date: "2026-11-28", cost_usd: 50, by_account: { a: 50 } },
];
const series = [
  { key: "a", nome: "Conta A", cor: "red" },
  { key: "b", nome: "Conta B", cor: "blue" },
];
const altura = (el: Element) => parseFloat((el as HTMLElement).style.height);

function diasSeguidos(n: number, valor = (i: number) => i + 1): CostDay[] {
  return Array.from({ length: n }, (_, i) => {
    const d = new Date(Date.UTC(2026, 10, 28 - (n - 1 - i)));
    return { date: d.toISOString().slice(0, 10), cost_usd: valor(i) };
  });
}

describe("GraficoGasto", () => {
  it("sem séries: uma barra por dia, sem legenda", () => {
    render(<GraficoGasto days={dias} agora={AGORA} />);
    expect(screen.getAllByTestId("day-bar")).toHaveLength(2);
    expect(screen.queryByTestId("day-stack")).toBeNull();
    expect(screen.queryByTestId("legenda-contas")).toBeNull();
  });

  it("com séries: uma pilha por dia, só com as contas que gastaram, e legenda com nomes (a cor não é a única pista)", () => {
    render(<GraficoGasto days={dias} series={series} agora={AGORA} />);
    const pilhas = screen.getAllByTestId("day-stack");
    expect(pilhas).toHaveLength(2);
    expect(within(pilhas[0]!).getAllByTestId("day-seg").map((s) => s.getAttribute("data-conta"))).toEqual(["a", "b"]);
    expect(within(pilhas[1]!).getAllByTestId("day-seg").map((s) => s.getAttribute("data-conta"))).toEqual(["a"]);
    const legenda = screen.getByTestId("legenda-contas");
    expect(within(legenda).getByText("Conta A")).toBeInTheDocument();
    expect(within(legenda).getByText("Conta B")).toBeInTheDocument();
  });

  it("altura proporcional ao gasto: fatias pela conta, pilha pelo dia, e o eixo Y em US$ com teto redondo", () => {
    render(<GraficoGasto days={dias} series={series} agora={AGORA} />);
    const [p27, p28] = screen.getAllByTestId("day-stack");
    const [a, b] = within(p27!).getAllByTestId("day-seg");
    expect(altura(b!) / altura(a!)).toBeCloseTo(2, 5); // 20 / 10
    // teto do eixo para máximo 50 é 50: 30 → 60%, 50 → 100%
    expect(altura(p27!)).toBeCloseTo(60, 5);
    expect(altura(p28!)).toBeCloseTo(100, 5);
    expect(screen.getByText("US$ 50")).toBeInTheDocument();
    expect(screen.getByText("US$ 25")).toBeInTheDocument();
  });

  it("defeito nomeado (barra gigante): a largura da barra tem teto em px, mesmo com 2 dias", () => {
    render(<GraficoGasto days={dias} agora={AGORA} />);
    for (const barra of screen.getAllByTestId("day-bar")) {
      expect((barra as HTMLElement).style.width).toMatch(new RegExp(`^min\\(${BARRA_MAX_PX}px, `));
    }
    expect(BARRA_MAX_PX).toBeLessThanOrEqual(32);
  });

  it("\"hoje\" escrito no eixo com faixa de fundo; no máximo ~6 datas no eixo com 30 dias", () => {
    const { rerender } = render(<GraficoGasto days={dias} agora={AGORA} />);
    expect(within(screen.getByTestId("gasto-eixo-x")).getByText("hoje")).toBeInTheDocument();
    expect(screen.getByTestId("faixa-hoje")).toBeInTheDocument();
    rerender(<GraficoGasto days={diasSeguidos(30)} agora={AGORA} />);
    const rotulos = within(screen.getByTestId("gasto-eixo-x")).getAllByText(/./);
    expect(rotulos.length).toBeLessThanOrEqual(7);
    expect(rotulos.at(-1)).toHaveTextContent("hoje");
    expect(screen.getAllByTestId("day-bar")).toHaveLength(30);
  });

  it("tooltip pelo teclado: abre no último dia, ←/→ andam, traz total e contas, Esc fecha", async () => {
    const u = userEvent.setup();
    render(<GraficoGasto days={dias} series={series} agora={AGORA} />);
    expect(screen.queryByTestId("gasto-tooltip")).toBeNull();
    await u.tab();
    expect(screen.getByTestId("gasto-plot")).toHaveFocus();
    let tip = within(screen.getByTestId("gasto-tooltip"));
    expect(tip.getByText(/^Hoje, sáb\. 28\/11\/2026$/)).toBeInTheDocument();
    await u.keyboard("{ArrowLeft}");
    tip = within(screen.getByTestId("gasto-tooltip"));
    expect(tip.getByText("sex. 27/11/2026")).toBeInTheDocument();
    expect(tip.getByText("Conta B")).toBeInTheDocument();
    await u.keyboard("{Escape}");
    expect(screen.queryByTestId("gasto-tooltip")).toBeNull();
  });

  it("tooltip também abre com o mouse", () => {
    render(<GraficoGasto days={dias} agora={AGORA} />);
    const plot = screen.getByTestId("gasto-plot");
    plot.getBoundingClientRect = () => ({ left: 0, width: 200, top: 0, height: 100, right: 200, bottom: 100, x: 0, y: 0, toJSON() {} }) as DOMRect;
    fireEvent.pointerMove(plot, { clientX: 10 });
    expect(within(screen.getByTestId("gasto-tooltip")).getByText("sex. 27/11/2026")).toBeInTheDocument();
    fireEvent.pointerLeave(plot);
    expect(screen.queryByTestId("gasto-tooltip")).toBeNull();
  });

  it("tabela para leitor de tela traz o gasto por conta", () => {
    const { container } = render(<GraficoGasto days={dias} series={series} agora={AGORA} />);
    const tabela = container.querySelector("table.sr-only")!;
    expect(tabela.textContent).toMatch(/Conta A/);
    expect(tabela.textContent).toMatch(/Conta B/);
    expect(within(tabela as HTMLElement).getAllByRole("row")).toHaveLength(3);
  });

  it("séries mas dias sem by_account: volta às barras simples (daemon antigo)", () => {
    render(<GraficoGasto days={[{ date: "2026-11-27", cost_usd: 1 }, { date: "2026-11-28", cost_usd: 5 }]} series={series} agora={AGORA} />);
    expect(screen.getAllByTestId("day-bar")).toHaveLength(2);
    expect(screen.queryByTestId("legenda-contas")).toBeNull();
  });

  it("sem gasto no período: estado vazio, sem barras", () => {
    render(<GraficoGasto days={diasSeguidos(7, () => 0)} agora={AGORA} />);
    expect(screen.getByTestId("gasto-vazio")).toHaveTextContent("Sem gasto neste período");
    expect(screen.queryAllByTestId("day-bar")).toHaveLength(0);
  });
});
