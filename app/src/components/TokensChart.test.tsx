import { beforeEach, describe, expect, it } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { conta } from "@/test/fixtures";
import { ponto, serieDeTokens } from "@/test/costFixtures";
import { TokensChart } from "./TokensChart";

const contas = [conta({ id: "a", name: "Principal" }), conta({ id: "b", name: "Trabalho" })];
const nomesDasLinhas = () => within(screen.getByTestId("tokens-legenda")).getAllByRole("listitem").map((li) => li.textContent ?? "");

describe("TokensChart", () => {
  beforeEach(() => localStorage.clear());

  it("padrão é por tipo: 4 linhas (novo, cache lido, cache escrito, saída) e o filtro tem 3 opções", () => {
    render(<TokensChart serie={serieDeTokens()} contas={contas} />);
    expect(screen.getAllByTestId("tokens-linha")).toHaveLength(4);
    expect(screen.getByRole("radio", { name: "Por tipo" })).toBeChecked();
    expect(screen.getAllByRole("radio")).toHaveLength(3);
    expect(nomesDasLinhas()[0]).toMatch(/^Novo \(entrada\)/);
  });

  it("trocar o filtro troca as linhas: por conta mostra os nomes das contas, por modelo mostra as famílias", async () => {
    const u = userEvent.setup();
    render(<TokensChart serie={serieDeTokens()} contas={contas} />);
    await u.click(screen.getByRole("radio", { name: "Por conta" }));
    expect(screen.getAllByTestId("tokens-linha").map((l) => l.getAttribute("data-key"))).toEqual(["b", "a"]);
    expect(nomesDasLinhas()[0]).toMatch(/^Trabalho/);
    await u.click(screen.getByRole("radio", { name: "Por modelo" }));
    expect(nomesDasLinhas().map((t) => t.replace(/[\d,. ]+(mil|mi)?$/, ""))).toEqual(["Opus", "Sonnet"]);
    expect(localStorage.getItem("podium.tokens_modo")).toBe("modelo");
  });

  it("o filtro é um controle segmentado por teclado: seta move e escolhe, Tab entra uma vez só", async () => {
    const u = userEvent.setup();
    render(<TokensChart serie={serieDeTokens()} contas={contas} />);
    const tipo = screen.getByRole("radio", { name: "Por tipo" });
    expect(tipo).toHaveAttribute("tabindex", "0");
    expect(screen.getByRole("radio", { name: "Por conta" })).toHaveAttribute("tabindex", "-1");
    tipo.focus();
    await u.keyboard("{ArrowRight}");
    expect(screen.getByRole("radio", { name: "Por conta" })).toBeChecked();
    expect(screen.getByRole("radio", { name: "Por conta" })).toHaveFocus();
    await u.keyboard("{ArrowLeft}{ArrowLeft}"); // volta para tipo e dá a volta até modelo
    expect(screen.getByRole("radio", { name: "Por modelo" })).toBeChecked();
  });

  it("lembra o filtro escolhido da vez anterior", () => {
    localStorage.setItem("podium.tokens_modo", "conta");
    render(<TokensChart serie={serieDeTokens()} contas={contas} />);
    expect(screen.getByRole("radio", { name: "Por conta" })).toBeChecked();
  });

  it("tooltip com a data e o valor de cada linha, formatados em pt-BR, ao navegar pelo teclado", async () => {
    const u = userEvent.setup();
    render(<TokensChart serie={serieDeTokens()} contas={contas} />);
    expect(screen.queryByTestId("tokens-tooltip")).toBeNull();
    await u.tab(); // radiogroup
    await u.tab(); // gráfico
    expect(screen.getByTestId("tokens-plot")).toHaveFocus();
    expect(within(screen.getByTestId("tokens-tooltip")).getByText("sáb. 28/11/2026")).toBeInTheDocument(); // foco abre no último dia
    await u.keyboard("{ArrowLeft}");
    const tip = within(screen.getByTestId("tokens-tooltip"));
    expect(tip.getByText("sex. 27/11/2026")).toBeInTheDocument();
    // 27/11: novo 250, cache lido 1.750 (= "1,8 mil": uma casa abaixo de 100 mil), cache escrito 250, saída 250
    expect(tip.getByText("1,8 mil")).toBeInTheDocument();
    expect(tip.getAllByText("250")).toHaveLength(3);
    await u.keyboard("{Escape}");
    expect(screen.queryByTestId("tokens-tooltip")).toBeNull();
  });

  it("tooltip também abre com o mouse", () => {
    render(<TokensChart serie={serieDeTokens()} contas={contas} />);
    const plot = screen.getByTestId("tokens-plot");
    plot.getBoundingClientRect = () => ({ left: 0, width: 200, top: 0, height: 100, right: 200, bottom: 100, x: 0, y: 0, toJSON() {} }) as DOMRect;
    fireEvent.pointerMove(plot, { clientX: 0 });
    expect(within(screen.getByTestId("tokens-tooltip")).getByText("qui. 26/11/2026")).toBeInTheDocument();
    fireEvent.pointerLeave(plot);
    expect(screen.queryByTestId("tokens-tooltip")).toBeNull();
  });

  it("em \"Hoje\" o eixo é por hora (rótulo e tooltip)", async () => {
    const u = userEvent.setup();
    const s = serieDeTokens({ granularity: "hour", points: [ponto("2026-11-28T08", [10, 0, 0, 0]), ponto("2026-11-28T09", [20, 0, 0, 5])] });
    render(<TokensChart serie={s} contas={contas} />);
    expect(screen.getByText("Por hora (hoje, horário de São Paulo)")).toBeInTheDocument();
    await u.tab();
    await u.tab();
    expect(within(screen.getByTestId("tokens-tooltip")).getByText("28/11/2026 · 09h–10h")).toBeInTheDocument();
    expect(screen.getAllByText("09h").length).toBeGreaterThan(0);
  });

  it("estado vazio: sem uso no período, sem linhas, e o filtro continua disponível", () => {
    render(<TokensChart serie={serieDeTokens({ points: [ponto("2026-11-28", [0, 0, 0, 0])] })} contas={contas} />);
    expect(screen.getByTestId("tokens-vazio")).toHaveTextContent("Sem uso de tokens neste período");
    expect(screen.queryAllByTestId("tokens-linha")).toHaveLength(0);
    expect(screen.getAllByRole("radio")).toHaveLength(3);
  });

  it("carregando: esqueleto com aviso para leitor de tela; sem série (daemon antigo): erro explicado", () => {
    const { rerender } = render(<TokensChart serie={undefined} contas={contas} carregando />);
    expect(screen.getByRole("status", { name: "Carregando tokens…" })).toBeInTheDocument();
    rerender(<TokensChart serie={undefined} contas={contas} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Atualize o daemon");
  });

  it("tabela para leitor de tela traz os mesmos números", () => {
    render(<TokensChart serie={serieDeTokens()} contas={contas} />);
    const tabela = screen.getByRole("table");
    expect(within(tabela).getAllByRole("row")).toHaveLength(4); // cabeçalho + 3 dias
    expect(within(tabela).getByRole("columnheader", { name: "Cache escrito" })).toBeInTheDocument();
  });
});
