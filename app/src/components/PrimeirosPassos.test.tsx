import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { SetupItem, SetupReport } from "@contrato/types";
import { PrimeirosPassos, type PrimeirosPassosProps } from "./PrimeirosPassos";

vi.mock("./ContasView", () => ({ ContasView: () => <div data-testid="contas-view" /> }));

const item = (id: string, estado: SetupItem["estado"], extra: Partial<SetupItem> = {}): SetupItem => ({ id, titulo: id, estado, essencial: false, mensagem: `msg ${id}`, ...extra });
const essenciais = (estado: SetupItem["estado"] = "ok") => [item("daemon", estado, { essencial: true }), item("agente", estado, { essencial: true }), item("conta", estado, { essencial: true })];
const rel = (...items: SetupItem[]): SetupReport => ({ items, essencial_ok: items.every((i) => !i.essencial || i.estado === "ok") });

const props = (over: Partial<PrimeirosPassosProps> = {}): PrimeirosPassosProps => ({
  cfg: { addr: "http://127.0.0.1:7420", token: "t" },
  relatorio: rel(...essenciais()),
  fase: "ok",
  mensagem: "",
  lendo: false,
  reler: vi.fn(async () => undefined),
  cap: null,
  onCap: vi.fn(),
  tela: { fase: "desligada", erro: "", ligado: false },
  onTela: vi.fn(),
  onConcluir: vi.fn(),
  ...over,
});

beforeEach(() => localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

describe("Primeiros passos: bloqueio do essencial", () => {
  it("com o essencial faltando, Concluir fica desabilitado, não há como pular e a tela diz o que falta", () => {
    render(<PrimeirosPassos {...props({ relatorio: rel(item("daemon", "ok", { essencial: true }), item("agente", "falta", { essencial: true, titulo: "Um agente instalado" }), item("conta", "falta", { essencial: true, titulo: "Uma conta logada" })) })} />);
    expect(screen.getByRole("button", { name: "Concluir" })).toBeDisabled();
    expect(screen.queryByRole("button", { name: /pular/i })).toBeNull();
    expect(screen.getByTestId("faltam")).toHaveTextContent("Um agente instalado · Uma conta logada");
    expect(screen.getByTestId("item-agente")).toHaveTextContent("falta"); // estado em texto, não só cor
  });

  it("essencial ok: Concluir habilita e fecha", async () => {
    const onConcluir = vi.fn();
    render(<PrimeirosPassos {...props({ onConcluir })} />);
    const b = screen.getByRole("button", { name: "Concluir" });
    expect(b).toBeEnabled();
    await userEvent.click(b);
    expect(onConcluir).toHaveBeenCalled();
  });

  it("embute a lista de contas na etapa 2", () => {
    render(<PrimeirosPassos {...props()} />);
    expect(within(screen.getByTestId("etapa-contas")).getByTestId("contas-view")).toBeInTheDocument();
  });

  it("mostra o comando de instalação com botão Copiar", async () => {
    const writeText = vi.fn(async () => undefined);
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    render(<PrimeirosPassos {...props({ relatorio: rel(item("daemon", "ok", { essencial: true }), item("agente", "falta", { essencial: true, acao: { tipo: "comando", valor: "npm i -g algo", rotulo: "Instalar" } }), item("conta", "ok", { essencial: true })) })} />);
    expect(screen.getByText("npm i -g algo")).toBeInTheDocument();
    await userEvent.click(screen.getAllByRole("button", { name: "Copiar" })[0]);
    expect(writeText).toHaveBeenCalledWith("npm i -g algo");
  });

  it("Verificar de novo relê o diagnóstico", async () => {
    const reler = vi.fn(async () => undefined);
    render(<PrimeirosPassos {...props({ reler })} />);
    await userEvent.click(screen.getAllByRole("button", { name: "Verificar de novo" })[0]);
    expect(reler).toHaveBeenCalledTimes(1);
  });
});

describe("Primeiros passos: opcionais com chave", () => {
  const ligar = async (nome: string) => userEvent.click(screen.getByRole("switch", { name: `Ligar: ${nome}` }));

  it("desligados não exigem nada: Concluir segue habilitado mesmo com tudo faltando", () => {
    render(<PrimeirosPassos {...props({ relatorio: rel(...essenciais(), item("git", "falta"), item("gh", "falta"), item("gh_login", "falta")) })} />);
    expect(screen.getByRole("button", { name: "Concluir" })).toBeEnabled();
  });

  it("opcional ligado sem verificação trava o Concluir; verificado destrava; desligar também destrava", async () => {
    const p = props({ relatorio: rel(...essenciais(), item("git", "ok"), item("gh", "ok"), item("gh_login", "falta")) });
    const { rerender } = render(<PrimeirosPassos {...p} />);
    await ligar("PRs e estado do git");
    expect(screen.getByRole("button", { name: "Concluir" })).toBeDisabled();
    expect(screen.getByTestId("rodape-status")).toHaveTextContent("Falta verificar: PRs e estado do git");
    expect(screen.getByTestId("opc-prs")).toHaveAttribute("data-estado", "pendente");
    // a pessoa fez `gh auth login` e releu: vira pronto
    rerender(<PrimeirosPassos {...p} relatorio={rel(...essenciais(), item("git", "ok"), item("gh", "ok"), item("gh_login", "ok"))} />);
    expect(screen.getByTestId("opc-prs")).toHaveAttribute("data-estado", "pronto");
    expect(screen.getByRole("button", { name: "Concluir" })).toBeEnabled();
    // desligar de novo
    rerender(<PrimeirosPassos {...p} />);
    await ligar("PRs e estado do git");
    expect(screen.getByRole("button", { name: "Concluir" })).toBeEnabled();
  });

  it("a escolha fica salva nas preferências do app", async () => {
    render(<PrimeirosPassos {...props()} />);
    await ligar("Codex");
    expect(JSON.parse(localStorage.getItem("podium.primeiros_passos")!).ligados.codex).toBe(true);
  });

  it("cota: Testar acesso pede a leitura com keychain=1", async () => {
    const reler = vi.fn(async () => undefined);
    render(<PrimeirosPassos {...props({ reler, relatorio: rel(...essenciais(), item("keychain:a", "desconhecido", { titulo: "Keychain · a" })) })} />);
    await ligar("Cota de 5 h e 7 d");
    await userEvent.click(screen.getByRole("button", { name: "Testar acesso" }));
    expect(reler).toHaveBeenCalledWith({ keychain: true });
  });

  it("pastas protegidas: manda a pasta digitada e mostra o acesso negado", async () => {
    const reler = vi.fn(async () => undefined);
    render(<PrimeirosPassos {...props({ reler, relatorio: rel(...essenciais(), item("pasta", "negado", { mensagem: "O macOS negou o acesso." })) })} />);
    await ligar("Pastas protegidas");
    expect(screen.getByTestId("item-pasta")).toHaveTextContent("negado pelo macOS");
    await userEvent.type(screen.getByLabelText("Pasta a testar"), "~/Documents");
    await userEvent.click(screen.getByRole("button", { name: "Testar acesso" }));
    expect(reler).toHaveBeenCalledWith({ pasta: "~/Documents" });
    expect(screen.getByRole("button", { name: "Concluir" })).toBeDisabled();
  });

  it("celular: só vale depois de confirmar", async () => {
    render(<PrimeirosPassos {...props()} />);
    await ligar("Celular");
    expect(screen.getByRole("button", { name: "Concluir" })).toBeDisabled();
    await userEvent.click(screen.getByRole("checkbox"));
    expect(screen.getByRole("button", { name: "Concluir" })).toBeEnabled();
  });

  it("tela acesa: a chave liga no daemon pelo hook do app", async () => {
    const onTela = vi.fn();
    render(<PrimeirosPassos {...props({ onTela })} />);
    await ligar("Tela acesa");
    expect(onTela).toHaveBeenCalledWith(true);
  });

  it("teto sem padrão: ligar exige um valor; valor inválido é recusado; salvar grava via onCap", async () => {
    const onCap = vi.fn();
    render(<PrimeirosPassos {...props({ onCap })} />);
    expect(screen.queryByLabelText("Teto diário (US$)")).toBeNull();
    await ligar("Teto de gasto diário");
    expect(screen.getByRole("button", { name: "Concluir" })).toBeDisabled(); // ligado sem valor
    const campo = screen.getByLabelText("Teto diário (US$)");
    expect(campo).toHaveValue(""); // nenhum US$ 600 pré-preenchido
    await userEvent.type(campo, "abc");
    await userEvent.click(screen.getByRole("button", { name: "Salvar teto" }));
    expect(screen.getByRole("alert")).toHaveTextContent("maior que zero");
    expect(onCap).not.toHaveBeenCalled();
    await userEvent.clear(campo);
    await userEvent.type(campo, "50");
    await userEvent.click(screen.getByRole("button", { name: "Salvar teto" }));
    expect(onCap).toHaveBeenCalledWith("50");
  });

  it("teto já configurado aparece ligado e pronto", () => {
    render(<PrimeirosPassos {...props({ cap: 80 })} />);
    expect(screen.getByTestId("opc-teto")).toHaveAttribute("data-estado", "pronto");
    expect(screen.getByLabelText("Teto diário (US$)")).toHaveValue("80");
  });

  it("abrir Ajustes do macOS usa a ponte do Electron com a URL da lista", async () => {
    const abrirAjuste = vi.fn(async () => ({ ok: true as const }));
    vi.stubGlobal("podium", { getConfig: vi.fn(), setConfig: vi.fn(), abrirAjuste });
    (window as unknown as { podium: unknown }).podium = { getConfig: vi.fn(), setConfig: vi.fn(), abrirAjuste };
    const url = "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles";
    render(<PrimeirosPassos {...props({ relatorio: rel(...essenciais(), item("pasta", "negado", { acao: { tipo: "url", valor: url, rotulo: "Abrir Acesso Total ao Disco" } })) })} />);
    await userEvent.click(screen.getByRole("switch", { name: "Ligar: Pastas protegidas" }));
    fireEvent.click(screen.getByRole("button", { name: "Abrir Acesso Total ao Disco" }));
    expect(abrirAjuste).toHaveBeenCalledWith(url);
    delete (window as unknown as { podium?: unknown }).podium;
  });
});

describe("Primeiros passos: sem diagnóstico (revisão Opus)", () => {
  it("daemon antigo (404) ou token sem acesso: a tela aberta à mão tem saída", async () => {
    const onConcluir = vi.fn();
    render(<PrimeirosPassos {...props({ relatorio: null, fase: "indisponivel", onConcluir })} />);
    expect(screen.getByText(/não oferece o diagnóstico/)).toBeInTheDocument();
    const b = screen.getByRole("button", { name: "Concluir" });
    expect(b).toBeEnabled();
    await userEvent.click(b);
    expect(onConcluir).toHaveBeenCalled();
  });

  it("enquanto ainda carrega o diagnóstico, não deixa fechar", () => {
    render(<PrimeirosPassos {...props({ relatorio: null, fase: "carregando" })} />);
    expect(screen.getByRole("button", { name: "Concluir" })).toBeDisabled();
  });
});
