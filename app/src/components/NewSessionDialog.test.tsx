import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Account, FsCompleteResult } from "@contrato/types";
import { conta, sess } from "@/test/fixtures";
import { NewSessionDialog } from "./NewSessionDialog";
import { expectLimitesDoModal } from "@/test/modal";
import { registrarModelos } from "@/lib/modelos";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };
const EPOCH = "1970-01-01T00:00:00Z";
const HOME = "/home/g";

const contas: Account[] = [
  conta({ id: "principal", name: "principal" }),
  conta({ id: "pessoal", name: "pessoal", quota_status: "degradada", updated_at: "2026-11-28T14:00:00Z", window_7d: { used_pct: 95, resets_at: "2026-12-03T18:00:00Z" } }),
  conta({ id: "codex", name: "codex", provider: "openai", window_5h: { used_pct: 0, resets_at: EPOCH }, window_7d: { used_pct: 0, resets_at: EPOCH }, updated_at: EPOCH, quota_status: "degradada" }),
];

// "Disco" do daemon falso: pasta -> subpastas (caminhos com ~).
const DISCO: Record<string, string[]> = {
  "~": ["Projetos", "vazio"],
  "~/Projetos": ["Podcast", "pedidos", "podium"],
  "~/Projetos/Podcast": [],
  "~/Projetos/pedidos": [],
  "~/Projetos/podium": [],
  "~/vazio": [],
};

function completar(path: string): Response {
  if (path.includes("..") || !(path.startsWith("~") || path.startsWith("/"))) {
    return new Response(JSON.stringify({ error: { code: path.includes("..") ? "forbidden" : "invalid_request", message: "x" } }), { status: path.includes("..") ? 403 : 400 });
  }
  const termina = path.endsWith("/") || path === "~";
  const limpo = path.replace(/\/+$/, "") || "~";
  const i = limpo.lastIndexOf("/");
  const dir = termina ? limpo : i < 0 ? "~" : limpo.slice(0, i) || "/";
  const frag = termina ? "" : limpo.slice(i + 1);
  const filhos = (DISCO[dir] ?? []).filter((n) => n.toLowerCase().startsWith(frag.toLowerCase())).sort((a, b) => a.toLowerCase().localeCompare(b.toLowerCase()));
  const existe = limpo in DISCO;
  const r: FsCompleteResult = {
    dir: dir.replace("~", HOME),
    prefix: frag,
    items: filhos.map((name) => ({ name, path: `${dir}/${name}`.replace("~", HOME).replace("//", "/") })),
    truncated: false,
    valid: existe,
    resolved: existe ? limpo.replace("~", HOME) : "",
  };
  return new Response(JSON.stringify(r), { status: 200 });
}

let posts: { body: Record<string, unknown>; key: string | null }[];
let postStatus = 201;
let postErro = { code: "rate_limited", message: "Cota da conta esgotada." };
let consultasFS: string[];

beforeEach(() => {
  posts = [];
  consultasFS = [];
  postStatus = 201;
  postErro = { code: "rate_limited", message: "Cota da conta esgotada." };
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.endsWith("/v1/accounts")) return new Response(JSON.stringify({ items: contas }), { status: 200 });
      if (u.includes("/v1/fs/complete")) {
        const p = new URL(u).searchParams.get("path") ?? "";
        consultasFS.push(p);
        return completar(p);
      }
      const h = init?.headers as Record<string, string>;
      posts.push({ body: JSON.parse(String(init?.body)), key: h["Idempotency-Key"] ?? null });
      if (postStatus === -1) throw new TypeError("network");
      if (postStatus !== 201) return new Response(JSON.stringify({ error: postErro }), { status: postStatus });
      return new Response(JSON.stringify(sess({ account: "principal" })), { status: 201 });
    }),
  );
});
afterEach(() => vi.unstubAllGlobals());

const agora = () => new Date("2026-11-28T14:07:00Z");

async function abrir() {
  const onCreated = vi.fn();
  const onClose = vi.fn();
  render(<NewSessionDialog cfg={cfg} onCreated={onCreated} onClose={onClose} now={agora} />);
  await screen.findByRole("radio", { name: /^principal/ });
  return { u: userEvent.setup(), onCreated, onClose };
}

type U = ReturnType<typeof userEvent.setup>;
const continuar = () => screen.getByRole("button", { name: "Continuar" });
const botaoAbrir = () => screen.getByRole("button", { name: "Abrir sessão" });
const maisOpcoes = (u: U) => u.click(screen.getByRole("button", { name: /Mais opções/ }));
const pasta = () => screen.getByRole("combobox", { name: /Pasta do projeto/ });

/** Plano 238: a pasta nasce vazia; quem só quer criar a sessão escolhe uma pasta qualquer antes de abrir. */
async function abrirAgora(u: U) {
  const campo = pasta() as HTMLInputElement;
  if (campo.value === "") await u.type(campo, "~/vazio");
  await u.click(botaoAbrir());
}

async function passo2(u: U, conta = /^principal/) {
  await u.click(screen.getByRole("radio", { name: conta }));
  await u.click(continuar());
  await screen.findByLabelText("Modelo");
}
async function passo3(u: U, conta = /^principal/) {
  await passo2(u, conta);
  await u.click(continuar());
  await screen.findByRole("combobox", { name: /Pasta do projeto/ });
  await u.type(pasta(), "~/"); // plano 238: a pasta nasce vazia; estes testes partem do início do home
}

describe("NewSessionDialog — passo 1 (conta)", () => {
  it("mostra só as contas, com «X% usado» (o maior das janelas) e os detalhes no hover, e nenhuma vem escolhida nem sugerida", async () => {
    await abrir();
    expect(screen.getByRole("listitem", { current: "step" })).toHaveTextContent("1. Conta");
    const radios = within(screen.getByRole("radiogroup", { name: "Conta" })).getAllByRole("radio");
    expect(radios).toHaveLength(3);
    radios.forEach((r) => expect(r).toHaveAttribute("aria-checked", "false"));
    const g = screen.getByRole("radio", { name: /^principal/ });
    expect(within(g).getByText(/^63% usado/)).toBeInTheDocument();
    expect(within(g).getByRole("meter")).toHaveAttribute("aria-valuenow", "63");
    expect(g).not.toHaveTextContent(/\(anthropic\)|\(openai\)/);
    expect(within(g).queryByTestId("cota-quase-limite")).not.toBeInTheDocument();
    // cada janela e a renovação ficam no hover (title) e em texto para leitor de tela
    const resumo = within(g).getByTestId("cota-resumo");
    expect(resumo.getAttribute("title")).toMatch(/5 h: 24% usado, renova .*15:00.*7 dias: 63% usado/); // reset de 18:00Z em São Paulo
    // perto do teto (95% em 7 d), o selo diz com palavras; contas folgadas não o mostram
    const quase = within(screen.getByRole("radio", { name: /^pessoal/ }));
    expect(quase.getByText(/^95% usado/)).toBeInTheDocument();
    expect(quase.getByTestId("cota-quase-limite")).toHaveTextContent("quase no limite");
    // nada dos outros passos aparece aqui
    expect(screen.queryByTestId("ns-agente")).not.toBeInTheDocument();
    expect(screen.queryByRole("combobox")).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/Modelo/)).not.toBeInTheDocument();
  });

  it("agrupa por provedor com cabeçalho, num único radiogroup, e o rádio marca a conta escolhida", async () => {
    const { u } = await abrir();
    const grupo = screen.getByRole("radiogroup", { name: "Conta" });
    expect(within(screen.getByTestId("ns-grupo-claude")).getByText("Claude Code")).toBeInTheDocument();
    expect(within(screen.getByTestId("ns-grupo-codex")).getByText("Codex")).toBeInTheDocument();
    expect(within(grupo).getAllByRole("radio")).toHaveLength(3);
    const principal = screen.getByRole("radio", { name: /^principal/ });
    expect(within(principal).getByTestId("conta-radio")).toBeEmptyDOMElement();
    await u.click(principal);
    expect(within(principal).getByTestId("conta-radio").firstChild).not.toBeNull();
  });

  it("as setas navegam entre contas de grupos diferentes", async () => {
    const { u } = await abrir();
    await u.click(screen.getByRole("radio", { name: /^pessoal/ }));
    await u.keyboard("{ArrowDown}");
    expect(screen.getByRole("radio", { name: /^codex/ })).toHaveAttribute("aria-checked", "true");
  });

  it("o motivo longo fica numa linha truncada, com o texto completo no title", async () => {
    await abrir();
    const motivo = within(screen.getByRole("radio", { name: /^pessoal/ })).getByTestId("cota-motivo");
    expect(motivo.className).toContain("truncate");
    expect(motivo.getAttribute("title")).toMatch(/Dado em cache de há 7 min/);
  });

  it("sem conta escolhida o Continuar fica travado e o texto diz o que falta", async () => {
    const { u } = await abrir();
    expect(continuar()).toBeDisabled();
    expect(screen.getByText("Para continuar, escolha a conta.")).toBeInTheDocument();
    await u.click(screen.getByRole("radio", { name: /^principal/ }));
    expect(continuar()).toBeEnabled();
  });

  it("conta degradada mostra 'dado em cache de há N min'; conta sem leitura mostra 'sem dado de cota'", async () => {
    await abrir();
    expect(screen.getByRole("radio", { name: /^pessoal/ })).toHaveTextContent("Dado em cache de há 7 min");
    expect(screen.getByRole("radio", { name: /^codex/ })).toHaveTextContent("Sem dado de cota");
    expect(screen.getByRole("radio", { name: /^codex/ })).not.toHaveTextContent("Dado em cache");
  });

  it("o foco começa na primeira conta e as setas trocam a escolha", async () => {
    const { u } = await abrir();
    await waitFor(() => expect(screen.getByRole("radio", { name: /^principal/ })).toHaveFocus());
    await u.keyboard("{ArrowDown}");
    expect(screen.getByRole("radio", { name: /^pessoal/ })).toHaveFocus();
    expect(screen.getByRole("radio", { name: /^pessoal/ })).toHaveAttribute("aria-checked", "true");
    await u.keyboard("{ArrowUp}{ArrowUp}"); // volta e dá a volta pelo fim
    expect(screen.getByRole("radio", { name: /^codex/ })).toHaveAttribute("aria-checked", "true");
  });
});

describe("NewSessionDialog — passo 2 (agente e opções)", () => {
  it("conta Anthropic: sem seletor Claude/Codex (o agente é o da conta); modelos do Claude", async () => {
    const { u } = await abrir();
    await passo2(u);
    expect(screen.getByRole("listitem", { current: "step" })).toHaveTextContent("2. Agente e opções");
    expect(screen.queryByRole("radiogroup", { name: "Agente" })).not.toBeInTheDocument();
    expect(screen.queryByRole("radio", { name: /Claude Code|Codex/ })).not.toBeInTheDocument();
    expect(screen.getByTestId("ns-agente")).toHaveTextContent("Claude Code");
    expect(within(screen.getByLabelText("Modelo")).getAllByRole("option").map((o) => o.textContent)).toEqual(["Opus 5.5", "Sonnet 5.5", "Haiku 5.5"]); // plano 75: nome amigável, o id fica no value
  });

  it("conta OpenAI: sem seletor, o agente é Codex com o modelo do Codex", async () => {
    const { u } = await abrir();
    await passo2(u, /^codex/);
    expect(screen.queryByRole("radiogroup", { name: "Agente" })).not.toBeInTheDocument();
    expect(screen.getByTestId("ns-agente")).toHaveTextContent("Codex");
    expect(screen.getByLabelText("Modelo")).toHaveValue("gpt-6.2-astra");
  });

  it("trocar a conta de Codex para Claude manda agent claude com modelo válido do Claude (e o inverso manda codex)", async () => {
    const { u, onCreated } = await abrir();
    await u.click(screen.getByRole("radio", { name: /^codex/ }));
    await u.click(continuar());
    expect(await screen.findByLabelText("Modelo")).toHaveValue("gpt-6.2-astra");
    await u.click(screen.getByRole("button", { name: "Voltar" }));
    await u.click(screen.getByRole("radio", { name: /^principal/ }));
    await u.click(continuar());
    expect(await screen.findByLabelText("Modelo")).toHaveValue("claude-sonnet-5-5"); // plano 87: o padrão do chat é o Sonnet
    expect(screen.getByTestId("ns-agente")).toHaveTextContent("Claude Code");
    await u.click(continuar());
    await u.type(await screen.findByRole("combobox", { name: /Pasta do projeto/ }), "~/Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).toMatchObject({ agent: "claude", model: "claude-sonnet-5-5", account: "principal" });
  });

  it("plano 70: sem 'Pessoal'/'Trabalho' no modal, mas a criação segue no contrato (area padrão enviada, sem escolha)", async () => {
    const { u, onCreated } = await abrir();
    await passo2(u);
    expect(screen.queryByText(/^(Pessoal|Trabalho)$/)).not.toBeInTheDocument();
    expect(screen.queryByRole("radiogroup", { name: "Área" })).not.toBeInTheDocument();
    expect(continuar()).toBeEnabled(); // a área não trava mais o passo
    await u.click(continuar());
    await u.type(await screen.findByRole("combobox", { name: /Pasta do projeto/ }), "~/Projetos/podium");
    expect(screen.getByTestId("ns-resumo")).not.toHaveTextContent(/Pessoal|Trabalho/);
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).toMatchObject({ area: "pessoal" });
  });

  it("tem modelo, esforço, worktree (desmarcada, explicada) e título; NÃO tem 'Primeiro prompt'", async () => {
    const { u } = await abrir();
    await passo2(u);
    expect(screen.getByLabelText("Esforço")).toHaveValue("medium");
    await maisOpcoes(u);
    expect(screen.getByRole("checkbox", { name: /Usar worktree/ })).not.toBeChecked();
    expect(screen.getByText(/Cópia isolada do repositório/)).toBeInTheDocument();
    expect(screen.getByLabelText(/Título \(opcional\)/)).toBeInTheDocument();
    expect(screen.queryByText(/prompt/i)).not.toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: /prompt/i })).not.toBeInTheDocument();
  });

  it("Voltar mantém a conta; Enter no título avança", async () => {
    const { u } = await abrir();
    await passo2(u);
    await u.click(screen.getByRole("button", { name: "Voltar" }));
    expect(screen.getByRole("radio", { name: /^principal/ })).toHaveAttribute("aria-checked", "true");
    await u.click(continuar());
    await maisOpcoes(u);
    await u.type(screen.getByLabelText(/Título \(opcional\)/), "Rotina{Enter}");
    expect(await screen.findByRole("combobox", { name: /Pasta do projeto/ })).toBeInTheDocument();
  });
});

describe("NewSessionDialog — compacta (plano 26, itens D e F)", () => {
  it("o modal é de 480 px nos três passos e o corpo rola com o rodapé fixo", async () => {
    const { u } = await abrir();
    expectLimitesDoModal(screen.getByRole("dialog"), "md");
    expect(screen.getByTestId("modal-rodape")).toContainElement(continuar());
    await passo2(u);
    expectLimitesDoModal(screen.getByRole("dialog"), "md");
      await u.click(continuar());
    await screen.findByRole("combobox", { name: /Pasta do projeto/ });
    expectLimitesDoModal(screen.getByRole("dialog"), "md");
    expect(screen.getByTestId("modal-rodape")).toContainElement(botaoAbrir());
  });

  it("opções avançadas (worktree e título) ficam recolhidas em 'Mais opções' e abrem sem perder nada", async () => {
    const { u } = await abrir();
    await passo2(u);
    const gatilho = screen.getByRole("button", { name: /Mais opções/ });
    expect(gatilho).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("checkbox", { name: /Usar worktree/ })).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/Título \(opcional\)/)).not.toBeInTheDocument();
    // o essencial segue visível sem abrir nada
    expect(screen.getByLabelText("Modelo")).toBeInTheDocument();
    expect(screen.getByLabelText("Esforço")).toBeInTheDocument();
    await u.click(gatilho);
    expect(gatilho).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("checkbox", { name: /Usar worktree/ })).toBeInTheDocument();
    expect(screen.getByLabelText(/Título \(opcional\)/)).toBeInTheDocument();
    await u.click(gatilho);
    expect(screen.queryByRole("checkbox", { name: /Usar worktree/ })).not.toBeInTheDocument();
  });

  it("valor das opções avançadas continua valendo depois de recolher", async () => {
    const { u, onCreated } = await abrir();
    await passo2(u);
      await maisOpcoes(u);
    await u.click(screen.getByRole("checkbox", { name: /Usar worktree/ }));
    await u.type(screen.getByLabelText(/Título \(opcional\)/), "Faxina");
    await maisOpcoes(u); // recolhe
    await u.click(continuar());
    await u.type(await screen.findByRole("combobox", { name: /Pasta do projeto/ }), "~/Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).toMatchObject({ worktree: true, title: "Faxina", area: "pessoal" });
  });

  it("a etapa vira um indicador pequeno (3 marcas) e só a atual mostra o nome", async () => {
    const { u } = await abrir();
    const passos = screen.getByRole("list", { name: "Passos" });
    expect(within(passos).getAllByRole("listitem")).toHaveLength(3);
    expect(within(passos).getByRole("listitem", { current: "step" })).toHaveTextContent("1. Conta");
    expect(passos.className).toContain("text-[11px]");
    await passo2(u);
    expect(within(passos).getByRole("listitem", { current: "step" })).toHaveTextContent("2. Agente e opções");
  });

  it("o resumo do passo 3 cabe numa linha e traz conta, agente e modelo (sem área)", async () => {
    const { u } = await abrir();
    await passo3(u);
    const resumo = screen.getByTestId("ns-resumo");
    expect(resumo).toHaveTextContent(/principal · Claude Code · Sonnet 5.5$/);
    expect(resumo.className).toContain("truncate");
  });
});

describe("NewSessionDialog — passo 3 (pasta)", () => {
  it("mostra só a Pasta do projeto, com foco no campo e a lista de subpastas do home", async () => {
    const { u } = await abrir();
    await passo3(u);
    expect(screen.getByRole("listitem", { current: "step" })).toHaveTextContent("3. Pasta do projeto");
    await waitFor(() => expect(pasta()).toHaveFocus());
    expect(screen.queryByLabelText("Modelo")).not.toBeInTheDocument();
    expect(screen.queryByRole("radiogroup")).not.toBeInTheDocument();
    expect(await screen.findAllByRole("option")).toHaveLength(2); // Projetos/, vazio/
    expect(screen.getByText(/Tab completa/)).toBeInTheDocument();
  });

  it("Tab completa o que é inequívoco e Enter abre a sessão na pasta válida (caminho absoluto, sem prompt)", async () => {
    const { u, onCreated } = await abrir();
    await passo3(u);
    await u.type(pasta(), "Projetos/ped");
    await screen.findByRole("option", { name: "pedidos/" });
    await u.keyboard("{Tab}");
    await waitFor(() => expect(pasta()).toHaveValue("~/Projetos/pedidos/"));
    expect(pasta()).toHaveFocus(); // o Tab não saiu do campo
    await u.keyboard("{Enter}");
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts).toHaveLength(1);
    expect(posts[0].body).toEqual({
      title: "",
      area: "pessoal",
      agent: "claude",
      model: "claude-sonnet-5-5",
      effort: "medium",
      account: "principal",
      folder: `${HOME}/Projetos/pedidos`,
      orchestrator: false,
      parent_id: null,
      worktree: false,
      lean: true, // plano 87: Conversa leve ligada por padrão
      skills: false,
    });
    expect(posts[0].body).not.toHaveProperty("prompt");
  });

  // Defeito nomeado: Tab "adivinhava" entre várias pastas parecidas em vez de mostrar a lista.
  it("Tab com várias saídas destaca a primeira da lista; o Tab seguinte entra nela", async () => {
    const { u } = await abrir();
    await passo3(u);
    await u.type(pasta(), "Projetos/po");
    await screen.findByRole("option", { name: "Podcast/" });
    await u.keyboard("{Tab}");
    await waitFor(() => expect(screen.getByRole("option", { name: "Podcast/" })).toHaveAttribute("aria-selected", "true"));
    expect(pasta()).toHaveValue("~/Projetos/po"); // ainda não mudou: não houve prefixo único
    await u.keyboard("{Tab}");
    await waitFor(() => expect(pasta()).toHaveValue("~/Projetos/Podcast/"));
  });

  it("↑/↓ escolhem na lista (com aria-activedescendant) e Enter abre na pasta destacada", async () => {
    const { u, onCreated } = await abrir();
    await passo3(u);
    await u.type(pasta(), "Projetos/");
    await screen.findByRole("option", { name: "podium/" });
    await u.keyboard("{ArrowDown}{ArrowDown}{ArrowDown}"); // pedidos, Podcast, podium (sem diferenciar maiúsculas)
    const op = screen.getByRole("option", { name: "podium/" });
    expect(op).toHaveAttribute("aria-selected", "true");
    expect(pasta()).toHaveAttribute("aria-activedescendant", op.id);
    await u.keyboard("{ArrowDown}"); // dá a volta
    expect(screen.getByRole("option", { name: "pedidos/" })).toHaveAttribute("aria-selected", "true");
    await u.keyboard("{ArrowUp}"); // volta pelo fim: podium
    await u.keyboard("{Enter}");
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body.folder).toBe(`${HOME}/Projetos/podium`);
  });

  it("Esc fecha primeiro a lista e só depois o diálogo", async () => {
    const { u, onClose } = await abrir();
    await passo3(u);
    await screen.findAllByRole("option");
    await u.keyboard("{Escape}");
    expect(screen.getByRole("listbox", { hidden: true })).not.toBeVisible();
    expect(pasta()).toHaveAttribute("aria-expanded", "false");
    expect(onClose).not.toHaveBeenCalled();
    await u.keyboard("{Escape}");
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("pasta que não existe mostra a ação 'Criar pasta <nome>' com o caminho completo; Enter também cria (create_folder)", async () => {
    const { u, onCreated } = await abrir();
    await passo3(u);
    await u.type(pasta(), "Projetos/naoexiste");
    const aviso = await screen.findByTestId("pasta-nova");
    expect(aviso).toHaveTextContent("Será criada em ~/Projetos/naoexiste");
    expect(within(aviso).getByRole("button", { name: "Criar pasta naoexiste" })).toBeEnabled();
    expect(posts).toHaveLength(0); // só avisa: nada é enviado antes de confirmar
    await u.keyboard("{Enter}");
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0].body).toMatchObject({ folder: "~/Projetos/naoexiste", create_folder: true });
    await waitFor(() => expect(onCreated).toHaveBeenCalled());
  });

  it("plano 70 (A): clicar em 'Criar pasta' cria com create_folder; a ação some quando o caminho existe", async () => {
    const { u, onCreated } = await abrir();
    await passo3(u);
    await u.type(pasta(), "Projetos/nova/");
    await u.click(await screen.findByRole("button", { name: "Criar pasta nova" }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0].body).toMatchObject({ folder: "~/Projetos/nova", create_folder: true });
    await waitFor(() => expect(onCreated).toHaveBeenCalled());
  });

  it("plano 70 (A): caminho que existe não oferece 'Criar pasta'", async () => {
    const { u } = await abrir();
    await passo3(u);
    await u.type(pasta(), "Projetos/podium");
    await waitFor(() => expect(consultasFS).toContain("~/Projetos/podium"));
    expect(screen.queryByRole("button", { name: /Criar pasta/ })).not.toBeInTheDocument();
  });

  it("plano 70 (A): erro ao criar a pasta mostra a mensagem e a ação continua visível", async () => {
    postStatus = 400;
    postErro = { code: "invalid_request", message: "Não consegui criar a pasta: sem permissão." };
    const { u } = await abrir();
    await passo3(u);
    await u.type(pasta(), "Projetos/bloqueada");
    await u.click(await screen.findByRole("button", { name: "Criar pasta bloqueada" }));
    expect(await screen.findByText("Não consegui criar a pasta: sem permissão.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Criar pasta bloqueada" })).toBeEnabled();
  });

  it("pasta que existe não mostra o aviso e não envia create_folder", async () => {
    const { u } = await abrir();
    await passo3(u);
    await u.type(pasta(), "Projetos/podium");
    await waitFor(() => expect(consultasFS).toContain("~/Projetos/podium"));
    expect(screen.queryByTestId("pasta-nova")).not.toBeInTheDocument();
    await u.keyboard("{Enter}");
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0].body).not.toHaveProperty("create_folder");
  });

  it("navegador: clicar numa pasta entra nela, a trilha volta para o Início e Subir sobe uma pasta", async () => {
    const { u } = await abrir();
    await passo3(u);
    await u.click(await screen.findByRole("option", { name: /Projetos/ }));
    await waitFor(() => expect(pasta()).toHaveValue("~/Projetos/"));
    await waitFor(() => expect(screen.getAllByRole("option")).toHaveLength(3));
    expect(screen.getByRole("button", { name: "Projetos" })).toHaveAttribute("aria-current", "location");
    await u.click(screen.getByRole("button", { name: "Início" }));
    await waitFor(() => expect(pasta()).toHaveValue("~/"));
    await u.click(await screen.findByRole("option", { name: /Projetos/ }));
    await waitFor(() => expect(pasta()).toHaveValue("~/Projetos/"));
    await u.click(screen.getByRole("button", { name: "Subir uma pasta" }));
    await waitFor(() => expect(pasta()).toHaveValue("~/"));
  });

  it("navegador: na raiz (Início) o botão Subir fica desligado", async () => {
    const { u } = await abrir();
    await passo3(u);
    await waitFor(() => expect(pasta()).toHaveValue("~/"));
    expect(screen.getByRole("button", { name: "Subir uma pasta" })).toBeDisabled();
  });

  it("Nova pasta: nome com barra é recusado; nome bom vira pasta nova e só é criada ao abrir a sessão (create_folder)", async () => {
    const { u } = await abrir();
    await passo3(u);
    await u.click(await screen.findByRole("option", { name: /Projetos/ }));
    await waitFor(() => expect(pasta()).toHaveValue("~/Projetos/"));
    await u.click(screen.getByRole("button", { name: "Nova pasta" }));
    const nome = screen.getByRole("textbox", { name: "Nome da pasta nova" });
    await u.type(nome, "a/b{Enter}");
    expect(screen.getByRole("alert")).toHaveTextContent("barra");
    await u.clear(nome);
    await u.type(nome, "app-novo{Enter}");
    await waitFor(() => expect(pasta()).toHaveValue("~/Projetos/app-novo/"));
    expect(await screen.findByTestId("pasta-nova")).toHaveTextContent("Será criada em ~/Projetos/app-novo");
    expect(posts).toHaveLength(0); // nada criado antes de abrir
    await abrirAgora(u);
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0].body).toMatchObject({ folder: "~/Projetos/app-novo", create_folder: true });
  });

  it("Esc no nome da pasta nova fecha só o campo, não o diálogo", async () => {
    const { u, onClose } = await abrir();
    await passo3(u);
    await u.click(screen.getByRole("button", { name: "Nova pasta" }));
    await u.type(screen.getByRole("textbox", { name: "Nome da pasta nova" }), "x{Escape}");
    expect(screen.queryByRole("textbox", { name: "Nome da pasta nova" })).not.toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
  });

  it("o botão Abrir sessão também cria a pasta nova (e barra final é ignorada)", async () => {
    const { u } = await abrir();
    await passo3(u);
    await u.type(pasta(), "Projetos/outra/");
    await screen.findByTestId("pasta-nova");
    await abrirAgora(u);
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0].body).toMatchObject({ folder: "~/Projetos/outra", create_folder: true });
  });

  it("caminho que sai do home mostra o aviso do daemon em português", async () => {
    const { u } = await abrir();
    await passo3(u);
    await u.type(pasta(), "../");
    expect(await screen.findByRole("alert")).toHaveTextContent("dentro da sua pasta pessoal");
  });

  it("o botão Abrir sessão confere a pasta e envia o caminho absoluto; sem pasta digitada fica travado", async () => {
    const { u, onCreated } = await abrir();
    await passo3(u);
    await u.clear(pasta());
    expect(botaoAbrir()).toBeDisabled();
    expect(screen.getByText(/digite a pasta do projeto/)).toBeInTheDocument();
    await u.type(pasta(), "~/Projetos/podium");
    expect(botaoAbrir()).toBeEnabled();
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body.folder).toBe(`${HOME}/Projetos/podium`);
  });

  it("marcar 'Usar worktree' no passo 2 envia worktree true; título e esforço seguem", async () => {
    const { u, onCreated } = await abrir();
    await passo2(u);
    await maisOpcoes(u);
    await u.click(screen.getByRole("checkbox", { name: /Usar worktree/ }));
    await u.selectOptions(screen.getByLabelText("Esforço"), "xhigh");
    await u.type(screen.getByLabelText(/Título \(opcional\)/), "  Rotina  ");
    await u.click(continuar());
    await u.type(await screen.findByRole("combobox", { name: /Pasta do projeto/ }), "~/Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).toMatchObject({ worktree: true, effort: "xhigh", title: "Rotina" });
  });

  it("plano 71: 'Criar como orquestradora' (explicada, desmarcada) envia orchestrator true; sem marcar segue false", async () => {
    const { u, onCreated } = await abrir();
    await passo2(u);
    await maisOpcoes(u);
    const caixa = screen.getByRole("checkbox", { name: /Criar como orquestradora/ });
    expect(caixa).not.toBeChecked();
    expect(screen.getByText(/Planeja e delega o trabalho a executoras, sem executar/)).toBeInTheDocument();
    await u.click(caixa);
    await maisOpcoes(u); // recolhe: o valor continua e o gatilho mostra "em uso"
    expect(screen.getByRole("button", { name: /Mais opções/ })).toHaveTextContent("em uso");
    await u.click(continuar());
    await u.type(await screen.findByRole("combobox", { name: /Pasta do projeto/ }), "~/Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).toMatchObject({ orchestrator: true, parent_id: null });
  });

  it("plano 87: 'Conversa leve' (rótulo claro) vem ligada e envia lean + skills false; desmarcada não envia nenhum dos dois", async () => {
    const { u, onCreated } = await abrir();
    await passo2(u);
    const caixa = screen.getByRole("checkbox", { name: /^Conversa leve: sem skills e conectores, mais barata/ });
    expect(caixa).toBeChecked();
    await u.click(caixa);
    await u.click(continuar());
    await u.type(await screen.findByRole("combobox", { name: /Pasta do projeto/ }), "~/Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).not.toHaveProperty("lean");
    expect(posts[0].body).not.toHaveProperty("skills");
  });

  it("plano 87: em terminal (chat desmarcado) a Conversa leve nasce desligada e não manda lean", async () => {
    const { u, onCreated } = await abrir();
    await passo2(u);
    await maisOpcoes(u);
    await u.click(screen.getByRole("checkbox", { name: /Abrir como terminal/ }));
    expect(screen.getByRole("checkbox", { name: /Conversa leve/ })).not.toBeChecked();
    await u.click(continuar());
    await u.type(await screen.findByRole("combobox", { name: /Pasta do projeto/ }), "~/Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).toMatchObject({ mode: "terminal" });
    expect(posts[0].body).not.toHaveProperty("lean");
  });

  it("plano 87: orquestradora nasce com a Conversa leve desligada (o dono pode religar)", async () => {
    const { u } = await abrir();
    await passo2(u);
    await maisOpcoes(u);
    await u.click(screen.getByRole("checkbox", { name: /Criar como orquestradora/ }));
    expect(screen.getByRole("checkbox", { name: /Conversa leve/ })).not.toBeChecked();
  });

  it("plano 87: o Opus continua escolhível e vale no corpo (o padrão do chat é o Sonnet)", async () => {
    const { u, onCreated } = await abrir();
    await passo2(u);
    await u.selectOptions(screen.getByLabelText("Modelo"), "claude-opus-5-5");
    await u.click(continuar());
    await u.type(await screen.findByRole("combobox", { name: /Pasta do projeto/ }), "~/Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).toMatchObject({ model: "claude-opus-5-5" });
  });

  it("plano 87: no Codex não existe Conversa leve e nada de lean vai no corpo", async () => {
    const { u } = await abrir();
    await u.click(screen.getByRole("radio", { name: /^codex/ }));
    await u.click(continuar());
    await screen.findByLabelText("Modelo");
    expect(screen.queryByRole("checkbox", { name: /Conversa leve/ })).toBeNull();
  });

  it("plano 71: sem marcar 'Criar como orquestradora' a sessão nasce normal", async () => {
    const { u, onCreated } = await abrir();
    await passo3(u, /^principal/);
    await u.type(pasta(), "Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body.orchestrator).toBe(false);
  });

  it("pedido do dono 30/11: só existe 'Abrir como terminal' (desmarcado por padrão); marcar manda mode terminal e não vira preferência", async () => {
    localStorage.removeItem("podium.chat.novas");
    const { u, onCreated } = await abrir();
    await passo2(u);
    await maisOpcoes(u);
    const caixa = screen.getByRole("checkbox", { name: /Abrir como terminal/ });
    expect(caixa).not.toBeChecked();
    expect(screen.queryByRole("checkbox", { name: /Abrir em chat/ })).toBeNull();
    await u.click(caixa);
    expect(localStorage.getItem("podium.chat.novas")).toBeNull();
    await u.click(continuar());
    await u.type(await screen.findByRole("combobox", { name: /Pasta do projeto/ }), "~/Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).toMatchObject({ agent: "claude", mode: "terminal" });
    localStorage.removeItem("podium.chat.novas");
  });

  it("plano 67C: sem mexer na opção, o corpo não leva mode (o daemon escolhe o padrão, chat quando dá)", async () => {
    localStorage.removeItem("podium.chat.novas");
    const { u, onCreated } = await abrir();
    await passo3(u, /^principal/);
    await u.type(pasta(), "Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    // marcado = sem `mode`: o daemon escolhe o padrão (chat; terminal se o claude não fala o protocolo). Mandar "chat" explícito daria 424 nesse caso.
    expect(posts[0].body).toMatchObject({ agent: "claude" });
    expect(posts[0].body).not.toHaveProperty("mode");
  });

  it("plano 67B: o chat não existe para Codex (a opção some e mode não vai, mesmo com a preferência ligada)", async () => {
    localStorage.setItem("podium.chat.novas", "1");
    const { u, onCreated } = await abrir();
    await passo3(u, /^codex/);
    await u.type(pasta(), "Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).toMatchObject({ agent: "codex" });
    expect(posts[0].body).not.toHaveProperty("mode");
    localStorage.removeItem("podium.chat.novas");
  });

  it("conta OpenAI abre Codex com o modelo do Codex", async () => {
    const { u, onCreated } = await abrir();
    await passo3(u, /^codex/);
    await u.type(pasta(), "Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).toMatchObject({ agent: "codex", model: "gpt-6.2-astra", account: "codex" });
  });

  it("a lista de modelos vem do catálogo do daemon: modelo novo aparece sem mudar o app, e o primeiro do agente é o padrão", async () => {
    registrarModelos([
      { id: "claude-novo-9", agent: "claude", label: "Novo 9", context_window: 1_000_000, has_price: true },
      { id: "claude-velho-1", agent: "claude", label: "Velho 1", context_window: 200_000, has_price: true },
      { id: "gpt-x", agent: "codex", label: "GPT X", context_window: 0, has_price: false },
    ]);
    const { u, onCreated } = await abrir();
    await passo2(u);
    const opcoes = within(screen.getByLabelText("Modelo")).getAllByRole("option").map((o) => o.textContent);
    expect(opcoes).toEqual(["Novo 9", "Velho 1"]); // plano 75: nome amigável, o id fica no value
    expect(screen.getByLabelText("Modelo")).toHaveValue("claude-novo-9");
      await u.click(continuar());
    await u.type(await screen.findByRole("combobox", { name: /Pasta do projeto/ }), "~/Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).toMatchObject({ model: "claude-novo-9" });
    expect(posts[0].body).not.toHaveProperty("budget_usd"); // sem orçamento digitado, o campo nem vai
  });

  it("plano 14: o esforço oferecido segue o modelo; ao trocar para um que não aceita o escolhido, ajusta com aviso e envia o ajustado", async () => {
    registrarModelos([
      { id: "claude-a", agent: "claude", label: "A", context_window: 1, has_price: true, efforts: ["low", "medium", "high", "xhigh", "max"] },
      { id: "claude-b", agent: "claude", label: "B", context_window: 1, has_price: true, efforts: ["low", "medium", "high"] },
      { id: "claude-c", agent: "claude", label: "C (sem efforts)", context_window: 1, has_price: true },
    ]);
    const { u, onCreated } = await abrir();
    await passo2(u);
    const niveis = () => within(screen.getByLabelText("Esforço")).getAllByRole("option").map((o) => o.textContent?.replace(/ \(.*\)$/, ""));
    expect(niveis()).toEqual(["Baixo", "Médio", "Alto", "Extra", "Máx"]);
    await u.selectOptions(screen.getByLabelText("Esforço"), "max");
    await u.selectOptions(screen.getByLabelText("Modelo"), "claude-b");
    expect(niveis()).toEqual(["Baixo", "Médio", "Alto"]);
    expect(screen.getByLabelText("Esforço")).toHaveValue("high");
    expect(screen.getByTestId("ns-aviso-esforco").textContent).toBe("Esforço ajustado para Alto: este modelo não aceita Máx.");
    await u.selectOptions(screen.getByLabelText("Modelo"), "claude-c"); // sem efforts no catálogo: lista padrão (sem Máx)
    expect(niveis()).toEqual(["Baixo", "Médio", "Alto", "Extra"]);
    expect(screen.getByLabelText("Esforço")).toHaveValue("xhigh");
    await u.selectOptions(screen.getByLabelText("Modelo"), "claude-a"); // volta: a escolha do dono (Máx) é lembrada
    expect(screen.getByLabelText("Esforço")).toHaveValue("max");
    expect(screen.queryByTestId("ns-aviso-esforco")).toBeNull();
    await u.click(continuar());
    await u.type(await screen.findByRole("combobox", { name: /Pasta do projeto/ }), "~/Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).toMatchObject({ model: "claude-a", effort: "max" });
  });

  it("sem catálogo (daemon antigo): o modelo vira campo de texto, o passo 2 pede o modelo e o digitado vai no POST", async () => {
    registrarModelos([]);
    const { u, onCreated } = await abrir();
    await passo2(u);
    const campoModelo = screen.getByLabelText("Modelo");
    expect(campoModelo.tagName).toBe("INPUT");
      expect(continuar()).toBeDisabled();
    expect(screen.getByText(/digite o modelo/)).toBeInTheDocument();
    await u.type(campoModelo, "claude-opus-5-5");
    await u.click(continuar());
    await u.type(await screen.findByRole("combobox", { name: /Pasta do projeto/ }), "~/Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).toMatchObject({ model: "claude-opus-5-5" });
  });

  it("orçamento opcional (plano 59A): vai em budget_usd, aceita vírgula e bloqueia valor inválido com o motivo", async () => {
    const { u, onCreated } = await abrir();
    await passo2(u);
      await maisOpcoes(u);
    const campo = screen.getByLabelText(/Orçamento em US\$/);
    await u.type(campo, "abc");
    expect(continuar()).toBeDisabled();
    expect(screen.getByText(/O orçamento deve ser um valor em dólares maior que 0/)).toBeInTheDocument();
    await u.clear(campo);
    await u.type(campo, "0");
    expect(continuar()).toBeDisabled(); // zero não é orçamento
    await u.clear(campo);
    await u.type(campo, "2,5");
    expect(continuar()).toBeEnabled();
    await u.click(continuar());
    await u.type(await screen.findByRole("combobox", { name: /Pasta do projeto/ }), "~/Projetos/podium");
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts[0].body).toMatchObject({ budget_usd: 2.5 });
  });

  it("erro de rede reusa a Idempotency-Key; erro definitivo (429) troca a chave; Voltar permite trocar a conta", async () => {
    const { u, onCreated } = await abrir();
    await passo3(u);
    await u.type(pasta(), "Projetos/podium");
    // 1) rede cai: a requisição pode ter chegado, a retentativa leva a MESMA chave
    postStatus = -1;
    await abrirAgora(u);
    expect(await screen.findByRole("alert")).toHaveTextContent("Não consegui falar com o daemon");
    // 2) 429: o dono vai trocar de conta, o corpo muda; a chave tem que ser outra (senão 409 idempotency_conflict)
    postStatus = 429;
    await abrirAgora(u);
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("Cota da conta esgotada. Volte e escolha outra conta"));
    postStatus = 201;
    await abrirAgora(u);
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(posts).toHaveLength(3);
    expect(posts[0].key).toBeTruthy();
    expect(posts[1].key).toBe(posts[0].key); // depois de erro de rede
    expect(posts[2].key).not.toBe(posts[1].key); // depois do 429
  });

  it("424 agent_not_found (plano 56): o erro oferece abrir os Primeiros passos, fechando o diálogo; outros erros não oferecem", async () => {
    const onAbrirPassos = vi.fn();
    const onClose = vi.fn();
    render(<NewSessionDialog cfg={cfg} onCreated={vi.fn()} onClose={onClose} onAbrirPassos={onAbrirPassos} now={agora} />);
    const u = userEvent.setup();
    await passo3(u);
    await u.type(pasta(), "Projetos/podium");
    postStatus = 429;
    await abrirAgora(u);
    expect(await screen.findByRole("alert")).toHaveTextContent("Cota da conta esgotada.");
    expect(screen.queryByRole("button", { name: "Abrir Primeiros passos" })).toBeNull();
    postStatus = 424;
    postErro = { code: "agent_not_found", message: "O agente claude não foi encontrado neste Mac." };
    await abrirAgora(u);
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("O agente claude não foi encontrado"));
    await u.click(screen.getByRole("button", { name: "Abrir Primeiros passos" }));
    expect(onAbrirPassos).toHaveBeenCalledTimes(1);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("repetir o clique enquanto envia não cria duas sessões", async () => {
    const { u, onCreated } = await abrir();
    await passo3(u);
    await u.type(pasta(), "Projetos/podium");
    await u.dblClick(botaoAbrir());
    await waitFor(() => expect(onCreated).toHaveBeenCalled());
    expect(posts).toHaveLength(1);
  });
});

describe("NewSessionDialog — foco e teclado do diálogo", () => {
  it("re-render do pai (evento do daemon) não rouba o foco do campo em que o dono digita", async () => {
    const onCreated = vi.fn();
    const u = userEvent.setup();
    const { rerender } = render(<NewSessionDialog cfg={cfg} onCreated={onCreated} onClose={() => {}} now={agora} />);
    await screen.findByRole("radio", { name: /^principal/ });
    await passo3(u);
    const campo = pasta();
    campo.focus();
    rerender(<NewSessionDialog cfg={cfg} onCreated={onCreated} onClose={() => {}} now={agora} />); // onClose novo a cada render
    expect(campo).toHaveFocus();
  });

  it("devolve o foco a quem abriu e prende o Tab dentro do diálogo", async () => {
    const abridor = document.createElement("button");
    document.body.appendChild(abridor);
    abridor.focus();
    const { unmount } = render(<NewSessionDialog cfg={cfg} onCreated={() => {}} onClose={() => {}} now={agora} />);
    await screen.findByRole("radio", { name: /^principal/ });
    const u = userEvent.setup();
    const cancelar = screen.getByRole("button", { name: "Cancelar" });
    cancelar.focus();
    await u.tab(); // "Continuar" está desabilitado: o próximo alvo é o primeiro do diálogo
    expect(screen.getByRole("dialog")).toContainElement(document.activeElement as HTMLElement);
    unmount();
    expect(abridor).toHaveFocus();
    abridor.remove();
  });

  it("Esc fecha o diálogo nos passos 1 e 2", async () => {
    const { u, onClose } = await abrir();
    await u.keyboard("{Escape}");
    expect(onClose).toHaveBeenCalledTimes(1);
    await passo2(u);
    await u.keyboard("{Escape}");
    expect(onClose).toHaveBeenCalledTimes(2);
  });
});
