import { afterEach, describe, expect, it, vi, type Mock } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ApiError } from "@/lib/api";
import { registrarModelos } from "@/lib/modelos";
import { execucao, funcionario } from "@/test/funcionarioFixtures";
import { FuncionariosView } from "../FuncionariosView";
import type { FuncionariosApi } from "../FuncionarioDetalhe";

afterEach(() => registrarModelos([]));

function apiFalsa(extra: Record<string, unknown> = {}) {
  return {
    criarFuncionario: vi.fn(async (c: { nome: string; tipo: "script" }) => funcionario({ id: "novo1", nome: c.nome, tipo: c.tipo, estado: "rascunho" })),
    estadoFuncionario: vi.fn(async (id: string, estado: string) => funcionario({ id, nome: "Novo", estado: estado as "ativo" })),
    editarFuncionario: vi.fn(async () => funcionario()),
    executarFuncionario: vi.fn(async () => execucao({ estado: "rodando" })),
    execucoesFuncionario: vi.fn(async () => ({ execucoes: [] })),
    execucaoFuncionario: vi.fn(),
    esquecerEstadoFuncionario: vi.fn(),
    cadernoFuncionario: vi.fn(async () => ({ itens: [], notas: "", cursor: "" })),
    notasFuncionario: vi.fn(),
    conversarFuncionario: vi.fn(),
    listAccounts: vi.fn(async () => [{ id: "acc1", name: "Conta principal", provider: "anthropic" }]),
    ...extra,
  } as unknown as FuncionariosApi;
}

function chamadasCriar(api: FuncionariosApi): unknown[][] {
  return (api.criarFuncionario as unknown as Mock).mock.calls;
}
function monta(api: FuncionariosApi, over: Partial<Parameters<typeof FuncionariosView>[0]> = {}) {
  const props = { lista: [], resumo: null, carga: "ok" as const, message: "", api, onReload: vi.fn(), onAtualizado: vi.fn(), ...over };
  render(<FuncionariosView {...props} />);
  return props;
}

async function abrirNovo() {
  await userEvent.click(screen.getByRole("button", { name: "Novo agente" }));
  await userEvent.click(within(screen.getByRole("dialog", { name: /Novo agente/ })).getByRole("button", { name: /Em branco/ }));
  return screen.getByRole("dialog", { name: /Novo agente/ });
}

async function abreGaleria() {
  await userEvent.click(screen.getByRole("button", { name: "Novo agente" }));
  return screen.getByRole("dialog", { name: /Novo agente/ });
}

describe("galeria de modelos (plano 150)", () => {
  it("Novo agente abre a galeria com Em branco e os 8 modelos", async () => {
    monta(apiFalsa());
    const dlg = await abreGaleria();
    expect(within(dlg).getByRole("button", { name: /Em branco/ })).toBeInTheDocument();
    expect(within(within(dlg).getByRole("list", { name: "Modelos de agente" })).getAllByRole("listitem")).toHaveLength(9);
    expect(within(dlg).getByRole("button", { name: /Revisar PRs abertos/ })).toBeInTheDocument();
    expect(within(dlg).queryByRole("form")).toBeNull();
  });
  it("Em branco abre o formulário vazio, sem faixa de modelo", async () => {
    monta(apiFalsa());
    const dlg = await abrirNovo();
    expect(within(dlg).getByLabelText("Nome")).toHaveValue("");
    expect(within(dlg).queryByRole("region", { name: "Modelo escolhido" })).toBeNull();
    expect(within(dlg).getByLabelText(/Ativar agora/)).toBeChecked();
  });
  it("Enter no cartão escolhe o modelo (teclado)", async () => {
    monta(apiFalsa());
    const dlg = await abreGaleria();
    within(dlg).getByRole("button", { name: /Vigiar o disco/ }).focus();
    await userEvent.keyboard("{Enter}");
    expect(within(screen.getByRole("dialog")).getByLabelText("Nome")).toHaveValue("Vigia do disco");
  });
  it("modelo preenche os campos esperados, mostra o que configurar e deixa tudo editável", async () => {
    monta(apiFalsa());
    const dlg = await abreGaleria();
    await userEvent.click(within(dlg).getByRole("button", { name: /Novidades do mercado de IA/ }));
    const form = screen.getByRole("dialog", { name: /Novo agente/ });
    expect(within(form).getByLabelText("Nome")).toHaveValue("Novidades do mercado de IA");
    expect((within(form).getByLabelText(/Instruções/) as HTMLTextAreaElement).value).toContain("Pesquise o que saiu hoje sobre modelos e ferramentas de IA");
    expect(within(form).getByRole("radio", { name: /Leitor/ })).toBeChecked();
    expect(within(form).getByLabelText("O que o leitor pode ler")).toHaveValue("web");
    expect(within(form).getByLabelText("Teto por mês (US$, opcional)")).toHaveValue("3");
    const faixa = within(form).getByRole("region", { name: "Modelo escolhido" });
    expect(within(faixa).getByText("O que precisa configurar")).toBeInTheDocument();
    expect(within(faixa).getByText(/Confira as fontes que ele deve priorizar/)).toBeInTheDocument();
    expect(within(faixa).getByText(/só roda em teste até você ativar/)).toBeInTheDocument();
    await userEvent.type(within(form).getByLabelText("Nome"), " 2");
    expect(within(form).getByLabelText("Nome")).toHaveValue("Novidades do mercado de IA 2");
  });
  it("criar a partir de modelo não ativa: nasce em rascunho", async () => {
    const api = apiFalsa();
    monta(api);
    const dlg = await abreGaleria();
    await userEvent.click(within(dlg).getByRole("button", { name: /Vigiar o disco/ }));
    const form = screen.getByRole("dialog", { name: /Novo agente/ });
    expect(within(form).getByLabelText(/Ativar agora/)).not.toBeChecked();
    await userEvent.click(within(form).getByRole("button", { name: "Criar como rascunho" }));
    await waitFor(() => expect(chamadasCriar(api)).toHaveLength(1));
    expect(chamadasCriar(api)[0][0]).toMatchObject({ tipo: "script", nome: "Vigia do disco", pasta: "/tmp", agenda_cron: "0 */6 * * *", aviso: "so_alerta" });
    expect(api.estadoFuncionario).not.toHaveBeenCalled();
  });
});

describe("botão Novo agente", () => {
  it("aparece no estado vazio e, com agentes, no topo da lista", () => {
    const { unmount } = render(<FuncionariosView lista={[]} resumo={null} carga="ok" message="" api={apiFalsa()} onReload={vi.fn()} onAtualizado={vi.fn()} />);
    expect(within(screen.getByTestId("funcionarios-vazio")).getByRole("button", { name: "Novo agente" })).toBeInTheDocument();
    unmount();
    monta(apiFalsa(), { lista: [funcionario()] });
    expect(screen.getByRole("button", { name: "Novo agente" })).toBeInTheDocument();
  });
  it("não existe no celular (a borda recusa criar; a tela nem oferece)", () => {
    monta(apiFalsa(), { celular: true });
    expect(screen.queryByRole("button", { name: "Novo agente" })).toBeNull();
  });
});

describe("criar um agente de cada tipo", () => {
  it("script: manda o corpo certo, ativa e abre o detalhe", async () => {
    const api = apiFalsa();
    const props = monta(api);
    const dlg = await abrirNovo();
    await userEvent.type(within(dlg).getByLabelText("Nome"), "Cobrador");
    await userEvent.type(within(dlg).getByLabelText("Comando que o script executa"), "./coleta.sh");
    await userEvent.type(within(dlg).getByLabelText("Pasta de trabalho"), "/tmp/x");
    await userEvent.click(within(dlg).getByRole("button", { name: "Criar e ativar" }));
    await waitFor(() => expect(api.criarFuncionario).toHaveBeenCalledTimes(1));
    expect(api.criarFuncionario).toHaveBeenCalledWith({
      tipo: "script", nome: "Cobrador", aviso: "so_alerta", politica_perdida: "recuperar_uma", prazo_s: 300, agenda_cron: "0 8 * * *", comando_coleta: "./coleta.sh", pasta: "/tmp/x",
    });
    await waitFor(() => expect(api.estadoFuncionario).toHaveBeenCalledWith("novo1", "ativo"));
    expect(props.onAtualizado).toHaveBeenCalled();
    expect(props.onReload).toHaveBeenCalled();
  });

  it("sem marcar 'Ativar agora' fica como rascunho (não chama o estado)", async () => {
    const api = apiFalsa();
    monta(api);
    const dlg = await abrirNovo();
    await userEvent.type(within(dlg).getByLabelText("Nome"), "Rascunho");
    await userEvent.type(within(dlg).getByLabelText("Comando que o script executa"), "./c.sh");
    await userEvent.type(within(dlg).getByLabelText("Pasta de trabalho"), "/tmp");
    await userEvent.click(within(dlg).getByRole("checkbox", { name: /Ativar agora/ }));
    await userEvent.click(within(dlg).getByRole("button", { name: "Criar como rascunho" }));
    await waitFor(() => expect(api.criarFuncionario).toHaveBeenCalled());
    expect(api.estadoFuncionario).not.toHaveBeenCalled();
  });

  it("analista: instruções, modelo, esforço, conta e teto vão no corpo", async () => {
    registrarModelos([{ id: "claude-sonnet-5-5", agent: "claude", label: "Sonnet 5.5", context_window: 1_000_000, has_price: true, efforts: ["low", "medium", "high"] }]);
    const api = apiFalsa();
    monta(api);
    const dlg = await abrirNovo();
    await userEvent.type(within(dlg).getByLabelText("Nome"), "Analista");
    await userEvent.click(within(dlg).getByRole("radio", { name: /Analista/ }));
    expect(within(dlg).getByLabelText("Modelo")).toHaveValue("claude-sonnet-5-5"); // padrão do catálogo
    await userEvent.type(within(dlg).getByLabelText(/Instruções/), "Resuma os boletos.");
    await userEvent.type(within(dlg).getByLabelText("Comando de coleta"), "./c.sh");
    await userEvent.type(within(dlg).getByLabelText("Pasta de trabalho"), "/tmp/a");
    await userEvent.selectOptions(within(dlg).getByLabelText("Esforço"), "high");
    await waitFor(() => expect(within(dlg).getByRole("option", { name: "Conta principal" })).toBeInTheDocument());
    await userEvent.selectOptions(within(dlg).getByLabelText("Conta"), "acc1");
    await userEvent.click(within(dlg).getByRole("button", { name: "Criar e ativar" }));
    await waitFor(() => expect(api.criarFuncionario).toHaveBeenCalled());
    expect(api.criarFuncionario).toHaveBeenCalledWith({
      tipo: "analista", nome: "Analista", aviso: "so_alerta", politica_perdida: "recuperar_uma", prazo_s: 300, agenda_cron: "0 8 * * *", instrucoes: "Resuma os boletos.", comando_coleta: "./c.sh",
      pasta: "/tmp/a", modelo: "claude-sonnet-5-5", esforco: "high", conta: "acc1", teto_execucao_usd: 0.25,
    });
  });

  it("leitor local: escolhe o perfil, lista as pastas e não manda comando nem pasta de trabalho", async () => {
    registrarModelos([{ id: "claude-haiku-5-5", agent: "claude", label: "Haiku 5.5", context_window: 200_000, has_price: true }]);
    const api = apiFalsa();
    monta(api);
    const dlg = await abrirNovo();
    await userEvent.type(within(dlg).getByLabelText("Nome"), "Leitor");
    await userEvent.click(within(dlg).getByRole("radio", { name: /Leitor/ }));
    await userEvent.type(within(dlg).getByLabelText(/Instruções/), "Leia as notas.");
    expect(within(dlg).queryByLabelText("Pasta de trabalho")).toBeNull();
    await userEvent.selectOptions(within(dlg).getByLabelText("O que o leitor pode ler"), "local");
    await userEvent.type(within(dlg).getByLabelText("Pastas liberadas para leitura"), "/Users/x/notas{enter}/Users/x/docs");
    await userEvent.click(within(dlg).getByRole("button", { name: "Criar e ativar" }));
    await waitFor(() => expect(api.criarFuncionario).toHaveBeenCalled());
    const corpo = chamadasCriar(api)[0]![0] as Record<string, unknown>;
    expect(corpo).toMatchObject({ tipo: "leitor", perfil_leitura: "local", pastas_leitura: ["/Users/x/notas", "/Users/x/docs"], modelo: "claude-haiku-5-5", instrucoes: "Leia as notas." });
    expect(corpo).not.toHaveProperty("comando_coleta");
    expect(corpo).not.toHaveProperty("pasta");
  });

  it("bonequinho e cor escolhidos vão no corpo", async () => {
    const api = apiFalsa();
    monta(api);
    const dlg = await abrirNovo();
    await userEvent.type(within(dlg).getByLabelText("Nome"), "Com cara");
    await userEvent.type(within(dlg).getByLabelText("Comando que o script executa"), "./c.sh");
    await userEvent.type(within(dlg).getByLabelText("Pasta de trabalho"), "/tmp");
    await userEvent.click(within(dlg).getByRole("radio", { name: "Foguete" }));
    await userEvent.click(within(dlg).getByRole("radio", { name: "Verde" }));
    expect(within(dlg).getByTestId("avatar-funcionario")).toHaveAttribute("data-avatar", "foguete");
    await userEvent.click(within(dlg).getByRole("button", { name: "Criar e ativar" }));
    await waitFor(() => expect(api.criarFuncionario).toHaveBeenCalled());
    expect(chamadasCriar(api)[0]![0]).toMatchObject({ avatar: "foguete", cor: "run" });
  });
});

describe("erros", () => {
  it("formulário vazio mostra o que falta em cada campo e não chama o daemon", async () => {
    const api = apiFalsa();
    monta(api);
    const dlg = await abrirNovo();
    await userEvent.click(within(dlg).getByRole("button", { name: "Criar e ativar" }));
    expect(within(dlg).getByText("Dê um nome ao agente.")).toBeInTheDocument();
    expect(within(dlg).getByText(/Informe o comando que o script executa/)).toBeInTheDocument();
    expect(within(dlg).getByLabelText("Nome")).toHaveAttribute("aria-invalid", "true");
    expect(api.criarFuncionario).not.toHaveBeenCalled();
  });

  it("422 do daemon aparece no campo certo e o que foi digitado fica", async () => {
    const api = apiFalsa({ criarFuncionario: vi.fn(async () => { throw new ApiError(422, "invalido", 'já existe um agente com o nome "Cobrador"'); }) });
    monta(api);
    const dlg = await abrirNovo();
    await userEvent.type(within(dlg).getByLabelText("Nome"), "Cobrador");
    await userEvent.type(within(dlg).getByLabelText("Comando que o script executa"), "./c.sh");
    await userEvent.type(within(dlg).getByLabelText("Pasta de trabalho"), "/tmp");
    await userEvent.click(within(dlg).getByRole("button", { name: "Criar e ativar" }));
    const nome = within(dlg).getByLabelText("Nome");
    await waitFor(() => expect(nome).toHaveAttribute("aria-invalid", "true"));
    expect(within(dlg).getAllByRole("alert").some((a) => /já existe um agente com o nome/.test(a.textContent ?? ""))).toBe(true);
    expect(nome).toHaveValue("Cobrador");
    expect(within(dlg).getByLabelText("Comando que o script executa")).toHaveValue("./c.sh");
    expect(within(dlg).getByRole("button", { name: "Criar e ativar" })).toBeEnabled(); // dá para corrigir e tentar de novo
    expect(api.estadoFuncionario).not.toHaveBeenCalled();
  });

  it("400 de corpo inválido (sem campo) vai para o aviso geral", async () => {
    const api = apiFalsa({ criarFuncionario: vi.fn(async () => { throw new ApiError(400, "corpo_invalido", "corpo JSON inválido: campo desconhecido"); }) });
    monta(api);
    const dlg = await abrirNovo();
    await userEvent.type(within(dlg).getByLabelText("Nome"), "X");
    await userEvent.type(within(dlg).getByLabelText("Comando que o script executa"), "./c.sh");
    await userEvent.type(within(dlg).getByLabelText("Pasta de trabalho"), "/tmp");
    await userEvent.click(within(dlg).getByRole("button", { name: "Criar e ativar" }));
    expect(await within(dlg).findByText(/campo desconhecido/)).toBeInTheDocument();
  });

  it("criou mas não conseguiu ativar: o agente abre como rascunho com o aviso", async () => {
    const api = apiFalsa({ estadoFuncionario: vi.fn(async () => { throw new ApiError(500, "interno", "falha interna do daemon"); }) });
    monta(api);
    const dlg = await abrirNovo();
    await userEvent.type(within(dlg).getByLabelText("Nome"), "Cobrador");
    await userEvent.type(within(dlg).getByLabelText("Comando que o script executa"), "./c.sh");
    await userEvent.type(within(dlg).getByLabelText("Pasta de trabalho"), "/tmp");
    await userEvent.click(within(dlg).getByRole("button", { name: "Criar e ativar" }));
    expect(await screen.findByText(/Criado como rascunho, mas não consegui ativar/)).toBeInTheDocument();
  });

  it("editar sem mexer em nada avisa 'Nada mudou' e não chama o daemon", async () => {
    const api = apiFalsa();
    monta(api, { lista: [funcionario()] });
    await userEvent.click(screen.getByRole("button", { name: "Cobrador" }));
    await userEvent.click(screen.getByRole("button", { name: "Editar" }));
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Salvar" }));
    expect(await screen.findByText("Nada mudou para salvar.")).toBeInTheDocument();
    expect(api.editarFuncionario).not.toHaveBeenCalled();
  });

  it("erro 422 ao editar cai no campo (agenda) e o formulário continua aberto", async () => {
    const api = apiFalsa({ editarFuncionario: vi.fn(async () => { throw new ApiError(422, "invalido", 'agenda "x": precisa de 5 campos'); }) });
    monta(api, { lista: [funcionario()] });
    await userEvent.click(screen.getByRole("button", { name: "Cobrador" }));
    await userEvent.click(screen.getByRole("button", { name: "Editar" }));
    const dlg = screen.getByRole("dialog");
    await userEvent.click(within(dlg).getByRole("button", { name: /Escrever o cron à mão/ }));
    const cron = within(dlg).getByLabelText(/Cron \(minuto/);
    await userEvent.clear(cron);
    await userEvent.type(cron, "0 9 * * *");
    await userEvent.click(within(dlg).getByRole("button", { name: "Salvar" }));
    await waitFor(() => expect(cron).toHaveAttribute("aria-invalid", "true"));
    expect(within(dlg).getByText(/precisa de 5 campos/)).toBeInTheDocument();
  });
});

describe("agenda amigável no formulário", () => {
  it("escolher 'Dias úteis' mostra a frase e a prévia, e manda o cron certo", async () => {
    const api = apiFalsa();
    monta(api);
    const dlg = await abrirNovo();
    await userEvent.type(within(dlg).getByLabelText("Nome"), "Agendado");
    await userEvent.type(within(dlg).getByLabelText("Comando que o script executa"), "./c.sh");
    await userEvent.type(within(dlg).getByLabelText("Pasta de trabalho"), "/tmp");
    await userEvent.selectOptions(within(dlg).getByLabelText("Quando roda"), "uteis");
    fireEvent.change(within(dlg).getByLabelText("Horário"), { target: { value: "07:30" } });
    expect(within(dlg).getByTestId("agenda-previa")).toHaveTextContent(/dias úteis às 7h30\. Próximas: .*\d\d:\d\d/);
    await userEvent.click(within(dlg).getByRole("button", { name: "Criar e ativar" }));
    await waitFor(() => expect(api.criarFuncionario).toHaveBeenCalled());
    expect(chamadasCriar(api)[0]![0]).toMatchObject({ agenda_cron: "30 7 * * 1-5" });
  });

  it("'Dias da semana' sem nenhum dia marcado não deixa criar", async () => {
    const api = apiFalsa();
    monta(api);
    const dlg = await abrirNovo();
    await userEvent.type(within(dlg).getByLabelText("Nome"), "Semanal");
    await userEvent.type(within(dlg).getByLabelText("Comando que o script executa"), "./c.sh");
    await userEvent.type(within(dlg).getByLabelText("Pasta de trabalho"), "/tmp");
    await userEvent.selectOptions(within(dlg).getByLabelText("Quando roda"), "semana");
    await userEvent.click(within(dlg).getByRole("button", { name: "seg" })); // tira a segunda, que vem marcada
    await userEvent.click(within(dlg).getByRole("button", { name: "Criar e ativar" }));
    expect(within(dlg).getByText("Escolha pelo menos um dia da semana.")).toBeInTheDocument();
    expect(api.criarFuncionario).not.toHaveBeenCalled();
  });

  it("modo avançado: cron inválido avisa na hora da prévia; volta ao amigável quando o cron é desenhável", async () => {
    monta(apiFalsa());
    const dlg = await abrirNovo();
    await userEvent.click(within(dlg).getByRole("button", { name: /Escrever o cron à mão/ }));
    const cron = within(dlg).getByLabelText(/Cron \(minuto/);
    expect(cron).toHaveValue("0 8 * * *"); // abre com o que a escolha amigável gerava
    await userEvent.clear(cron);
    await userEvent.type(cron, "*/10 * * * *");
    expect(within(dlg).getByRole("button", { name: /Voltar para a agenda amigável/ })).toBeDisabled(); // não tem forma amigável
    await userEvent.clear(cron);
    await userEvent.type(cron, "0 9 * * 1");
    await userEvent.click(within(dlg).getByRole("button", { name: /Voltar para a agenda amigável/ }));
    expect(within(dlg).getByLabelText("Quando roda")).toHaveValue("semana");
  });

  it("sem agenda: a prévia explica que só roda manualmente", async () => {
    monta(apiFalsa());
    const dlg = await abrirNovo();
    await userEvent.selectOptions(within(dlg).getByLabelText("Quando roda"), "nenhuma");
    expect(within(dlg).getByTestId("agenda-previa")).toHaveTextContent(/só roda quando você usar Executar agora/);
  });
});

describe("ações do detalhe", () => {
  async function abre(api: FuncionariosApi, f = funcionario()) {
    monta(api, { lista: [f] });
    await userEvent.click(screen.getByRole("button", { name: f.nome }));
  }

  it("rascunho: Ativar e Testar existem, Executar agora não (o daemon só roda rascunho em teste)", async () => {
    const api = apiFalsa();
    await abre(api, funcionario({ estado: "rascunho" }));
    expect(screen.queryByRole("button", { name: "Executar agora" })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Testar" }));
    await waitFor(() => expect(api.executarFuncionario).toHaveBeenCalledWith("f1", expect.any(String), true));
    expect(await screen.findByText(/Teste iniciado/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Ativar" }));
    await waitFor(() => expect(api.estadoFuncionario).toHaveBeenCalledWith("f1", "ativo"));
  });

  it("pausar e retomar", async () => {
    const api = apiFalsa({ estadoFuncionario: vi.fn(async (id: string, estado: string) => funcionario({ id, estado: estado as "pausado" })) });
    await abre(api);
    await userEvent.click(screen.getByRole("button", { name: "Pausar" }));
    await waitFor(() => expect(api.estadoFuncionario).toHaveBeenCalledWith("f1", "pausado"));
    expect(await screen.findByText(/Pausado: não roda até você retomar/)).toBeInTheDocument();
  });

  it("pausado mostra Retomar", async () => {
    await abre(apiFalsa(), funcionario({ estado: "pausado" }));
    expect(screen.getByRole("button", { name: "Retomar" })).toBeInTheDocument();
  });

  it("Executar agora: o botão fica ocupado até o daemon responder (sem clique duplo) e mostra a confirmação", async () => {
    let solta: (v: unknown) => void = () => undefined;
    const api = apiFalsa({ executarFuncionario: vi.fn(() => new Promise((r) => { solta = r; })) });
    await abre(api);
    const b = screen.getByRole("button", { name: "Executar agora" });
    await userEvent.click(b);
    expect(b).toBeDisabled();
    expect(b).toHaveAttribute("aria-busy", "true");
    solta(execucao());
    expect(await screen.findByText(/Execução iniciada/)).toBeInTheDocument();
    expect(b).toBeEnabled();
  });

  it("aposentar avisa que é definitivo e só vale com o nome digitado; cancelar não chama o daemon", async () => {
    const api = apiFalsa();
    await abre(api);
    await userEvent.click(screen.getByRole("button", { name: "Aposentar" }));
    const dlg = screen.getByRole("dialog");
    expect(within(dlg).getByText(/não dá para desfazer/i)).toBeInTheDocument();
    await userEvent.click(within(dlg).getByRole("button", { name: "Cancelar" }));
    expect(api.estadoFuncionario).not.toHaveBeenCalled();
  });

  it("o detalhe mostra o bonequinho do agente", async () => {
    await abre(apiFalsa(), { ...funcionario(), avatar: "coruja", cor: "wait" } as ReturnType<typeof funcionario>);
    const av = within(screen.getByRole("region", { name: /Agente Cobrador/ })).getByTestId("avatar-funcionario");
    expect(av).toHaveAttribute("data-avatar", "coruja");
    expect(av).toHaveAttribute("data-cor", "wait");
  });
});
