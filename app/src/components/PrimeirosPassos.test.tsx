import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { SetupItem, SetupReport } from "@contrato/types";
import { PrimeirosPassos, type PrimeirosPassosProps } from "./PrimeirosPassos";

vi.mock("./ContasView", () => ({
  ContasView: (q: { aoMudar?: () => void; aoCarregar?: (c: unknown[]) => void }) => (
    <div data-testid="contas-view">
      <button onClick={() => q.aoMudar?.()}>mock-adicionou</button>
      <button onClick={() => q.aoCarregar?.([{ provider: "openai" }])}>mock-tem-codex</button>
    </div>
  ),
}));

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

describe("Primeiros passos: conta detectada (plano 197)", () => {
  const detectada = { provider: "anthropic", name: "Claude", path: "~/.claude", login: "logged_in", registered: false } as const;

  it("oferece 'Usar esta conta', cadastra a pasta padrão sem dir e relê o diagnóstico", async () => {
    const chamadas: { url: string; body: unknown }[] = [];
    vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
      chamadas.push({ url: String(url), body: JSON.parse(String(init.body)) });
      return new Response(JSON.stringify({ id: "claude", name: "Claude", provider: "anthropic" }), { status: 201, headers: { "Content-Type": "application/json" } });
    }));
    const reler = vi.fn(async () => undefined);
    render(<PrimeirosPassos {...props({ reler, relatorio: rel(item("daemon", "ok", { essencial: true }), item("agente", "ok", { essencial: true }), item("conta", "falta", { essencial: true, sugestoes: [detectada] })) })} />);
    await userEvent.click(within(screen.getByTestId("detectada-anthropic")).getByRole("button", { name: "Usar esta conta" }));
    expect(chamadas).toHaveLength(1);
    expect(chamadas[0].url).toContain("/v1/accounts");
    expect(chamadas[0].body).toEqual({ name: "Claude", provider: "claude" });
    expect(reler).toHaveBeenCalled();
  });

  it("sem sugestão não aparece botão; com a conta já ok também não", () => {
    render(<PrimeirosPassos {...props({ relatorio: rel(item("daemon", "ok", { essencial: true }), item("agente", "ok", { essencial: true }), item("conta", "ok", { essencial: true, sugestoes: [detectada] })) })} />);
    expect(screen.queryByRole("button", { name: "Usar esta conta" })).toBeNull();
  });

  it("plano 240: ao adicionar uma conta, o diagnóstico é relido na hora (sem esperar os 10 s)", async () => {
    const reler = vi.fn(async () => undefined);
    render(<PrimeirosPassos {...props({ reler })} />);
    reler.mockClear();
    await userEvent.setup().click(screen.getByRole("button", { name: "mock-adicionou" }));
    expect(reler).toHaveBeenCalledTimes(1);
  });

  it("plano 240: Codex desligado, instalado e com conta Codex explica e oferece Ligar", async () => {
    const u = userEvent.setup();
    render(<PrimeirosPassos {...props({ relatorio: rel(...essenciais(), item("codex", "ok")) })} />);
    expect(screen.queryByTestId("codex-desligado")).toBeNull(); // sem conta Codex não oferece
    await u.click(screen.getByRole("button", { name: "mock-tem-codex" }));
    const caixa = await screen.findByTestId("codex-desligado");
    expect(caixa).toHaveTextContent("ainda não oferece o Codex");
    await u.click(within(caixa).getByRole("button", { name: "Ligar" }));
    expect(screen.getByTestId("opc-codex")).not.toHaveAttribute("data-estado", "desligado");
    expect(screen.queryByTestId("codex-desligado")).toBeNull();
  });
});

describe("Primeiros passos: chave do repouso (plano 276)", () => {
  const resp = (status: number, corpo: unknown) => new Response(JSON.stringify(corpo), { status, headers: { "content-type": "application/json" } });
  const repouso = { ligado: true, rodando: false, ativas: 0 };

  it("PATCH falhando mostra o erro em linguagem comum perto da chave", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        if (String(url).includes("/v1/awake/repouso")) return resp(200, repouso);
        if (init?.method === "PATCH") return resp(500, { error: { code: "interno", message: "falha ao gravar" } });
        return resp(200, { versao: 3, itens: [] });
      }),
    );
    render(<PrimeirosPassos {...props()} />);
    await userEvent.click(screen.getByRole("switch", { name: "Ligar: Manter o Mac acordado no trabalho" }));
    expect(await screen.findByTestId("repouso-erro")).toHaveTextContent(/Não consegui mudar “Manter o Mac acordado”.*falha ao gravar/);
  });

  it("409 relê o estado e avisa que a configuração mudou", async () => {
    const f = vi.fn(async (url: string, init?: RequestInit) => {
      if (String(url).includes("/v1/awake/repouso")) return resp(200, repouso);
      if (init?.method === "PATCH") return resp(409, { error: { code: "conflito", message: "versão velha" } });
      return resp(200, { versao: 3, itens: [] });
    });
    vi.stubGlobal("fetch", f);
    render(<PrimeirosPassos {...props()} />);
    await userEvent.click(screen.getByRole("switch", { name: "Ligar: Manter o Mac acordado no trabalho" }));
    expect(await screen.findByTestId("repouso-erro")).toHaveTextContent("A configuração mudou em outro lugar");
    expect(await screen.findByTestId("repouso-estado")).toBeInTheDocument();
  });
});
