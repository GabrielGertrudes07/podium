import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ApiError } from "@/lib/api";
import { execucao, funcionario } from "@/test/funcionarioFixtures";
import { FuncionariosView } from "./FuncionariosView";
import type { FuncionariosApi } from "./FuncionarioDetalhe";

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

  it("campos de analista ficam desabilitados com o aviso da próxima fatia; editar manda só o que mudou", async () => {
    const api = apiFalsa();
    await abre(api);
    expect(screen.getByLabelText(/Modelo/)).toBeDisabled();
    expect(screen.getAllByText(/chega na próxima fatia/).length).toBeGreaterThan(0);
    const nome = screen.getByLabelText("Nome");
    await userEvent.clear(nome);
    await userEvent.type(nome, "Cobrador 2");
    await userEvent.click(screen.getByRole("button", { name: "Salvar" }));
    expect(api.editarFuncionario).toHaveBeenCalledWith("f1", { nome: "Cobrador 2" });
    expect(await screen.findByText(/vale a partir da próxima execução/i)).toBeInTheDocument();
  });

  it("esquecer estado pede confirmação antes de apagar o cursor", async () => {
    const api = apiFalsa();
    await abre(api);
    await userEvent.click(screen.getByRole("button", { name: "Esquecer estado" }));
    expect(api.esquecerEstadoFuncionario).not.toHaveBeenCalled();
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Esquecer estado" }));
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
    for (const nome of ["Salvar", "Testar", "Aposentar", "Esquecer estado", "Salvar notas"]) expect(screen.queryByRole("button", { name: nome })).toBeNull();
    expect(screen.queryByLabelText("Nome")).toBeNull();
    await userEvent.click(await screen.findByRole("button", { expanded: false }));
    await screen.findByRole("heading", { name: /Entrega de/ });
    expect(screen.queryByRole("button", { name: "Conversar" })).toBeNull();
  });
});
