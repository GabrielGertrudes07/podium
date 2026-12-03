import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Account, AccountLoginFlow, AccountSuggestion } from "@contrato/types";
import { conta, sess } from "@/test/fixtures";
import { limparContas } from "@/lib/accountsCache";
import { ContasView } from "./ContasView";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };

interface Chamada {
  method: string;
  path: string;
  body: unknown;
  chave?: string;
}

let contas: Account[];
let chamadas: Chamada[];
let sugestoes: AccountSuggestion[];
let sessoesVivas: ReturnType<typeof sess>[];
let falha: { status: number; code: string; message: string } | null;
/** Login pelo daemon (plano 72), por conta; semLogin = daemon antigo, sem a rota (404). */
let logins: Record<string, AccountLoginFlow>;
let semRotaDeLogin: boolean;

function erro(status: number, code: string, message: string) {
  return new Response(JSON.stringify({ error: { code, message } }), { status });
}

// Daemon de mentira com estado: o que o app cadastra aparece na próxima leitura, como no real (sem reiniciar).
beforeEach(() => {
  limparContas();
  chamadas = [];
  sugestoes = [];
  sessoesVivas = [];
  falha = null;
  logins = {};
  semRotaDeLogin = false;
  contas = [conta({ id: "principal", name: "Principal" })];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = new URL(String(url));
      const method = init?.method ?? "GET";
      const body = init?.body ? JSON.parse(String(init.body)) : undefined;
      chamadas.push({ method, path: u.pathname, body, chave: (init?.headers as Record<string, string> | undefined)?.["Idempotency-Key"] });
      if (u.pathname === "/v1/accounts/sugestoes") return new Response(JSON.stringify({ items: sugestoes }), { status: 200 });
      if (u.pathname === "/v1/fs/complete") return new Response(JSON.stringify({ dir: "/home/g", prefix: "", items: [], truncated: false, valid: true, resolved: "/home/g" }), { status: 200 });
      if (u.pathname === "/v1/sessions" && method === "GET") return new Response(JSON.stringify({ items: sessoesVivas }), { status: 200 });
      if (u.pathname === "/v1/sessions" && method === "POST") return new Response(JSON.stringify(sess({ id: "sessao-login", account: body.account })), { status: 201 });
      if (u.pathname === "/v1/accounts" && method === "GET") return new Response(JSON.stringify({ items: contas }), { status: 200 });
      const login = u.pathname.match(/^\/v1\/accounts\/([^/]+)\/login(\/code)?$/);
      if (login) {
        if (semRotaDeLogin) return erro(404, "not_found", "rota");
        const id = login[1];
        const c = contas.find((x) => x.id === id)!;
        const atual = logins[id];
        if (login[2]) {
          logins[id] = body.code.endsWith("ok") ? { ...atual, state: "ok" } : { ...atual, state: "failed", message: "That code wasn't accepted." };
        } else if (method === "POST" && atual?.state !== "waiting") {
          logins[id] = { account: id, state: "waiting", url: `https://claude.ai/oauth/authorize?conta=${id}`, accepts_code: c.provider !== "openai" };
        } else if (method === "DELETE" && atual?.state === "waiting") {
          logins[id] = { ...atual, state: "canceled" };
        } else if (method === "GET" && atual?.state === "waiting" && !atual.accepts_code) {
          logins[id] = { ...atual, state: "ok" }; // Codex: o navegador terminou
          return new Response(JSON.stringify(atual), { status: 200 });
        }
        return new Response(JSON.stringify(logins[id]), { status: method === "POST" && !login[2] ? 202 : 200 });
      }
      if (falha && method !== "GET") return erro(falha.status, falha.code, falha.message);
      if (u.pathname === "/v1/accounts" && method === "POST") {
        const nova = conta({ id: String(body.name).toLowerCase(), name: body.name, provider: body.provider === "codex" ? "openai" : "anthropic", login: "logged_out", folder: body.own_folder ? "own" : body.dir ? "custom" : "default" });
        contas = [...contas, nova];
        return new Response(JSON.stringify(nova), { status: 201 });
      }
      const id = decodeURIComponent(u.pathname.split("/")[3] ?? "");
      if (method === "PATCH") {
        contas = contas.map((c) => (c.id === id ? { ...c, ...(body.name !== undefined ? { name: body.name } : {}), ...(body.no_automation !== undefined ? { no_automation: body.no_automation } : {}) } : c));
        return new Response(JSON.stringify(contas.find((c) => c.id === id)), { status: 200 });
      }
      if (method === "DELETE") {
        contas = contas.filter((c) => c.id !== id);
        return new Response(null, { status: 204 });
      }
      return erro(404, "not_found", "rota");
    }),
  );
});
afterEach(() => vi.unstubAllGlobals());

const cartao = (nome: string) => screen.findByRole("listitem", { name: `Conta ${nome}` });
const escritas = () => chamadas.filter((c) => c.method !== "GET" && c.path.startsWith("/v1/accounts"));

describe("aba Contas: troca automática por cota (plano 108)", () => {
  it("vem ligada; desligar manda só no_automation (sem renomear) e o cartão passa a dizer «não»", async () => {
    render(<ContasView cfg={cfg} />);
    const c = await cartao("Principal");
    const chave = within(c).getByRole("switch", { name: /receber sessões de outra conta sem cota: sim/i });
    expect(chave).toHaveAttribute("aria-checked", "true");
    await userEvent.click(chave);
    await waitFor(() => expect(within(c).getByRole("switch")).toHaveAttribute("aria-checked", "false"));
    expect(escritas()).toEqual([{ method: "PATCH", path: "/v1/accounts/principal", body: { no_automation: true }, chave: undefined }]);
    expect(within(c).getByTestId("troca-auto")).toHaveTextContent("não");
  });
});

describe("aba Contas: estado do login", () => {
  it("'sem login' é um selo próprio e não se confunde com a cota 'sem dado'", async () => {
    contas = [
      conta({ id: "novo", name: "Novo", login: "logged_out", window_5h: { used_pct: 0, resets_at: "1970-01-01T00:00:00Z" }, window_7d: { used_pct: 0, resets_at: "1970-01-01T00:00:00Z" } }),
      conta({ id: "ok", name: "Ok", login: "logged_in" }),
      conta({ id: "duvida", name: "Duvida", login: "unknown" }),
    ];
    render(<ContasView cfg={cfg} />);
    const novo = await cartao("Novo");
    expect(within(novo).getByTestId("login")).toHaveTextContent("Sem login");
    expect(within(novo).getByTestId("janela-5 h")).toHaveTextContent("sem dado");
    expect(within(await cartao("Ok")).getByTestId("login")).toHaveTextContent("Com login");
    expect(within(await cartao("Ok")).getByTestId("janela-5 h")).not.toHaveTextContent("sem dado");
    expect(within(await cartao("Duvida")).getByTestId("login")).toHaveTextContent("Login não verificado");
  });

  it("plano 79 (D): Login e Pasta ficam em «Detalhes» (recolhido); logada vira «Entrar de novo», sem login pede «Fazer login» e mostra o aviso fora do Detalhes", async () => {
    contas = [conta({ id: "ok", name: "Ok", login: "logged_in", folder: "own" }), conta({ id: "novo", name: "Novo", login: "logged_out" })];
    render(<ContasView cfg={cfg} />);
    const ok = await cartao("Ok");
    const det = within(ok).getByTestId("detalhes-conta") as HTMLDetailsElement;
    expect(det.open).toBe(false); // recolhido por padrão
    expect(within(det).getByText("Login")).toBeInTheDocument();
    expect(within(det).getByTestId("login")).toHaveTextContent("Com login");
    expect(within(det).getByText("Pasta própria do Podium")).toBeInTheDocument();
    expect(det.querySelector("summary")).toHaveTextContent("Detalhes");
    expect(within(ok).getByRole("button", { name: "Entrar de novo" })).toBeInTheDocument();
    expect(within(ok).queryByRole("button", { name: "Fazer login" })).toBeNull();
    const novo = await cartao("Novo");
    expect(within(novo).getByRole("button", { name: "Fazer login" })).toBeInTheDocument();
    expect(within(novo).getByTestId("login").closest("details")).toBeNull(); // o aviso de ação não fica escondido
  });

  it("mostra de onde vêm os dados do agente", async () => {
    contas = [conta({ id: "a", name: "A", folder: "default" }), conta({ id: "b", name: "B", folder: "own" }), conta({ id: "c", name: "C", folder: "custom" })];
    render(<ContasView cfg={cfg} />);
    expect(await cartao("A")).toHaveTextContent("Pasta padrão do agente");
    expect(await cartao("B")).toHaveTextContent("Pasta própria do Podium");
    expect(await cartao("C")).toHaveTextContent("Outra pasta");
  });
});

describe("aba Contas: adicionar", () => {
  it("cadastra com pasta própria, mostra a conta sem reiniciar e avisa que falta o login", async () => {
    const u = userEvent.setup();
    render(<ContasView cfg={cfg} />);
    await cartao("Principal");
    await u.click(screen.getByRole("button", { name: "Adicionar conta" }));
    const dlg = await screen.findByRole("dialog", { name: "Adicionar conta" });
    expect(within(dlg).getByRole("button", { name: "Adicionar conta" })).toBeDisabled();
    expect(dlg).toHaveTextContent("Para continuar, dê um nome à conta.");
    await u.type(within(dlg).getByLabelText("Nome da conta"), "Trabalho");
    await u.click(within(dlg).getByRole("button", { name: "Adicionar conta" }));
    expect(await cartao("Trabalho")).toBeInTheDocument();
    expect(escritas()).toMatchObject([{ method: "POST", path: "/v1/accounts", body: { name: "Trabalho", provider: "claude", own_folder: true } }]);
    expect(screen.getByRole("status")).toHaveTextContent("Conta Trabalho adicionada. Falta o login");
    expect(within(await cartao("Trabalho")).getByTestId("login")).toHaveTextContent("Sem login");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("Codex e outra pasta: manda provider codex e o caminho; sem caminho o botão fica travado", async () => {
    const u = userEvent.setup();
    render(<ContasView cfg={cfg} />);
    await cartao("Principal");
    await u.click(screen.getByRole("button", { name: "Adicionar conta" }));
    const dlg = await screen.findByRole("dialog", { name: "Adicionar conta" });
    await u.click(within(dlg).getByRole("radio", { name: "Codex" }));
    await u.type(within(dlg).getByLabelText("Nome da conta"), "Codex 2");
    await u.click(within(dlg).getByRole("radio", { name: /Outra pasta/ }));
    expect(within(dlg).getByRole("button", { name: "Adicionar conta" })).toBeDisabled();
    await u.type(within(dlg).getByLabelText("Caminho da pasta"), "~/.codex-2");
    await u.click(within(dlg).getByRole("button", { name: "Adicionar conta" }));
    await cartao("Codex 2");
    expect(escritas()[0].body).toEqual({ name: "Codex 2", provider: "codex", dir: "~/.codex-2" });
  });

  it("a pasta padrão de um agente que já tem conta nela fica desabilitada, com o motivo escrito", async () => {
    const u = userEvent.setup();
    render(<ContasView cfg={cfg} />);
    await cartao("Principal");
    await u.click(screen.getByRole("button", { name: "Adicionar conta" }));
    const dlg = await screen.findByRole("dialog", { name: "Adicionar conta" });
    const padrao = within(dlg).getByRole("radio", { name: /Pasta padrão do Claude Code/ });
    expect(padrao).toBeDisabled();
    expect(padrao).toHaveTextContent("Já usada pela conta Principal.");
    await u.click(within(dlg).getByRole("radio", { name: "Codex" })); // o Codex não tem conta na pasta padrão
    expect(within(dlg).getByRole("radio", { name: /Pasta padrão do Codex/ })).toBeEnabled();
  });

  it("erro do daemon (nome repetido) aparece dentro do diálogo e nada é fechado", async () => {
    falha = { status: 409, code: "conflict", message: "já existe uma conta chamada \"Principal\"" };
    const u = userEvent.setup();
    render(<ContasView cfg={cfg} />);
    await cartao("Principal");
    await u.click(screen.getByRole("button", { name: "Adicionar conta" }));
    const dlg = await screen.findByRole("dialog", { name: "Adicionar conta" });
    await u.type(within(dlg).getByLabelText("Nome da conta"), "Principal");
    await u.click(within(dlg).getByRole("button", { name: "Adicionar conta" }));
    expect(await within(dlg).findByRole("alert")).toHaveTextContent("já existe uma conta chamada");
    expect(within(dlg).getByRole("button", { name: "Adicionar conta" })).toBeEnabled();
  });

  it("sugestão detectada só preenche o formulário: nada é cadastrado sem o clique em Adicionar", async () => {
    sugestoes = [
      { provider: "openai", name: "Codex", path: "~/.codex", login: "logged_in", registered: false },
      { provider: "anthropic", name: "Claude", path: "~/.claude", login: "logged_in", registered: true },
    ];
    const u = userEvent.setup();
    render(<ContasView cfg={cfg} />);
    await cartao("Principal");
    await u.click(screen.getByRole("button", { name: "Adicionar conta" }));
    const dlg = await screen.findByRole("dialog", { name: "Adicionar conta" });
    expect(within(dlg).queryByRole("button", { name: "Usar Claude" })).not.toBeInTheDocument(); // já cadastrada
    expect(within(dlg).getByText(/· logado/)).toBeInTheDocument(); // plano 240: estado de login da sugestão
    await u.click(await within(dlg).findByRole("button", { name: "Usar Codex" }));
    expect(escritas()).toEqual([]);
    expect(within(dlg).getByLabelText("Nome da conta")).toHaveValue("Codex");
    expect(within(dlg).getByRole("radio", { name: "Codex" })).toHaveAttribute("aria-checked", "true");
    await u.click(within(dlg).getByRole("button", { name: "Adicionar conta" }));
    await cartao("Codex");
    expect(escritas()[0].body).toEqual({ name: "Codex", provider: "codex" });
  });

  it("sem nenhuma conta, a aba oferece Adicionar conta no lugar da lista", async () => {
    contas = [];
    render(<ContasView cfg={cfg} />);
    expect(await screen.findByText(/Nenhuma conta cadastrada/)).toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: "Adicionar conta" })).toHaveLength(1);
  });
});

describe("aba Contas: renomear e remover", () => {
  it("renomeia: PATCH com o novo nome e o cartão mostra o nome novo", async () => {
    const u = userEvent.setup();
    render(<ContasView cfg={cfg} />);
    await u.click(within(await cartao("Principal")).getByRole("button", { name: "Renomear" }));
    const dlg = await screen.findByRole("dialog", { name: "Renomear conta" });
    const salvar = within(dlg).getByRole("button", { name: "Salvar" });
    expect(salvar).toBeDisabled(); // nome igual ao atual
    const campo = within(dlg).getByLabelText("Novo nome");
    await u.clear(campo);
    await u.type(campo, "Pessoal");
    await u.click(salvar);
    expect(await cartao("Pessoal")).toBeInTheDocument();
    expect(escritas()).toEqual([{ method: "PATCH", path: "/v1/accounts/principal", body: { name: "Pessoal" } }]);
  });

  it("remover pede confirmação (cancelar não remove) e só então chama DELETE", async () => {
    const u = userEvent.setup();
    render(<ContasView cfg={cfg} />);
    await u.click(within(await cartao("Principal")).getByRole("button", { name: "Remover" }));
    let dlg = await screen.findByRole("dialog", { name: "Remover a conta Principal?" });
    expect(dlg).toHaveTextContent("não é apagada");
    await u.click(within(dlg).getByRole("button", { name: "Cancelar" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(escritas()).toEqual([]);
    await u.click(within(await cartao("Principal")).getByRole("button", { name: "Remover" }));
    dlg = await screen.findByRole("dialog", { name: "Remover a conta Principal?" });
    await u.click(within(dlg).getByRole("button", { name: "Remover conta" }));
    await waitFor(() => expect(screen.queryByRole("listitem", { name: "Conta Principal" })).not.toBeInTheDocument());
    expect(escritas()).toEqual([{ method: "DELETE", path: "/v1/accounts/principal", body: undefined }]);
    expect(screen.getByRole("status")).toHaveTextContent("Conta Principal removida.");
  });

  it("conta com sessão viva: Remover fica desabilitado e o cartão explica o porquê", async () => {
    contas = [conta({ id: "principal", name: "Principal", live_sessions: 2 })];
    render(<ContasView cfg={cfg} />);
    const c = await cartao("Principal");
    expect(within(c).getByRole("button", { name: "Remover" })).toBeDisabled();
    const chip = within(c).getByTestId("sessoes-vivas");
    expect(chip).toHaveTextContent("2 sessões vivas");
    expect(within(c).getByRole("button", { name: "Remover" })).toHaveAttribute("aria-describedby", chip.id);
    expect(within(c).getByRole("button", { name: "Remover" })).toHaveAttribute("title", "Encerre as sessões vivas antes de remover");
    expect(c).not.toHaveTextContent("encerre antes de remover");
  });

  it("o daemon ainda recusa (sessão abriu no meio): o erro 409 aparece no diálogo de confirmação", async () => {
    falha = { status: 409, code: "conflict", message: "a conta \"Principal\" tem 1 sessão(ões) viva(s): encerre antes de remover" };
    const u = userEvent.setup();
    render(<ContasView cfg={cfg} />);
    await u.click(within(await cartao("Principal")).getByRole("button", { name: "Remover" }));
    const dlg = await screen.findByRole("dialog", { name: "Remover a conta Principal?" });
    await u.click(within(dlg).getByRole("button", { name: "Remover conta" }));
    expect(await within(dlg).findByRole("alert")).toHaveTextContent("encerre antes de remover");
    expect(screen.getByRole("listitem", { name: "Conta Principal" })).toBeInTheDocument();
  });
});

describe("aba Contas: Fazer login pela tela (plano 72)", () => {
  const loginPosts = () => chamadas.filter((c) => c.path.endsWith("/login") && c.method === "POST");

  it("Claude: o daemon começa o login oficial, a janela mostra o link e recebe o código; deu certo, fecha e avisa (nenhuma sessão é aberta)", async () => {
    contas = [conta({ id: "cl", name: "Cl", provider: "anthropic", login: "logged_out" })];
    const u = userEvent.setup();
    render(<ContasView cfg={cfg} />);
    await u.click(within(await cartao("Cl")).getByRole("button", { name: "Fazer login" }));
    const dlg = await screen.findByRole("dialog", { name: "Fazer login: Cl" });
    expect(await within(dlg).findByTestId("login-url")).toHaveTextContent("https://claude.ai/oauth/authorize?conta=cl");
    expect(within(dlg).getByRole("button", { name: "Enviar código" })).toBeDisabled();
    await u.type(within(dlg).getByLabelText("Código mostrado no navegador"), "abc#ok");
    await u.click(within(dlg).getByRole("button", { name: "Enviar código" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(screen.getByRole("status")).toHaveTextContent("Login de Cl feito.");
    expect(chamadas.find((c) => c.path === "/v1/accounts/cl/login/code")?.body).toEqual({ code: "abc#ok" });
    expect(chamadas.some((c) => c.path === "/v1/sessions" && c.method === "POST")).toBe(false);
  });

  it("código recusado: diz o motivo e «Tentar de novo» começa outro login", async () => {
    contas = [conta({ id: "cl", name: "Cl", login: "logged_out" })];
    const u = userEvent.setup();
    render(<ContasView cfg={cfg} />);
    await u.click(within(await cartao("Cl")).getByRole("button", { name: "Fazer login" }));
    const dlg = await screen.findByRole("dialog", { name: "Fazer login: Cl" });
    await u.type(await within(dlg).findByLabelText("Código mostrado no navegador"), "errado");
    await u.click(within(dlg).getByRole("button", { name: "Enviar código" }));
    expect(await within(dlg).findByRole("alert")).toHaveTextContent("O login não terminou: That code wasn't accepted.");
    await u.click(within(dlg).getByRole("button", { name: "Tentar de novo" }));
    await waitFor(() => expect(loginPosts()).toHaveLength(2));
    expect(await within(dlg).findByLabelText("Código mostrado no navegador")).toBeInTheDocument();
  });

  it("Cancelar encerra o login no daemon e fecha", async () => {
    contas = [conta({ id: "cl", name: "Cl", login: "logged_out" })];
    const u = userEvent.setup();
    render(<ContasView cfg={cfg} />);
    await u.click(within(await cartao("Cl")).getByRole("button", { name: "Fazer login" }));
    const dlg = await screen.findByRole("dialog", { name: "Fazer login: Cl" });
    await within(dlg).findByTestId("login-url");
    await u.click(within(dlg).getByRole("button", { name: "Cancelar" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(chamadas.some((c) => c.path === "/v1/accounts/cl/login" && c.method === "DELETE")).toBe(true);
  });

  it("Codex: sem campo de código; a janela fecha sozinha quando o navegador termina", async () => {
    contas = [conta({ id: "cx", name: "Cx", provider: "openai", login: "logged_out" })];
    const u = userEvent.setup();
    render(<ContasView cfg={cfg} />);
    await u.click(within(await cartao("Cx")).getByRole("button", { name: "Fazer login" }));
    const dlg = await screen.findByRole("dialog", { name: "Fazer login: Cx" });
    expect(within(dlg).queryByLabelText("Código mostrado no navegador")).not.toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument(), { timeout: 6000 });
    expect(screen.getByRole("status")).toHaveTextContent("Login de Cx feito.");
  }, 10_000);

  it("daemon antigo (sem a rota): explica que precisa reiniciar o podiumd ou usar o Terminal", async () => {
    semRotaDeLogin = true;
    contas = [conta({ id: "cl", name: "Cl", login: "logged_out" })];
    const u = userEvent.setup();
    render(<ContasView cfg={cfg} />);
    await u.click(within(await cartao("Cl")).getByRole("button", { name: "Fazer login" }));
    const dlg = await screen.findByRole("dialog", { name: "Fazer login: Cl" });
    expect(await within(dlg).findByRole("alert")).toHaveTextContent("Reinicie o podiumd quando não houver sessão viva, ou faça o login pelo Terminal.");
  });
});

describe("aba Contas: motivo da cota sem leitura (plano 72)", () => {
  it("login vencido que não renovou pede login com texto claro e deixa «Fazer login» como botão principal", async () => {
    contas = [conta({ id: "g2", name: "G2", login: "logged_in", quota_status: "degradada", quota_reason: "login_expired" })];
    render(<ContasView cfg={cfg} />);
    const c = await cartao("G2");
    expect(within(c).getByTestId("motivo-cota")).toHaveTextContent("O login desta conta expirou e não deu para renovar sozinho. Use «Fazer login» para entrar de novo.");
    expect(within(c).getByRole("button", { name: "Fazer login" }).className).toMatch(/primary|bg-primary/);
  });

  it("renovando sozinho: diz que o Podium está renovando, sem pedir login", async () => {
    contas = [conta({ id: "b", name: "B", login: "logged_in", quota_status: "degradada", quota_reason: "renewing_login" })];
    render(<ContasView cfg={cfg} />);
    const c = await cartao("B");
    expect(within(c).getByTestId("motivo-cota")).toHaveTextContent("o Podium está renovando sozinho");
    expect(within(c).getByTestId("motivo-cota")).not.toHaveTextContent("Fazer login");
  });

  it("cota boa não mostra motivo nenhum", async () => {
    render(<ContasView cfg={cfg} />);
    expect(within(await cartao("Principal")).queryByTestId("motivo-cota")).not.toBeInTheDocument();
  });
});

// Plano 64 (B): bugs da auditoria do "Adicionar conta".
describe("aba Contas: auditoria do plano 64", () => {
  it("conta criada na pasta padrão que já tem login não diz que 'falta o login'", async () => {
    const u = userEvent.setup();
    sugestoes = [{ provider: "anthropic", name: "Claude", path: "~/.claude", login: "logged_in", registered: false }];
    const criar = contas;
    render(<ContasView cfg={cfg} />);
    await cartao("Principal");
    await u.click(screen.getByRole("button", { name: "Adicionar conta" }));
    const dlg = await screen.findByRole("dialog", { name: "Adicionar conta" });
    await u.click(await within(dlg).findByRole("button", { name: "Usar Claude" }));
    // o daemon de mentira devolve a conta já logada (a pasta padrão tem o login do terminal)
    contas = criar;
    const original = globalThis.fetch;
    vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
      if (String(url).endsWith("/v1/accounts") && init?.method === "POST") {
        const nova = conta({ id: "claude", name: "Claude", login: "logged_in", folder: "default" });
        contas = [...contas, nova];
        return new Response(JSON.stringify(nova), { status: 201 });
      }
      return original(url, init);
    }));
    await u.click(within(dlg).getByRole("button", { name: "Adicionar conta" }));
    await cartao("Claude");
    const aviso = screen.getByRole("status");
    expect(aviso).toHaveTextContent("Conta Claude adicionada.");
    expect(aviso).not.toHaveTextContent("Falta o login");
  });
});
