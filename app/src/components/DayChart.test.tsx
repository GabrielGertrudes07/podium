import { describe, expect, it } from "vitest";
import { render, screen, within } from "@testing-library/react";
import type { CostDay } from "@contrato/types";
import { DayChart } from "./DayChart";

const dias: CostDay[] = [
  { date: "2026-11-27", cost_usd: 30, by_account: { a: 10, b: 20 } },
  { date: "2026-11-28", cost_usd: 50, by_account: { a: 50 } },
];
const series = [
  { key: "a", nome: "Conta A", cor: "red" },
  { key: "b", nome: "Conta B", cor: "blue" },
];

describe("DayChart", () => {
  it("sem séries: uma barra por dia, como antes", () => {
    render(<DayChart days={dias} />);
    expect(screen.getAllByTestId("day-bar")).toHaveLength(2);
    expect(screen.queryByTestId("day-stack")).toBeNull();
    expect(screen.queryByTestId("legenda-contas")).toBeNull();
  });

  it("com séries: uma pilha por dia, só com as contas que gastaram, e legenda com nomes (a cor não é a única pista)", () => {
    render(<DayChart days={dias} series={series} />);
    const pilhas = screen.getAllByTestId("day-stack");
    expect(pilhas).toHaveLength(2);
    expect(
      within(pilhas[0])
        .getAllByTestId("day-seg")
        .map((s) => s.getAttribute("data-conta")),
    ).toEqual(["a", "b"]);
    expect(
      within(pilhas[1])
        .getAllByTestId("day-seg")
        .map((s) => s.getAttribute("data-conta")),
    ).toEqual(["a"]);
    const legenda = screen.getByTestId("legenda-contas");
    expect(within(legenda).getByText("Conta A")).toBeInTheDocument();
    expect(within(legenda).getByText("Conta B")).toBeInTheDocument();
  });

  it("a altura da pilha soma a do dia (fatias proporcionais ao gasto da conta)", () => {
    render(<DayChart days={dias} series={series} />);
    const [a, b] = within(screen.getAllByTestId("day-stack")[0]).getAllByTestId("day-seg");
    const h = (el: Element) => Number(el.getAttribute("height"));
    expect(h(b) / h(a)).toBeCloseTo(2, 1);
    const hojeA = within(screen.getAllByTestId("day-stack")[1]).getByTestId("day-seg");
    expect(h(hojeA)).toBeGreaterThan(h(a) + h(b) - 1); // 50 > 10 + 20: o maior dia define a escala
  });

  it("tabela para leitor de tela traz o gasto por conta; títulos das fatias têm conta e valor", () => {
    const { container } = render(<DayChart days={dias} series={series} />);
    const tabela = container.querySelector("table.sr-only")!;
    expect(tabela.textContent).toMatch(/Conta A/);
    expect(tabela.textContent).toMatch(/Conta B/);
    expect(container.querySelector("title")?.textContent).toMatch(/Conta A: /);
  });

  it("séries mas dias sem by_account: volta às barras simples (daemon antigo)", () => {
    render(<DayChart days={[{ date: "2026-11-28", cost_usd: 5 }]} series={series} />);
    expect(screen.getAllByTestId("day-bar")).toHaveLength(1);
    expect(screen.queryByTestId("legenda-contas")).toBeNull();
  });
});
