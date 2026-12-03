import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ApiError } from "@/lib/api";
import { execucao, funcionario } from "@/test/funcionarioFixtures";
import { FuncionariosView } from "./FuncionariosView";
import type { FuncionariosApi } from "./FuncionarioDetalhe";
import type { MetricasFuncionarios } from "./agentes/tipos";

function apiFalsa(extra: Partial<Record<keyof FuncionariosApi, unknown>> = {}) {
  return {
    execucoesFuncionario: vi.fn(async () => ({ execucoes: [execucao()] })),
    execucaoFuncionario: vi.fn(async (id: string) => ({ ...execucao({ id }), entrega: `# Entrega de ${id}` })),
    executarFuncionario: vi.fn(async () => execucao({ estado: "rodando" })),
    estadoFuncionario: vi.fn(async (id: string, estado: string) => funcionario({ id, estado: estado as "ativo" })),
    editarFuncionario: vi.fn(async () => funcionario()),
    esquecerEstadoFuncionario: vi.fn(async () => undefined),
    cadernoFuncionario: vi.fn(async () => ({ itens: [{ id: "c1", criado_em: "2026-11-30T11:00:00Z", origem: "execucao" as const, texto: "viu 3 boletos" }], notas: "", cursor: "abc" })),
    notasFuncionario: vi.fn(async () => undefined),
    conversarFuncionario: vi.fn(async () => ({ session_id: "s1" })),
    ...extra,
  } as unknown as FuncionariosApi & Record<string, ReturnType<typeof vi.fn>>;
}

function monta(api: FuncionariosApi, over: Partial<Parameters<typeof FuncionariosView>[0]> = {}) {
  const props = { lista: [funcionario()], resumo: { gasto_mes_usd: 3, teto_global_mes_usd: 25, atrasados: 0, rodando: 0 }, carga: "ok" as const, message: "", api, onReload: vi.fn(), onAtualizado: vi.fn(), ...over };
  render(<FuncionariosView {...props} />);
  return props;
}

/** Formato real de GET /v1/funcionarios/metricas (daemon/internal/api/funcionarios_metricas.go), escrito à mão. */
const metricasReais = (id: string): MetricasFuncionarios => ({
  dias: 14,
  de: "2026-11-19",
  ate: "2026-12-02",
  funcionarios: [
    {
      funcionario_id: id,
      execucoes: 3,
      custo_usd: 91,
      taxa_sucesso: 2 / 3,
      duracao_mediana_s: 40,
      duracao_p95_s: 90,
      ultima_entrega_em: "2026-12-01T10:00:00Z",
      serie: Array.from({ length: 14 }, (_, i) => ({ dia: `2026-11-${19 + i}`, custo_usd: i, total: i % 2, por_estado: (i % 2 ? { entregue: 1 } : {}) as Record<string, number> })),
    },
  ],
});

describe("FuncionariosView: lista", () => {
  it("mostra agenda em português, gasto × teto global e o selo do último estado", async () => {
    monta(apiFalsa());
    expect(screen.getByText(/seg a sex, 8h/)).toBeInTheDocument();
    expect(screen.getByTestId("funcionarios-topo")).toHaveTextContent("US$ 3,00 de US$ 25,00");
    expect(await screen.findByTestId("ultimo-estado")).toHaveTextContent("entregue");
  });

  it("mostra atrasado (ativo com próxima execução no passado) e o contador do topo", () => {
    monta(apiFalsa(), { lista: [funcionario({ proxima_execucao: "2020-01-01T11:00:00Z" })], resumo: { gasto_mes_usd: 0, teto_global_mes_usd: 0, atrasados: 2, rodando: 0 } });
    const linha = screen.getByTestId("funcionario-f1");
    expect(within(linha).getByText("atrasado")).toBeInTheDocument();
    expect(screen.getByTestId("atrasados")).toHaveTextContent("2 atrasados");
  });

  it("lista vazia e erro de carga têm texto próprio", async () => {
    const onReload = vi.fn();
    const { unmount } = render(<FuncionariosView lista={[]} resumo={null} carga="ok" message="" api={apiFalsa()} onReload={onReload} onAtualizado={vi.fn()} />);
    expect(screen.getByTestId("funcionarios-vazio")).toBeInTheDocument();
    unmount();
    render(<FuncionariosView lista={[]} resumo={null} carga="erro" message="daemon fora" api={apiFalsa()} onReload={onReload} onAtualizado={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    expect(onReload).toHaveBeenCalled();
  });

  it("executar duas vezes seguidas manda a mesma Idempotency-Key", async () => {
    const api = apiFalsa({ executarFuncionario: vi.fn(() => new Promise(() => undefined)) });
    monta(api);
    const botao = screen.getByRole("button", { name: "Executar agora" });
    fireEvent.click(botao);
    fireEvent.click(botao);
    const chamadas = (api.executarFuncionario as unknown as ReturnType<typeof vi.fn>).mock.calls;
    expect(chamadas).toHaveLength(2);
    expect(chamadas[0]![1]).toBe(chamadas[1]![1]);
  });

  it("409 mostra 'rodando desde HH:MM' em horário de São Paulo", async () => {
    const api = apiFalsa({ executarFuncionario: vi.fn(async () => { throw new ApiError(409, "rodando", "já rodando", "2026-11-30T11:05:00Z"); }) });
    monta(api);
    await userEvent.click(screen.getByRole("button", { name: "Executar agora" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Já está rodando desde 08:05.");
  });
});

describe("FuncionariosView: detalhe", () => {
  async function abre(api: FuncionariosApi, celular = false) {
    const props = monta(api, { celular });
    await userEvent.click(screen.getByRole("button", { name: "Cobrador" }));
    return props;
  }

  it("aposentar só habilita digitando o nome exato", async () => {
    const api = apiFalsa();
    const props = await abre(api);
    await userEvent.click(screen.getByRole("button", { name: "Aposentar" }));
    const dlg = screen.getByRole("dialog");
    const confirmar = within(dlg).getByRole("button", { name: "Aposentar" });
    expect(confirmar).toBeDisabled();
    await userEvent.type(within(dlg).getByRole("textbox"), "Cobrad");
    expect(confirmar).toBeDisabled();
    await userEvent.type(within(dlg).getByRole("textbox"), "or");
    expect(confirmar).toBeEnabled();
    await userEvent.click(confirmar);
    await waitFor(() => expect(api.estadoFuncionario).toHaveBeenCalledWith("f1", "aposentado"));
    expect(props.onAtualizado).toHaveBeenCalled();
  });

  it("Editar abre o formulário preenchido e salvar manda só o que mudou", async () => {
    const api = apiFalsa();
    const props = await abre(api);
    await userEvent.click(screen.getByRole("button", { name: "Editar" }));
    const dlg = screen.getByRole("dialog", { name: /Editar Cobrador/ });
    const nome = within(dlg).getByLabelText("Nome");
    expect(nome).toHaveValue("Cobrador");
    expect(within(dlg).getByRole("radio", { name: /Script/ })).toBeChecked();
    expect(within(dlg).getByRole("radio", { name: /Analista/ })).toBeDisabled(); // o tipo não muda depois de criado
    await userEvent.clear(nome);
    await userEvent.type(nome, "Cobrador 2");
    await userEvent.click(within(dlg).getByRole("button", { name: "Salvar" }));
    expect(api.editarFuncionario).toHaveBeenCalledWith("f1", { nome: "Cobrador 2" });
    expect(await screen.findByText(/vale a partir da próxima execução/i)).toBeInTheDocument();
    expect(props.onAtualizado).toHaveBeenCalled();
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("esquecer onde parou pede confirmação antes de apagar o cursor", async () => {
    const api = apiFalsa();
    await abre(api);
    const perigo = screen.getByRole("region", { name: "Zona de perigo" });
    await userEvent.click(await within(perigo).findByRole("button", { name: "Esquecer onde parou" }));
    expect(api.esquecerEstadoFuncionario).not.toHaveBeenCalled();
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Esquecer" }));
    await waitFor(() => expect(api.esquecerEstadoFuncionario).toHaveBeenCalledWith("f1"));
  });

  it("histórico filtra por estado, abre a entrega em markdown e compara com a anterior", async () => {
    const api = apiFalsa({
      execucoesFuncionario: vi.fn(async () => ({ execucoes: [execucao({ id: "e2" }), execucao({ id: "e1", estado: "falhou_definitiva" }), execucao({ id: "e0" })] })),
    });
    await abre(api);
    const hist = await screen.findByRole("region", { name: "Histórico" });
    await userEvent.selectOptions(within(hist).getByRole("combobox"), "falhou_definitiva");
    expect(within(hist).getAllByRole("listitem")).toHaveLength(1);
    await userEvent.selectOptions(within(hist).getByRole("combobox"), "");
    await userEvent.click(within(hist).getAllByRole("button", { expanded: false })[0]!);
    expect(await within(hist).findByRole("heading", { name: "Entrega de e2" })).toBeInTheDocument();
    await userEvent.click(within(hist).getByRole("button", { name: "Comparar com a anterior" }));
    expect(await within(hist).findByRole("heading", { name: "Entrega de e0" })).toBeInTheDocument();
  });

  it("Conversar com 501 mostra 'conversa chega em breve'", async () => {
    const api = apiFalsa({ conversarFuncionario: vi.fn(async () => { throw new ApiError(501, "indisponivel", "x"); }) });
    await abre(api);
    const hist = await screen.findByRole("region", { name: "Histórico" });
    await userEvent.click(await within(hist).findByRole("button", { expanded: false }));
    await userEvent.click(await within(hist).findByRole("button", { name: "Conversar" }));
    expect(await within(hist).findByText(/conversa chega em breve/i)).toBeInTheDocument();
  });

  it("celular: lê, executa e pausa, mas não mostra editar, testar, aposentar nem esquecer estado", async () => {
    const api = apiFalsa();
    await abre(api, true);
    expect(screen.getByRole("button", { name: "Executar agora" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Pausar" })).toBeInTheDocument();
    for (const nome of ["Salvar", "Editar", "Testar", "Aposentar", "Esquecer onde parou", "Escrever nota", "Editar notas", "Salvar notas", "Definir teto", "Novo agente"]) expect(screen.queryByRole("button", { name: nome })).toBeNull();
    expect(screen.queryByLabelText("Nome")).toBeNull();
    expect(screen.getByTestId("avatar-funcionario")).toBeInTheDocument(); // o bonequinho aparece no celular também
    const hist = await screen.findByRole("region", { name: "Histórico" });
    await userEvent.click(await within(hist).findByRole("button", { expanded: false }));
    await within(hist).findByRole("heading", { name: /Entrega de/ });
    expect(screen.queryByRole("button", { name: "Conversar" })).toBeNull();
  });
});

describe("FuncionariosView: painel (plano 141)", () => {
  const a = funcionario({ id: "a", nome: "Ativo" });
  const b = funcionario({ id: "b", nome: "Falhou", falhas_seguidas: 1 });
  const c = funcionario({ id: "c", nome: "Rodando" });
  const d = funcionario({ id: "d", nome: "Pausado", estado: "pausado" });
  const e = funcionario({ id: "e", nome: "Rascunho", estado: "rascunho", proxima_execucao: undefined });
  const g = funcionario({ id: "g", nome: "Alerta" });
  const porAgente: Record<string, ReturnType<typeof execucao>> = {
    a: execucao({ funcionario_id: "a" }),
    b: execucao({ funcionario_id: "b", estado: "falhou_definitiva", motivo: "connection refused" }),
    c: execucao({ funcionario_id: "c", estado: "rodando" }),
    g: execucao({ funcionario_id: "g", alertas: "custo 3× a média" }),
  };
  const lista = [a, b, c, d, e, g];
  const apiPainel = (extra: Partial<Record<keyof FuncionariosApi, unknown>> = {}) =>
    apiFalsa({ execucoesFuncionario: vi.fn(async (id: string) => ({ execucoes: porAgente[id] ? [porAgente[id]] : [] })), ...extra });
  const nomes = () => screen.getAllByRole("article").map((x) => within(x).getAllByRole("button")[0]!.textContent);

  async function painel(over: Partial<Parameters<typeof FuncionariosView>[0]> = {}, api = apiPainel()) {
    const props = monta(api, { lista, ...over });
    await waitFor(() => expect(screen.getAllByTestId("ultimo-estado")).toHaveLength(6));
    return { api, props };
  }

  it("sem filtro: todos os agentes, com o filtro 'Todos 6' pressionado", async () => {
    await painel();
    expect(nomes()).toEqual(["Ativo", "Falhou", "Rodando", "Pausado", "Rascunho", "Alerta"]);
    expect(screen.getByRole("button", { name: /Todos 6/ })).toHaveAttribute("aria-pressed", "true");
  });

  it.each([
    ["Precisam de mim 2", ["Falhou", "Alerta"]],
    ["Rodando 1", ["Rodando"]],
    ["Pausados 1", ["Pausado"]],
    ["Rascunhos 1", ["Rascunho"]],
    ["Falharam 1", ["Falhou"]],
  ])("filtro %s mostra só os agentes dele", async (rotulo, esperados) => {
    await painel();
    await userEvent.click(screen.getByRole("button", { name: new RegExp(`^${rotulo}$`) }));
    expect(nomes()).toEqual(esperados);
    await userEvent.click(screen.getByRole("button", { name: /Todos 6/ }));
    expect(nomes()).toHaveLength(6);
  });

  it("contadores do topo são botões que aplicam o mesmo filtro", async () => {
    await painel({ resumo: { gasto_mes_usd: 3, teto_global_mes_usd: 25, atrasados: 0, rodando: 1 } });
    const topo = screen.getByTestId("funcionarios-topo");
    await userEvent.click(within(topo).getByRole("button", { name: /1 rodando/ }));
    expect(nomes()).toEqual(["Rodando"]);
    await userEvent.click(within(topo).getByRole("button", { name: /2 pedem você/ }));
    expect(nomes()).toEqual(["Falhou", "Alerta"]);
    await userEvent.click(within(topo).getByRole("button", { name: /1 falhou/ }));
    expect(nomes()).toEqual(["Falhou"]);
  });

  it("cartão em alerta tem borda de atenção e o texto do alerta; o que falhou mostra o motivo", async () => {
    await painel();
    expect(screen.getByTestId("funcionario-g").className).toContain("border-wait");
    expect(screen.getByTestId("funcionario-g")).toHaveTextContent("custo 3× a média");
    expect(screen.getByTestId("funcionario-b")).toHaveTextContent("connection refused");
    expect(screen.getByTestId("funcionario-a").className).not.toContain("border-wait");
  });

  it("filtro sem resultado diz isso e oferece voltar a todos", async () => {
    const api = apiPainel();
    const props = { lista: [d, a], resumo: null, carga: "ok" as const, message: "", api, onReload: vi.fn(), onAtualizado: vi.fn() };
    const { rerender } = render(<FuncionariosView {...props} />);
    await userEvent.click(screen.getByRole("button", { name: /^Pausados 1$/ }));
    rerender(<FuncionariosView {...props} lista={[funcionario({ ...a, estado: "ativo" })]} />); // o agente foi reativado
    expect(screen.getByTestId("filtro-vazio")).toHaveTextContent("Nenhum agente neste filtro.");
    await userEvent.click(screen.getByRole("button", { name: "Ver todos" }));
    expect(nomes()).toEqual(["Ativo"]);
  });

  it("sem métricas (null ou rota ausente): cartões sem sparkline e sem alerta de erro", async () => {
    await painel({ metricas: null });
    expect(screen.queryByRole("img", { name: /Custo dos últimos/ })).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("com métricas: sparkline só no cartão do agente que tem série", async () => {
    await painel({ metricas: metricasReais("a") });
    expect(within(screen.getByTestId("funcionario-a")).getByRole("img", { name: /Custo dos últimos 14 dias/ })).toBeInTheDocument();
    expect(within(screen.getByTestId("funcionario-b")).queryByRole("img")).toBeNull();
  });

  it("lê `funcionarios` do contrato real: cartão mostra custo e taxa de sucesso do agente, o outro fica sem", async () => {
    await painel({ metricas: metricasReais("a") });
    expect(screen.getByTestId("funcionario-a")).toHaveTextContent("14 dias US$ 91,00");
    expect(screen.getByTestId("funcionario-a")).toHaveTextContent("67% ok");
    expect(screen.getByTestId("funcionario-b")).not.toHaveTextContent("14 dias");
  });

  it("evento de um agente (ticks) refaz a execução só dele, não a de todos", async () => {
    const api = apiPainel();
    const props = { lista, resumo: null, carga: "ok" as const, message: "", api, onReload: vi.fn(), onAtualizado: vi.fn() };
    const { rerender } = render(<FuncionariosView {...props} tick={0} ticks={{}} />);
    await waitFor(() => expect(screen.getAllByTestId("ultimo-estado")).toHaveLength(6));
    const chamadas = api.execucoesFuncionario as unknown as ReturnType<typeof vi.fn>;
    expect(chamadas).toHaveBeenCalledTimes(6);
    chamadas.mockClear();
    porAgente.b = execucao({ funcionario_id: "b", estado: "entregue" });
    rerender(<FuncionariosView {...props} tick={1} ticks={{ b: 1 }} />);
    await waitFor(() => expect(within(screen.getByTestId("funcionario-b")).getByTestId("ultimo-estado")).toHaveTextContent("entregue"));
    expect(chamadas).toHaveBeenCalledTimes(1);
    expect(chamadas.mock.calls[0]![0]).toBe("b");
  });

  it("celular: filtros e botões com 44 px e sem sparkline", async () => {
    await painel({ celular: true, metricas: metricasReais("a") });
    expect(screen.getByRole("button", { name: /Todos 6/ }).className).toContain("min-h-[44px]");
    expect(screen.queryByRole("img", { name: /Custo dos últimos/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Novo agente" })).toBeNull();
  });
});
