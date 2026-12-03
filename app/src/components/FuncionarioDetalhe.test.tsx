import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Funcionario } from "@contrato/types";
import { execucao, funcionario } from "@/test/funcionarioFixtures";
import { FuncionarioDetalhe, type FuncionariosApi } from "./FuncionarioDetalhe";
import { alertaTeto, duracaoExec, encurtarCaminho, previaTexto } from "./funcionarios/detalhe";
import type { MetricaAgente } from "./agentes/tipos";

type Fn = ReturnType<typeof vi.fn>;

function apiFalsa(extra: Partial<Record<keyof FuncionariosApi, unknown>> = {}) {
  return {
    execucoesFuncionario: vi.fn(async () => ({ execucoes: [execucao()] })),
    execucaoFuncionario: vi.fn(async (id: string) => ({ ...execucao({ id }), entrega: `# Entrega de ${id}\n\n- **3** boletos vencidos` })),
    executarFuncionario: vi.fn(async () => execucao({ estado: "rodando" })),
    estadoFuncionario: vi.fn(async (id: string, estado: string) => funcionario({ id, estado: estado as "ativo" })),
    editarFuncionario: vi.fn(async () => funcionario()),
    esquecerEstadoFuncionario: vi.fn(async () => undefined),
    cadernoFuncionario: vi.fn(async () => ({ itens: [], notas: "", cursor: "linha-42" })),
    notasFuncionario: vi.fn(async () => undefined),
    conversarFuncionario: vi.fn(async () => ({ session_id: "s1" })),
    listAccounts: vi.fn(async () => []),
    ...extra,
  } as unknown as FuncionariosApi & Record<string, Fn>;
}

function monta(f: Funcionario, api = apiFalsa(), extra: { metrica?: MetricaAgente; celular?: boolean } = {}) {
  const props = { f, api, tick: 0, onVoltar: vi.fn(), onAtualizado: vi.fn(), onReload: vi.fn(), ...extra };
  render(<FuncionarioDetalhe {...props} />);
  return props;
}

const analista = (extra: Partial<Funcionario> = {}) =>
  funcionario({ tipo: "analista", modelo: "claude-sonnet-5-5", teto_execucao_usd: 0.25, teto_dia_usd: 0, teto_mes_usd: 0, ...extra });

afterEach(() => vi.restoreAllMocks());

describe("detalhe do agente: alerta de teto", () => {
  it("analista sem teto do mês alerta e 'Definir teto' abre o Editar com o foco no teto do mês", async () => {
    monta(analista());
    const alerta = screen.getByTestId("alerta-teto");
    expect(alerta).toHaveTextContent("Sem teto do mês.");
    await userEvent.click(within(alerta).getByRole("button", { name: "Definir teto" }));
    const dlg = await screen.findByRole("dialog", { name: /Editar Cobrador/ });
    await waitFor(() => expect(within(dlg).getByLabelText("Teto por mês (US$, opcional)")).toHaveFocus());
  });

  it("analista sem teto por execução alerta mesmo com teto do mês", () => {
    monta(analista({ teto_execucao_usd: 0, teto_mes_usd: 10 }));
    expect(screen.getByTestId("alerta-teto")).toHaveTextContent("Sem teto por execução.");
  });

  it("script sem teto não alerta (não usa IA) e o custo diz isso", () => {
    monta(funcionario({ tipo: "script", teto_execucao_usd: 0, teto_dia_usd: 0, teto_mes_usd: 0 }));
    expect(screen.queryByTestId("alerta-teto")).toBeNull();
    expect(screen.getByTestId("topo-custo")).toHaveTextContent("Sem custo");
  });

  it("analista com teto do dia ou do mês não alerta", () => {
    expect(alertaTeto(analista({ teto_mes_usd: 10 }))).toBeNull();
    expect(alertaTeto(analista({ teto_dia_usd: 1 }))).toBeNull();
    expect(alertaTeto(analista({ estado: "aposentado" }))).toBeNull();
  });

  it("celular mostra o alerta, mas sem o botão (lá não se edita)", () => {
    monta(analista(), apiFalsa(), { celular: true });
    expect(screen.getByTestId("alerta-teto")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Definir teto" })).toBeNull();
  });
});

describe("detalhe do agente: topo", () => {
  it("última execução sem novidade mostra o estado e a prévia da última entrega (anterior), sem markdown cru", async () => {
    const api = apiFalsa({
      execucoesFuncionario: vi.fn(async () => ({
        execucoes: [
          execucao({ id: "e3", estado: "sem_novidade", gatilho: "manual", iniciou_em: "2026-12-02T00:44:00Z", terminou_em: "2026-12-02T00:44:38Z" }),
          execucao({ id: "e2", estado: "entregue", iniciou_em: "2026-12-01T00:00:00Z", terminou_em: "2026-12-01T00:00:41Z" }),
        ],
      })),
    });
    monta(funcionario(), api);
    const topo = await screen.findByRole("region", { name: "Último resultado" });
    expect(await within(topo).findByTestId("topo-ultimo-estado")).toHaveTextContent("sem novidade");
    expect(topo).toHaveTextContent("manual · levou 38 s");
    expect(topo).toHaveTextContent("Última entrega");
    expect(await within(topo).findByTestId("topo-previa")).toHaveTextContent("Entrega de e2 · 3 boletos vencidos");
    expect(api.execucaoFuncionario).toHaveBeenCalledWith("e2");
    await userEvent.click(within(topo).getByRole("button", { name: "Ver entrega completa" }));
    expect(within(topo).getByRole("heading", { name: "Entrega de e2" })).toBeInTheDocument();
  });

  it("próxima execução, custo da última e saúde pelas métricas", async () => {
    const metrica: MetricaAgente = { funcionario_id: "f1", execucoes: 10, custo_usd: 1.4, taxa_sucesso: 0.8, duracao_mediana_s: 40, duracao_p95_s: 90, serie: Array.from({ length: 14 }, (_, i) => ({ dia: `2026-11-${10 + i}`, custo_usd: 0.1, total: 1, por_estado: {} })) };
    monta(analista({ teto_mes_usd: 10 }), apiFalsa(), { metrica });
    expect(screen.getByTestId("topo-proxima")).toHaveTextContent("seg a sex, 8h");
    await waitFor(() => expect(screen.getByTestId("topo-custo")).toHaveTextContent("US$ 0,12 na última"));
    expect(screen.getByTestId("topo-custo")).toHaveTextContent("US$ 1,40 em 14 dias · teto US$ 0,25/execução e US$ 10,00/mês");
    expect(screen.getByTestId("topo-saude")).toHaveTextContent("80% ok");
    expect(screen.getByTestId("topo-saude")).toHaveTextContent("10 execuções · mediana 40 s");
  });

  it("falhas seguidas aparecem na saúde, antes da taxa", () => {
    monta(funcionario({ falhas_seguidas: 3 }));
    expect(screen.getByTestId("topo-saude")).toHaveTextContent("3 falhas seguidas");
  });

  it("pausado diz que não roda", () => {
    monta(funcionario({ estado: "pausado" }));
    expect(screen.getByTestId("topo-proxima")).toHaveTextContent("Pausado");
  });
});

describe("detalhe do agente: detalhes técnicos", () => {
  it("ficam recolhidos, mostram a pasta pessoal como ~ e Copiar copia o caminho completo", async () => {
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    monta(funcionario({ comando_coleta: "/Users/dono/Projetos/radar/coletar.sh --todas", pasta: "/Users/dono/Projetos/radar" }));
    const det = screen.getByTestId("detalhes-tecnicos");
    expect(det).not.toHaveAttribute("open");
    expect(det).toHaveTextContent("~/Projetos/radar/coletar.sh --todas");
    expect(det).not.toHaveTextContent("/Users/dono");
    await userEvent.click(within(det).getByText("Detalhes técnicos"));
    expect(det).toHaveAttribute("open");
    await userEvent.click(within(det).getByRole("button", { name: "Copiar pasta de trabalho" }));
    expect(writeText).toHaveBeenCalledWith("/Users/dono/Projetos/radar");
    expect(await within(det).findByText("Copiado")).toBeInTheDocument();
  });

  it("comando e pasta não aparecem fora dos detalhes técnicos", () => {
    monta(funcionario({ comando_coleta: "./coleta-unica.sh" }));
    expect(screen.getAllByText("./coleta-unica.sh")).toHaveLength(1);
    expect(screen.getByTestId("detalhes-tecnicos")).toContainElement(screen.getByText("./coleta-unica.sh"));
  });
});

describe("detalhe do agente: zona de perigo", () => {
  it("esquecer onde parou: cancelar não chama o daemon; confirmar chama e recarrega o caderno", async () => {
    const api = apiFalsa();
    monta(funcionario(), api);
    const perigo = screen.getByRole("region", { name: "Zona de perigo" });
    const botao = await within(perigo).findByRole("button", { name: "Esquecer onde parou" });
    await waitFor(() => expect(botao).toBeEnabled());
    await userEvent.click(botao);
    const dlg = screen.getByRole("dialog");
    expect(dlg).toHaveTextContent("linha-42");
    await userEvent.click(within(dlg).getByRole("button", { name: "Cancelar" }));
    expect(api.esquecerEstadoFuncionario).not.toHaveBeenCalled();
    await userEvent.click(botao);
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Esquecer" }));
    await waitFor(() => expect(api.esquecerEstadoFuncionario).toHaveBeenCalledWith("f1"));
    await waitFor(() => expect(api.cadernoFuncionario).toHaveBeenCalledTimes(2));
    expect(await screen.findByText(/recomeça do início/)).toBeInTheDocument();
  });

  it("esquecer fica desabilitado quando não há nada guardado", async () => {
    const api = apiFalsa({ cadernoFuncionario: vi.fn(async () => ({ itens: [], notas: "", cursor: "" })) });
    monta(funcionario(), api);
    const perigo = screen.getByRole("region", { name: "Zona de perigo" });
    await waitFor(() => expect(api.cadernoFuncionario).toHaveBeenCalled());
    expect(within(perigo).getByRole("button", { name: "Esquecer onde parou" })).toBeDisabled();
    expect(perigo).toHaveTextContent("Nada guardado ainda.");
  });

  it("aposentar só existe na zona de perigo e pede o nome; o erro do daemon aparece e não fecha", async () => {
    const api = apiFalsa({ estadoFuncionario: vi.fn(async () => { throw new Error("daemon recusou"); }) });
    const props = monta(funcionario(), api);
    expect(screen.getAllByRole("button", { name: "Aposentar" })).toHaveLength(1);
    await userEvent.click(within(screen.getByRole("region", { name: "Zona de perigo" })).getByRole("button", { name: "Aposentar" }));
    const dlg = screen.getByRole("dialog");
    await userEvent.type(within(dlg).getByRole("textbox"), "Cobrador");
    await userEvent.click(within(dlg).getByRole("button", { name: "Aposentar" }));
    expect(await within(dlg).findByText("daemon recusou")).toBeInTheDocument();
    expect(props.onVoltar).not.toHaveBeenCalled();
  });

  it("aposentado não mostra zona de perigo nem ações", () => {
    monta(funcionario({ estado: "aposentado" }));
    expect(screen.queryByRole("region", { name: "Zona de perigo" })).toBeNull();
    for (const nome of ["Executar agora", "Testar", "Editar"]) expect(screen.queryByRole("button", { name: nome })).toBeNull();
  });
});

describe("detalhe do agente: hierarquia", () => {
  it("só Executar agora é a ação cheia; Testar fica discreto e explica o que muda", () => {
    monta(funcionario());
    const executar = screen.getByRole("button", { name: "Executar agora" });
    const testar = screen.getByRole("button", { name: "Testar" });
    expect(executar.className).toContain("bg-primary");
    expect(testar.className).not.toContain("bg-primary");
    expect(testar).toHaveAttribute("title", expect.stringMatching(/não dispara agentes encadeados/));
  });

  it("no rascunho, Testar é a ação cheia", () => {
    monta(funcionario({ estado: "rascunho" }));
    expect(screen.getByRole("button", { name: "Testar" }).className).toContain("bg-primary");
  });
});

describe("detalhe do agente: histórico", () => {
  it("cada linha mostra gatilho em palavras, duração, custo e o motivo da falha", async () => {
    const api = apiFalsa({
      execucoesFuncionario: vi.fn(async () => ({
        execucoes: [
          execucao({ id: "e2", gatilho: "recuperacao", iniciou_em: "2026-11-30T11:00:00Z", terminou_em: "2026-11-30T11:04:10Z", custo_usd: 0.37 }),
          execucao({ id: "e1", estado: "falhou_definitiva", gatilho: "agenda", motivo: "connection refused", custo_usd: 0 }),
        ],
      })),
    });
    monta(funcionario(), api);
    const hist = await screen.findByRole("region", { name: "Histórico" });
    const linhas = await within(hist).findAllByRole("listitem");
    expect(linhas[0]).toHaveTextContent("Recuperação · 4 min");
    expect(linhas[0]).toHaveTextContent("US$ 0,37");
    expect(linhas[1]).toHaveTextContent("connection refused");
    expect(linhas[1]).not.toHaveTextContent("US$");
  });

  it("vazio explica e oferece executar pela primeira vez", async () => {
    const api = apiFalsa({ execucoesFuncionario: vi.fn(async () => ({ execucoes: [] })) });
    monta(funcionario(), api);
    const hist = await screen.findByRole("region", { name: "Histórico" });
    expect(await within(hist).findByText(/Ainda não rodou\. Ele roda sozinho na agenda/)).toBeInTheDocument();
    await userEvent.click(within(hist).getByRole("button", { name: "Executar pela primeira vez" }));
    await waitFor(() => expect(api.executarFuncionario).toHaveBeenCalledWith("f1", expect.any(String), false));
  });

  it("vazio no rascunho oferece o primeiro teste", async () => {
    const api = apiFalsa({ execucoesFuncionario: vi.fn(async () => ({ execucoes: [] })) });
    monta(funcionario({ estado: "rascunho" }), api);
    const hist = await screen.findByRole("region", { name: "Histórico" });
    await userEvent.click(await within(hist).findByRole("button", { name: "Fazer o primeiro teste" }));
    await waitFor(() => expect(api.executarFuncionario).toHaveBeenCalledWith("f1", expect.any(String), true));
  });
});

describe("detalhe do agente: caderno", () => {
  it("o campo só aparece ao escrever; salvar manda as notas e volta ao texto", async () => {
    const api = apiFalsa();
    monta(funcionario(), api);
    const cad = screen.getByRole("region", { name: "Caderno" });
    expect(within(cad).queryByRole("textbox")).toBeNull();
    await userEvent.click(await within(cad).findByRole("button", { name: "Escrever nota" }));
    await userEvent.type(within(cad).getByRole("textbox"), "ignorar boletos do CNPJ X");
    await userEvent.click(within(cad).getByRole("button", { name: "Salvar notas" }));
    await waitFor(() => expect(api.notasFuncionario).toHaveBeenCalledWith("f1", "ignorar boletos do CNPJ X"));
    expect(within(cad).queryByRole("textbox")).toBeNull();
    expect(within(cad).getByTestId("notas")).toHaveTextContent("ignorar boletos do CNPJ X");
    expect(within(cad).getByRole("button", { name: "Editar notas" })).toBeInTheDocument();
  });

  it("erro ao salvar mantém o que foi digitado", async () => {
    const api = apiFalsa({ notasFuncionario: vi.fn(async () => { throw new Error("notas acima de 2 KB"); }) });
    monta(funcionario(), api);
    const cad = screen.getByRole("region", { name: "Caderno" });
    await userEvent.click(await within(cad).findByRole("button", { name: "Escrever nota" }));
    await userEvent.type(within(cad).getByRole("textbox"), "texto");
    await userEvent.click(within(cad).getByRole("button", { name: "Salvar notas" }));
    expect(await within(cad).findByText("notas acima de 2 KB")).toBeInTheDocument();
    expect(within(cad).getByRole("textbox")).toHaveValue("texto");
  });

  it("mostra as 3 últimas anotações e 'Ver todas' abre o resto", async () => {
    const itens = Array.from({ length: 5 }, (_, i) => ({ id: `c${i}`, criado_em: "2026-11-30T11:00:00Z", origem: "execucao" as const, texto: `anotação ${i}` }));
    monta(funcionario(), apiFalsa({ cadernoFuncionario: vi.fn(async () => ({ itens, notas: "", cursor: "" })) }));
    const cad = screen.getByRole("region", { name: "Caderno" });
    expect(await within(cad).findAllByRole("listitem")).toHaveLength(3);
    await userEvent.click(within(cad).getByRole("button", { name: "Ver todas (5)" }));
    expect(within(cad).getAllByRole("listitem")).toHaveLength(5);
  });
});

describe("detalhe do agente: utilitários", () => {
  it("encurtarCaminho troca só a pasta pessoal, em qualquer ponto do comando", () => {
    expect(encurtarCaminho("/Users/dono/x/y.sh")).toBe("~/x/y.sh");
    expect(encurtarCaminho("/home/dono")).toBe("~");
    expect(encurtarCaminho("bash /Users/dono/a.sh --saida='/Users/dono/b'")).toBe("bash ~/a.sh --saida='~/b'");
    expect(encurtarCaminho("/tmp/Users/dono/x")).toBe("/tmp/Users/dono/x");
    expect(encurtarCaminho("./coleta.sh")).toBe("./coleta.sh");
  });

  it("duracaoExec: segundos, minutos e horas; vazio sem término", () => {
    expect(duracaoExec({ iniciou_em: "2026-01-01T00:00:00Z", terminou_em: "2026-01-01T00:00:38Z" })).toBe("38 s");
    expect(duracaoExec({ iniciou_em: "2026-01-01T00:00:00Z", terminou_em: "2026-01-01T00:04:10Z" })).toBe("4 min");
    expect(duracaoExec({ iniciou_em: "2026-01-01T00:00:00Z", terminou_em: "2026-01-01T01:05:00Z" })).toBe("1 h 05 min");
    expect(duracaoExec({ iniciou_em: "2026-01-01T00:00:00Z" })).toBe("");
  });

  it("previaTexto tira a marcação e corta longo", () => {
    expect(previaTexto("# Título\n\n- **um** [link](http://x)\n```\ncodigo\n```")).toBe("Título · um link");
    expect(previaTexto("a".repeat(400), 10)).toBe("aaaaaaaaa…");
    // Lista não pode virar uma frase só ("3 editais novos Prefeitura de Itajaí…").
    expect(previaTexto("# 3 editais novos\n\n- Itajaí: TI\n- SESC SC: eventos\n")).toBe("3 editais novos · Itajaí: TI · SESC SC: eventos");
  });
});
