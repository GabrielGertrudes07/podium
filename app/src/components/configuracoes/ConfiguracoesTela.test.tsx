import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ArtifactsProvider } from "../artifacts/ArtifactsProvider";
import { ConfiguracoesTela } from "./ConfiguracoesTela";
import { instalarDaemonFalso, type DaemonFalso } from "./fixtures";
import type { DaemonConfig } from "@/lib/api";

const cfg: DaemonConfig = { addr: "http://127.0.0.1:7420", token: "tok" };
const tela = { fase: "desligada" as const, erro: "", ligado: false };

function montar(extra: Partial<Parameters<typeof ConfiguracoesTela>[0]> = {}) {
  const onTema = vi.fn();
  const onTela = vi.fn();
  const onSalvarConexao = vi.fn();
  const r = render(
    <ArtifactsProvider>
      <ConfiguracoesTela cfg={cfg} tema="sistema" onTema={onTema} tela={tela} onTela={onTela} projetos={[]} onSalvarConexao={onSalvarConexao} {...extra} />
    </ArtifactsProvider>,
  );
  return { ...r, onTema, onTela, onSalvarConexao };
}

const secao = async (nome: string) => userEvent.click(await within(screen.getByRole("navigation", { name: "Seções de configuração" })).findByRole("button", { name: nome }));
const ajuste = (id: string) => document.querySelector(`[data-ajuste="${id}"]`) as HTMLElement | null;

let d: DaemonFalso;
beforeEach(() => {
  d = instalarDaemonFalso();
});
afterEach(() => vi.unstubAllGlobals());

describe("tela de Configurações: anatomia e gravação inline", () => {
  it("cada ajuste traz explicação, Efeito, Custo ou risco, padrão e quando vale; bool grava na hora e marca Alterado", async () => {
    montar();
    await secao("Sessões");
    const a = await waitFor(() => {
      const x = ajuste("sessoes.retomada_auto");
      expect(x).not.toBeNull();
      return x!;
    });
    expect(within(a).getByText("Retoma a sessão que o daemon derrubou.")).toBeInTheDocument();
    expect(within(a).getByText("Efeito:")).toBeInTheDocument();
    expect(within(a).getByText("Custo ou risco:")).toBeInTheDocument();
    expect(within(a).getByText(/Padrão: Ligado · Vale na hora/)).toBeInTheDocument();
    expect(screen.queryByTestId("alterado-sessoes.retomada_auto")).toBeNull();
    await userEvent.click(within(a).getByRole("switch", { name: /Retomada automática/ }));
    await waitFor(() => expect(d.patches).toEqual([{ versao: 1, valores: { "sessoes.retomada_auto": false } }]));
    expect(await screen.findByTestId("alterado-sessoes.retomada_auto")).toHaveTextContent("Alterado");
    expect(within(ajuste("sessoes.retomada_auto")!).getByRole("switch")).toHaveAttribute("aria-checked", "false");
  });

  it("número fora do limite mostra o erro em português e não grava; o valor digitado bom grava", async () => {
    montar();
    await secao("Sessões");
    const campo = await screen.findByRole("textbox", { name: /Teto de contexto/ });
    await userEvent.clear(campo);
    await userEvent.type(campo, "50000{Enter}");
    expect(await screen.findByText("O mínimo é 100 mil tokens.")).toBeInTheDocument();
    expect(d.patches).toHaveLength(0);
    await userEvent.clear(campo);
    await userEvent.type(campo, "200000{Enter}");
    await waitFor(() => expect(d.patches).toEqual([{ versao: 1, valores: { "sessoes.teto_contexto": 200000 } }]));
  });

  it("recusa do daemon (400) mostra o erro naquele ajuste e mantém o valor anterior", async () => {
    d.recusa = { chave: "sessoes.teto_contexto", erro: "Acima do que o plano da conta permite." };
    montar();
    await secao("Sessões");
    const campo = await screen.findByRole("textbox", { name: /Teto de contexto/ });
    await userEvent.clear(campo);
    await userEvent.type(campo, "300000{Enter}");
    const a = ajuste("sessoes.teto_contexto")!;
    expect(await within(a).findByRole("alert")).toHaveTextContent("Acima do que o plano da conta permite.");
    expect(screen.queryByTestId("alterado-sessoes.teto_contexto")).toBeNull();
  });

  it("Voltar ao padrão grava null; travado por variável de ambiente fica sem controle", async () => {
    d.valores["sessoes.retomada_auto"] = { valor: false, origem: "instalacao" };
    d.valores["sistema.repouso_automatico"] = { valor: false, origem: "ambiente" };
    montar();
    await secao("Sessões");
    await userEvent.click(await screen.findByRole("button", { name: "Voltar ao padrão" }));
    await waitFor(() => expect(d.patches).toEqual([{ versao: 1, valores: { "sessoes.retomada_auto": null } }]));
    await secao("Sistema");
    const rep = await waitFor(() => ajuste("sistema.repouso_automatico")!.querySelector('[data-testid="travado-sistema.repouso_automatico"]')!.closest("section")!);
    expect(within(rep).getByTestId("travado-sistema.repouso_automatico")).toHaveTextContent("PODIUM_REPOUSO");
    expect(within(rep).getByRole("switch")).toBeDisabled();
  });
});

describe("tela de Configurações: contraste em camadas (plano 280)", () => {
  it("cabeçalho, coluna de seções, conteúdo e cada ajuste têm superfícies distintas, com borda e cantos arredondados", async () => {
    montar();
    await secao("Sessões");
    const cab = screen.getByTestId("config-cabecalho");
    const nav = screen.getByTestId("config-secoes");
    const conteudo = screen.getByTestId("config-conteudo");
    const cartao = ajuste("sessoes.retomada_auto")!;
    expect(cab.className).toContain("bg-superficie-2");
    expect(nav.className).toContain("bg-superficie-1");
    expect(conteudo.className).toContain("bg-superficie-1");
    expect(cartao.className).toContain("bg-superficie-2");
    for (const el of [cab, nav, conteudo, cartao]) {
      expect(el.className).toContain("border-border");
      expect(el.className).toContain("rounded-2xl");
    }
    // seção ativa: tom + negrito + marca lateral (nunca só cor) e campo arredondado
    expect(within(nav).getByRole("button", { name: "Sessões" }).className).toContain("bg-superficie-3");
    expect(screen.getByRole("searchbox").className).toContain("rounded-full");
    expect(screen.getByRole("textbox", { name: /Teto de contexto/ }).className).toContain("rounded-full");
  });
});

describe("conflito 409 e desfazer", () => {
  it("409: oferece Usar o novo e Manter o meu; Manter o meu regrava com a versão nova", async () => {
    d.conflitoCom = { chave: "sessoes.teto_contexto", valor: 120000 };
    montar();
    await secao("Sessões");
    const campo = await screen.findByRole("textbox", { name: /Teto de contexto/ });
    await userEvent.clear(campo);
    await userEvent.type(campo, "200000{Enter}");
    const faixa = await screen.findByTestId("config-conflito");
    expect(faixa).toHaveTextContent("mudou em outro dispositivo");
    expect(faixa).toHaveTextContent("agora: 120 mil tokens");
    expect(faixa).toHaveTextContent("você tentou: 200 mil tokens");
    await userEvent.click(within(faixa).getByRole("button", { name: "Manter o meu" }));
    await waitFor(() => expect(d.patches.at(-1)).toEqual({ versao: 2, valores: { "sessoes.teto_contexto": 200000 } }));
    await waitFor(() => expect(screen.queryByTestId("config-conflito")).toBeNull());
  });

  it("409: Usar o novo adota o valor do outro dispositivo e não grava nada", async () => {
    d.conflitoCom = { chave: "sessoes.teto_contexto", valor: 120000 };
    montar();
    await secao("Sessões");
    const campo = await screen.findByRole("textbox", { name: /Teto de contexto/ });
    await userEvent.clear(campo);
    await userEvent.type(campo, "200000{Enter}");
    await userEvent.click(within(await screen.findByTestId("config-conflito")).getByRole("button", { name: "Usar o novo" }));
    await waitFor(() => expect(screen.queryByTestId("config-conflito")).toBeNull());
    await waitFor(() => expect(screen.getByRole("textbox", { name: /Teto de contexto/ })).toHaveValue("120000"));
    expect(d.patches).toHaveLength(1);
  });

  it("depois de gravar aparece 'Desfazer' por 8 s e desfazer chama a rota do lote", async () => {
    montar();
    await secao("Sessões");
    await userEvent.click(await screen.findByRole("switch", { name: /Retomada automática/ }));
    const barra = await screen.findByTestId("config-desfazer");
    expect(barra).toHaveAttribute("role", "status");
    expect(barra).toHaveTextContent("Retomada automática: Ligado → Desligado");
    await userEvent.click(within(barra).getByRole("button", { name: "Desfazer" }));
    await waitFor(() => expect(d.desfeitos).toEqual(["/v1/config/historico/lote-2/desfazer"]));
    expect(screen.queryByTestId("config-desfazer")).toBeNull();
  });
});

describe("busca, avançado, escopo e estados", () => {
  it("modo simples esconde o avançado, mas a busca acha e marca como Avançado", async () => {
    montar();
    await secao("Sessões");
    await screen.findByRole("switch", { name: /Retomada automática/ });
    expect(ajuste("sessoes.tolerancia_orcamento")).toBeNull();
    await userEvent.type(screen.getByRole("searchbox"), "tolerancia");
    const a = await waitFor(() => ajuste("sessoes.tolerancia_orcamento")!);
    expect(within(a).getByText("Avançado")).toBeInTheDocument();
    expect(screen.getByText("1 ajuste encontrado")).toBeInTheDocument();
  });

  it("⌘F foca a busca; busca sem resultado oferece mostrar avançadas (só se estiver desligado)", async () => {
    montar();
    await screen.findByRole("button", { name: "Sessões" });
    fireEvent.keyDown(document, { key: "f", metaKey: true });
    expect(screen.getByRole("searchbox")).toHaveFocus();
    await userEvent.type(screen.getByRole("searchbox"), "xyzxyz");
    expect(screen.getByText(/Nenhum ajuste com “xyzxyz”/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "mostrar opções avançadas" }));
    expect(screen.queryByRole("button", { name: "mostrar opções avançadas" })).toBeNull();
    expect(localStorage.getItem("podium.config.avancado")).toBe("1");
  });

  it("Mostrar opções avançadas revela o ajuste avançado na seção e lembra a escolha", async () => {
    const { unmount } = montar();
    await secao("Sessões");
    await screen.findByRole("switch", { name: /Retomada automática/ });
    await userEvent.click(screen.getByRole("switch", { name: "Mostrar opções avançadas" }));
    await waitFor(() => expect(ajuste("sessoes.tolerancia_orcamento")).not.toBeNull());
    unmount();
    montar();
    expect(screen.getByRole("switch", { name: "Mostrar opções avançadas" })).toHaveAttribute("aria-checked", "true");
  });

  it("escopo por projeto: a seção Projeto só aparece com projeto escolhido e a leitura/gravação leva o projeto", async () => {
    montar({ projetos: ["/Users/x/Projetos/podium"] });
    await screen.findByRole("button", { name: "Sessões" });
    expect(screen.queryByRole("button", { name: "Projeto" })).toBeNull();
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Escopo" }), "/Users/x/Projetos/podium");
    await secao("Projeto");
    const campo = await screen.findByRole("textbox", { name: /Comando de verificação/ });
    await userEvent.type(campo, "make test{Enter}");
    await waitFor(() => expect(d.patches).toEqual([{ versao: 1, projeto: "/Users/x/Projetos/podium", valores: { "projeto.comando_verificacao": "make test" } }]));
  });

  it("com projeto escolhido, chave só-instalação não manda `projeto` no PATCH", async () => {
    montar({ projetos: ["/Users/x/Projetos/podium"] });
    await screen.findByRole("button", { name: "Sessões" });
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Escopo" }), "/Users/x/Projetos/podium");
    await secao("Sistema");
    await userEvent.click(await screen.findByRole("switch", { name: /Manter o Mac acordado no trabalho/ }));
    await waitFor(() => expect(d.patches.length).toBe(1));
    expect(d.patches[0]).not.toHaveProperty("projeto");
    expect(d.patches[0].valores).toEqual({ "sistema.repouso_automatico": false });
  });

  it("carregando: esqueleto, sem spinner de tela cheia", async () => {
    montar();
    expect(screen.getByTestId("config-esqueleto")).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByTestId("config-esqueleto")).toBeNull());
  });

  it("daemon fora do ar: faixa com Tentar de novo, ajustes do dispositivo seguem valendo", async () => {
    d.foraDoAr = true;
    const { onTema } = montar();
    const faixa = await screen.findByTestId("config-fora-do-ar");
    expect(faixa).toHaveTextContent("Não consegui falar com o Podium");
    await secao("Aparência");
    await userEvent.click(screen.getByRole("radio", { name: "Escuro" }));
    expect(onTema).toHaveBeenCalledWith("escuro");
    d.foraDoAr = false;
    await userEvent.click(within(faixa).getByRole("button", { name: "Tentar de novo" }));
    await waitFor(() => expect(screen.queryByTestId("config-fora-do-ar")).toBeNull());
  });

  it("Sistema: repouso automático mostra 'rodando agora'", async () => {
    montar();
    await secao("Sistema");
    expect(await screen.findByTestId("repouso-estado")).toHaveTextContent("Rodando agora: 2 agentes seguram o Mac acordado.");
  });
});

describe("inventário: nenhuma opção do painel Preferências nem do Settings se perdeu", () => {
  it("cada opção antiga continua acessível pela tela, com o mesmo id de ajuste", async () => {
    const ponte = {
      editoresInstalados: vi.fn().mockResolvedValue(["code"]),
      abrirNoEditor: vi.fn(),
      abrirAoIniciar: vi.fn().mockResolvedValue({ suportado: true, ligado: false }),
    };
    (window as unknown as { podium: unknown }).podium = ponte;
    d.valores = {};
    montar();
    const secoes = ["Geral", "Aparência", "Notificações", "Sessões", "Automação", "Sistema"];
    const achados = new Set<string>();
    // O avançado entra no inventário também.
    await userEvent.click(await screen.findByRole("switch", { name: "Mostrar opções avançadas" }));
    for (const nome of secoes) {
      await secao(nome);
      await act(async () => {});
      await waitFor(() => expect(document.querySelectorAll("[data-ajuste]").length).toBeGreaterThan(0));
      document.querySelectorAll("[data-ajuste]").forEach((el) => achados.add(el.getAttribute("data-ajuste")!));
    }
    const esperados = [
      "dispositivo:tema",
      "dispositivo:avisos",
      "dispositivo:abrir-previa-sozinha",
      "dispositivo:editor",
      "dispositivo:abrir-ao-iniciar",
      "dispositivo:tela-acesa",
      "dispositivo:conexao", // endereço e token do Settings.tsx
      "sessoes.retomada_auto",
      "sessoes.orquestracao_auto",
      "sessoes.busca_ferramentas_papeis",
      "automacao.reiniciar_ocioso",
      "automacao.trocar_conta",
      "automacao.via_rapida",
      "sistema.repouso_automatico",
    ];
    for (const id of esperados) expect(achados, id).toContain(id);
    delete (window as unknown as { podium?: unknown }).podium;
  });

  it("conexão com o daemon: endereço e token continuam editáveis e salvam", async () => {
    const { onSalvarConexao } = montar();
    await secao("Sistema");
    const end = await screen.findByLabelText("Endereço");
    await userEvent.clear(end);
    await userEvent.type(end, "http://127.0.0.1:7499");
    await userEvent.click(screen.getByRole("button", { name: "Conectar" }));
    expect(onSalvarConexao).toHaveBeenCalledWith({ addr: "http://127.0.0.1:7499", token: "tok" });
  });
});
