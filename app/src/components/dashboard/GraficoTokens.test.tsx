import { beforeEach, describe, expect, it } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { conta } from "@/test/fixtures";
import { ponto, serieDeTokens } from "@/test/costFixtures";
import { GraficoTokens } from "./GraficoTokens";

const contas = [conta({ id: "a", name: "Principal" }), conta({ id: "b", name: "Trabalho" })];
const nomesDasLinhas = () => within(screen.getByTestId("tokens-legenda")).getAllByRole("listitem").map((li) => li.textContent ?? "");
const tetoDoQuadro = (q: HTMLElement) => within(q).getByTestId("tokens-eixo-y").firstElementChild?.textContent;

describe("GraficoTokens", () => {
  beforeEach(() => localStorage.clear());

  it("padrão é por tipo: 4 quadros (novo, cache lido, cache escrito, saída), uma linha cada, e o filtro tem 3 opções", () => {
    render(<GraficoTokens serie={serieDeTokens()} contas={contas} />);
    const quadros = screen.getAllByTestId("tokens-quadro");
    expect(quadros.map((q) => q.getAttribute("data-key"))).toEqual(["input", "cache_read", "cache_write", "output"]);
    expect(screen.getAllByTestId("tokens-linha")).toHaveLength(4);
    expect(within(quadros[0]!).getByText("Novo (entrada)")).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Por tipo" })).toBeChecked();
    expect(screen.getAllByRole("radio")).toHaveLength(3);
    expect(screen.queryByTestId("tokens-legenda")).toBeNull(); // o nome está em cada quadro
  });

  it("defeito nomeado (cache lido achatava o resto): cada tipo tem o próprio eixo Y", () => {
    render(<GraficoTokens serie={serieDeTokens()} contas={contas} />);
    const [novo, lido] = screen.getAllByTestId("tokens-quadro");
    // máximo do novo = 250 (teto 250); do cache lido = 1.750 (teto 2.000)
    expect(tetoDoQuadro(novo!)).toBe("250");
    expect(tetoDoQuadro(lido!)).toBe("2 mil");
  });

  it("trocar o filtro troca as linhas: por conta mostra os nomes das contas num plano só, por modelo mostra as famílias", async () => {
    const u = userEvent.setup();
    render(<GraficoTokens serie={serieDeTokens()} contas={contas} />);
    await u.click(screen.getByRole("radio", { name: "Por conta" }));
    expect(screen.queryAllByTestId("tokens-quadro")).toHaveLength(0);
    expect(screen.getAllByTestId("tokens-eixo-y")).toHaveLength(1);
    expect(screen.getAllByTestId("tokens-linha").map((l) => l.getAttribute("data-key"))).toEqual(["b", "a"]);
    expect(nomesDasLinhas()[0]).toMatch(/^Trabalho/);
    await u.click(screen.getByRole("radio", { name: "Por modelo" }));
    expect(nomesDasLinhas().map((t) => t.replace(/[\d,. ]+(mil|mi)?$/, ""))).toEqual(["Opus", "Sonnet"]);
    expect(localStorage.getItem("podium.tokens_modo")).toBe("modelo");
  });

  it("o filtro é um controle segmentado por teclado: seta move e escolhe, Tab entra uma vez só", async () => {
    const u = userEvent.setup();
    render(<GraficoTokens serie={serieDeTokens()} contas={contas} />);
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
    render(<GraficoTokens serie={serieDeTokens()} contas={contas} />);
    expect(screen.getByRole("radio", { name: "Por conta" })).toBeChecked();
  });

  it("por conta: tooltip com a data e o valor de cada linha, formatados em pt-BR, ao navegar pelo teclado", async () => {
    localStorage.setItem("podium.tokens_modo", "conta");
    const u = userEvent.setup();
    render(<GraficoTokens serie={serieDeTokens()} contas={contas} />);
    expect(screen.queryByTestId("tokens-tooltip")).toBeNull();
    await u.tab(); // radiogroup
    await u.tab(); // gráfico
    expect(screen.getByTestId("tokens-plot")).toHaveFocus();
    expect(within(screen.getByTestId("tokens-tooltip")).getByText("sáb. 28/11/2026")).toBeInTheDocument(); // foco abre no último dia
    await u.keyboard("{ArrowLeft}");
    const tip = within(screen.getByTestId("tokens-tooltip"));
    expect(tip.getByText("sex. 27/11/2026")).toBeInTheDocument();
    expect(tip.getByText("2 mil")).toBeInTheDocument(); // Trabalho
    expect(tip.getByText("500")).toBeInTheDocument(); // Principal
    await u.keyboard("{Escape}");
    expect(screen.queryByTestId("tokens-tooltip")).toBeNull();
  });

  it("por tipo: o tooltip do quadro traz só o tipo daquele quadro", async () => {
    const u = userEvent.setup();
    render(<GraficoTokens serie={serieDeTokens()} contas={contas} />);
    await u.tab(); // radiogroup
    await u.tab(); // primeiro quadro (Novo)
    await u.tab(); // segundo quadro (Cache lido)
    const lido = screen.getAllByTestId("tokens-quadro")[1]!;
    expect(within(lido).getByTestId("tokens-plot")).toHaveFocus();
    await u.keyboard("{ArrowLeft}");
    const tip = within(screen.getByTestId("tokens-tooltip"));
    expect(tip.getByText("Cache lido")).toBeInTheDocument();
    expect(tip.getByText("1,8 mil")).toBeInTheDocument(); // 1.750: uma casa abaixo de 100 mil
    expect(tip.getAllByRole("listitem")).toHaveLength(1);
  });

  it("tooltip também abre com o mouse", () => {
    localStorage.setItem("podium.tokens_modo", "conta");
    render(<GraficoTokens serie={serieDeTokens()} contas={contas} />);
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
    render(<GraficoTokens serie={s} contas={contas} />);
    expect(screen.getByText(/^Por hora \(hoje, horário de São Paulo\)/)).toBeInTheDocument();
    await u.tab();
    await u.tab();
    expect(within(screen.getByTestId("tokens-tooltip")).getByText("28/11/2026 · 09h–10h")).toBeInTheDocument();
    expect(screen.getAllByText("09h").length).toBeGreaterThan(0);
  });

  it("estado vazio: sem uso no período, sem linhas, e o filtro continua disponível", () => {
    render(<GraficoTokens serie={serieDeTokens({ points: [ponto("2026-11-28", [0, 0, 0, 0])] })} contas={contas} />);
    expect(screen.getByTestId("tokens-vazio")).toHaveTextContent("Sem uso de tokens neste período");
    expect(screen.queryAllByTestId("tokens-linha")).toHaveLength(0);
    expect(screen.getAllByRole("radio")).toHaveLength(3);
  });

  it("carregando: esqueleto com aviso para leitor de tela; sem série (daemon antigo): erro explicado", () => {
    const { rerender } = render(<GraficoTokens serie={undefined} contas={contas} carregando />);
    expect(screen.getByRole("status", { name: "Carregando tokens…" })).toBeInTheDocument();
    rerender(<GraficoTokens serie={undefined} contas={contas} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Atualize o daemon");
  });

  it("tabela para leitor de tela traz os mesmos números", () => {
    render(<GraficoTokens serie={serieDeTokens()} contas={contas} />);
    const tabela = screen.getByRole("table");
    expect(within(tabela).getAllByRole("row")).toHaveLength(4); // cabeçalho + 3 dias
    expect(within(tabela).getByRole("columnheader", { name: "Cache escrito" })).toBeInTheDocument();
  });
});
