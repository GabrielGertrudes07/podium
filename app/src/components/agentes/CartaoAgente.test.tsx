import { describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { execucao, funcionario } from "@/test/funcionarioFixtures";
import { CartaoAgente } from "./CartaoAgente";
import type { MetricaAgente } from "./tipos";

const base = { onAbrir: vi.fn(), onExecutar: vi.fn(async () => undefined), onAlternar: vi.fn(async () => undefined) };
const metrica: MetricaAgente = {
  funcionario_id: "f1",
  execucoes: 8,
  custo_usd: 13,
  taxa_sucesso: 0.75,
  duracao_mediana_s: 52,
  duracao_p95_s: 140,
  ultima_entrega_em: "2026-12-01T12:00:00Z",
  serie: Array.from({ length: 14 }, (_, i) => ({ dia: `2026-11-${String(19 + i).padStart(2, "0")}`, custo_usd: i % 3, total: i % 2, por_estado: (i % 2 ? { entregue: 1 } : {}) as Record<string, number> })),
};

describe("CartaoAgente", () => {
  it("em alerta: borda de atenção E texto do alerta E estado em palavras", () => {
    render(<CartaoAgente {...base} f={funcionario()} ult={execucao({ alertas: "custo 3× a média" })} />);
    const cartao = screen.getByTestId("funcionario-f1");
    expect(cartao.className).toContain("border-wait");
    expect(within(cartao).getByText(/custo 3× a média/)).toBeInTheDocument();
    expect(screen.getByTestId("ultimo-estado")).toHaveTextContent("entregue com alerta");
    // o ponto de cor é decorativo: o significado está no texto
    expect(cartao.querySelector("[data-testid='ponto-estado']")).toHaveAttribute("aria-hidden", "true");
  });
  it("sem métricas (rota ausente em daemon antigo): cartão sem sparkline e sem erro", () => {
    render(<CartaoAgente {...base} f={funcionario()} ult={execucao()} metrica={undefined} />);
    expect(screen.queryByRole("img", { name: /Custo dos últimos/ })).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByRole("button", { name: "Cobrador" })).toBeInTheDocument();
  });
  it("com métricas reais: sparkline com o total, custo da janela, taxa de sucesso e mediana; sem barra por agente", () => {
    render(<CartaoAgente {...base} f={funcionario({ teto_mes_usd: 10 })} ult={execucao()} metrica={metrica} />);
    expect(screen.getByRole("img", { name: /Custo dos últimos 14 dias: US\$ 13,00/ })).toBeInTheDocument();
    const cartao = screen.getByTestId("funcionario-f1");
    expect(cartao).toHaveTextContent("14 dias US$ 13,00 · teto US$ 10,00/mês");
    expect(cartao).toHaveTextContent("75% ok · mediana 52 s");
    expect(screen.queryByRole("progressbar")).toBeNull(); // o daemon não tem gasto do mês por agente
  });
  it("formato antigo assumido (agentes/execucoes na série, sem custo_usd/taxa_sucesso) não vira número inventado", () => {
    // um daemon real nunca manda isto; o teste trava a leitura nos campos reais (custo_usd/taxa_sucesso do agente)
    const antigo = { funcionario_id: "f1", serie: [{ dia: "2026-12-01", custo_usd: 1, execucoes: 2 }, { dia: "2026-12-02", custo_usd: 2, execucoes: 1 }] } as unknown as MetricaAgente;
    render(<CartaoAgente {...base} f={funcionario()} ult={execucao()} metrica={antigo} />);
    expect(screen.getByTestId("funcionario-f1")).not.toHaveTextContent("NaN");
  });
  it("celular: sem sparkline, botões de 44 px e ações só de ler/executar/pausar", async () => {
    render(<CartaoAgente {...base} f={funcionario()} ult={execucao()} metrica={metrica} celular />);
    expect(screen.queryByRole("img", { name: /Custo dos últimos/ })).toBeNull();
    const executar = screen.getByRole("button", { name: "Executar agora" });
    expect(executar.className).toContain("min-h-[44px]");
    expect(screen.getByRole("switch").className).toContain("min-h-[44px]");
    await userEvent.click(executar);
    expect(base.onExecutar).toHaveBeenCalled();
  });
  it("o cartão não cria rolagem horizontal: nome longo quebra em vez de estourar", () => {
    render(<CartaoAgente {...base} f={funcionario({ nome: "Nome muito longo ".repeat(10) })} ult={null} />);
    expect(screen.getByTestId("funcionario-f1").className).toContain("min-w-0");
  });
});
