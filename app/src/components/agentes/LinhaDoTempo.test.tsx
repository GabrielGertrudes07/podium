import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { FuncionarioPasso } from "@contrato/types";
import { ApiError } from "@/lib/api";
import { execucao, funcionario } from "@/test/funcionarioFixtures";
import { FuncionarioHistorico } from "../FuncionarioHistorico";
import type { FuncionariosApi } from "../FuncionarioDetalhe";
import { LinhaDoTempo, duracaoPasso } from "./LinhaDoTempo";

const passo = (o: Partial<FuncionarioPasso>): FuncionarioPasso => ({ ordem: 1, tipo: "ferramenta", nome: "WebSearch", resumo: "boletos vencidos", iniciou_em: "2026-12-01T11:00:00.250Z", duracao_ms: 1500, custo_usd: 0.0123, ...o });
const apiCom = (passos: unknown) => ({ passosExecucaoFuncionario: vi.fn(passos as () => Promise<unknown>) }) as unknown as FuncionariosApi;

describe("LinhaDoTempo", () => {
  it("mostra ferramenta, duração e custo, e destaca o erro de ferramenta", async () => {
    const api = apiCom(async () => ({ passos: [passo({}), passo({ ordem: 2, nome: "WebFetch", resumo: "https://x.com/a", erro: "negada por permissão: WebFetch" })] }));
    render(<LinhaDoTempo e={execucao()} api={api} />);
    expect(await screen.findByText("WebSearch")).toBeInTheDocument();
    expect(screen.getAllByText("1,5 s")).toHaveLength(2);
    expect(screen.getAllByText("US$ 0,01")).toHaveLength(2);
    expect(screen.getByRole("alert")).toHaveTextContent("negada por permissão: WebFetch");
  });

  it("execução cancelada: passo pendente, sem duração", async () => {
    const api = apiCom(async () => ({ passos: [passo({ erro: "execução encerrada antes do retorno da ferramenta", duracao_ms: 0 })] }));
    render(<LinhaDoTempo e={execucao({ estado: "cancelada" })} api={api} />);
    expect(await screen.findByText("pendente")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByText("0 ms")).toBeNull();
  });

  it("passo aviso mostra o motivo do fallback", async () => {
    const api = apiCom(async () => ({ passos: [passo({ tipo: "aviso", nome: "parse", resumo: "", erro: "saída não era JSON" })] }));
    render(<LinhaDoTempo e={execucao()} api={api} />);
    expect(await screen.findByText("Fallback: saída não era JSON")).toBeInTheDocument();
    expect(screen.getByText("Aviso")).toBeInTheDocument();
  });

  it("sem passos (lista vazia) e 404 mostram o resumo atual sem quebrar", async () => {
    const { unmount } = render(<LinhaDoTempo e={execucao({ custo_usd: 0.5 })} api={apiCom(async () => ({ passos: [] }))} />);
    expect(await screen.findByText(/Sem passos registrados.*US\$ 0,50/)).toBeInTheDocument();
    unmount();
    render(<LinhaDoTempo e={execucao()} api={apiCom(async () => { throw new ApiError(404, "nao_encontrado", "x"); })} />);
    expect(await screen.findByText(/Sem passos registrados/)).toBeInTheDocument();
  });

  it("erro de servidor mostra alerta com nova tentativa", async () => {
    const f = vi.fn().mockRejectedValueOnce(new ApiError(500, "x", "x")).mockResolvedValueOnce({ passos: [passo({})] });
    render(<LinhaDoTempo e={execucao()} api={{ passosExecucaoFuncionario: f } as unknown as FuncionariosApi} />);
    await userEvent.click(await screen.findByText("Tentar de novo"));
    expect(await screen.findByText("WebSearch")).toBeInTheDocument();
  });

  it("formata duração", () => {
    expect(duracaoPasso(250)).toBe("250 ms");
    expect(duracaoPasso(75000)).toBe("1 min 15 s");
  });
});

describe("comparação de entregas no histórico", () => {
  it("Comparar com a anterior mostra as duas lado a lado", async () => {
    const api = {
      execucoesFuncionario: vi.fn(async () => ({ execucoes: [execucao({ id: "e2" }), execucao({ id: "e1" })] })),
      execucaoFuncionario: vi.fn(async (id: string) => ({ ...execucao({ id }), entrega: `texto ${id}` })),
      passosExecucaoFuncionario: vi.fn(async () => ({ passos: [] })),
    } as unknown as FuncionariosApi;
    render(<FuncionarioHistorico f={funcionario()} api={api} tick={0} />);
    const botoes = await screen.findAllByRole("button", { expanded: false });
    await userEvent.click(botoes[0]);
    await userEvent.click(await screen.findByText("Comparar com a anterior"));
    expect(await screen.findByLabelText("Entrega anterior")).toHaveTextContent("texto e1");
    expect(screen.getByLabelText("Entrega")).toHaveTextContent("texto e2");
  });
});
