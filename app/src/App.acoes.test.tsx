// Plano 38: abrir o PR no navegador, abrir a pasta no editor e mover/retomar em outra conta, pela tela.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, configure, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Account, GitState, Session } from "@contrato/types";
import { conta, FakeWS, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { limparContas } from "@/lib/accountsCache";
import { App } from "./App";

vi.mock("@/lib/motion", async (orig) => ({ ...(await orig<typeof import("@/lib/motion")>()), fadeIn: () => {} }));
vi.mock("@/components/TerminalView", () => ({
  TerminalView: ({ sessionId }: { sessionId: string }) => <div data-testid="terminal-mock">{sessionId}</div>,
}));

const git = (over: Partial<GitState> = {}): GitState => ({ branch: "podium/plano-38", dirty: 0, ahead: 0, behind: 0, worktree: null, pr: null, degradado: null, ...over }) as GitState;
const prDe = (url: string) => ({ number: 38, state: "aberto" as const, url, checks: { state: "ok" as const, total: 3, failing: 0, pending: 0 } });
const URL_PR = "https://github.com/GabrielGertrudes07/podium/pull/38";

const comPR = sess({ title: "Com PR", area: "pessoal", status: "parada", account: "trabalho", git: git({ pr: prDe(URL_PR) }) });
const semPR = sess({ title: "Sem PR", area: "pessoal", status: "parada", account: "trabalho", git: git() });
const prRuim = sess({ title: "PR estranho", area: "pessoal", status: "parada", account: "trabalho", git: git({ pr: prDe("https://evil.example/o/r/pull/38") }) });
const trabalhando = sess({ title: "Trabalhando", area: "pessoal", status: "ativa", account: "trabalho" });
const esperando = sess({ title: "Esperando você", area: "pessoal", status: "precisa_voce", account: "trabalho" });
const orq = sess({ title: "Mãe das filhas", area: "pessoal", orchestrator: true, status: "parada", account: "trabalho", children_active: 1 });
const filha = sess({ title: "Filha viva", area: "pessoal", parent_id: orq.id, status: "ativa", account: "trabalho" });
const todasAsSessoes = [comPR, semPR, prRuim, trabalhando, esperando, orq, filha];

const contas: Account[] = [conta({ id: "principal", name: "principal" }), conta({ id: "trabalho", name: "trabalho" }), conta({ id: "openai-1", name: "openai-1", provider: "openai" })];

interface Chamada {
  method: string;
  url: string;
  body: unknown;
}

function daemon(over: { statusAgora?: (id: string) => Session["status"] | undefined; delete?: () => Response; resume?: () => Response; move?: () => Response; extras?: Session[] } = {}) {
  const todas = new Map<string, Session>([...todasAsSessoes, ...(over.extras ?? [])].map((s) => [s.id, { ...s }]));
  const chamadas: Chamada[] = [];
  const f = vi.fn(async (url: string, init?: RequestInit) => {
    const u = String(url);
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    chamadas.push({ method, url: u, body });
    if (u.includes("/v1/cost/summary")) return json(summary());
    if (u.includes("/v1/accounts")) return json({ items: contas });
    const m = u.match(/\/v1\/sessions\/([^/?]+)(\/[a-z]+)?(\?.*)?$/);
    if (m && method === "GET" && !m[2]) {
      const s = todas.get(m[1])!;
      const st = over.statusAgora?.(m[1]);
      return json(st ? { ...s, status: st } : s);
    }
    if (m && method === "DELETE") {
      if (over.delete) {
        const r = over.delete();
        if (r.status !== 204) return r;
      }
      todas.set(m[1], { ...todas.get(m[1])!, status: "encerrada", ended_at: "2026-11-29T12:00:00Z" });
      return new Response(null, { status: 204 });
    }
    if (m && m[2] === "/move" && method === "POST") {
      if (over.move) {
        const r = over.move();
        if (!r.ok) return r;
      }
      const movendo = { ...todas.get(m[1])!, moving_to: body?.account };
      todas.set(m[1], movendo);
      return json(movendo, 202);
    }
    if (m && m[2] === "/resume" && method === "POST") {
      if (over.resume) {
        const r = over.resume();
        if (!r.ok) return r;
      }
      const novo = { ...todas.get(m[1])!, status: "parada" as const, ended_at: null, account: body?.account ?? todas.get(m[1])!.account };
      todas.set(m[1], novo);
      return json(novo);
    }
    if (u.includes("/v1/sessions")) return json({ items: [...todas.values()].filter((s) => s.status !== "encerrada") });
    return json({ error: { code: "not_found", message: "?" } }, 404);
  });
  vi.stubGlobal("fetch", f);
  return { chamadas, todas, de: (metodo: string, fim: string) => chamadas.filter((c) => c.method === metodo && c.url.endsWith(fim)) };
}

const lista = () => screen.getByRole("complementary", { name: "Sessões" });
const centro = () => screen.getByRole("main", { name: "Terminal" });
const abrirCartao = async (u: ReturnType<typeof userEvent.setup>, titulo: string) => {
  await waitFor(() => within(lista()).getByText(titulo)); // o App monta depois de ler a config
  await u.click(within(lista()).getByText(titulo));
};
const conectou = () => act(() => FakeWS.instances.find((w) => w.url.endsWith("/v1/events"))!.open());

type Ponte = NonNullable<typeof window.podium>;
function ponte(over: Partial<Ponte> = {}) {
  const p = {
    getConfig: async () => ({ addr: "http://127.0.0.1:7420", token: "tok" }),
    setConfig: async () => {},
    abrirPR: vi.fn(async () => ({ ok: true as const })),
    abrirNoEditor: vi.fn(async () => ({ ok: true as const, via: "code" })),
    ...over,
  };
  window.podium = p as Ponte;
  return p;
}

describe("plano 38: PR, editor e conta", () => {
  beforeEach(() => {
    configure({ asyncUtilTimeout: 4000 });
    localStorage.clear();
    localStorage.setItem("podium.config", JSON.stringify({ addr: "http://127.0.0.1:7420", token: "tok" }));
    limparContas();
    FakeWS.reset();
    vi.stubGlobal("WebSocket", FakeWS);
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    delete window.podium;
  });

  describe("A: abrir PR", () => {
    it("clicar no selo do PR abre exatamente a URL do PR no navegador", async () => {
      const u = userEvent.setup();
      const p = ponte();
      daemon();
      render(<App />);
      await abrirCartao(u, "Com PR");
      await u.click(await within(centro()).findByRole("button", { name: /PR #38.*Abrir no navegador/ }));
      expect(p.abrirPR).toHaveBeenCalledTimes(1);
      expect(p.abrirPR).toHaveBeenCalledWith(URL_PR);
    });

    it("a tecla P abre o PR da sessão selecionada", async () => {
      const u = userEvent.setup();
      const p = ponte();
      daemon();
      render(<App />);
      await abrirCartao(u, "Com PR");
      await u.keyboard("p");
      await waitFor(() => expect(p.abrirPR).toHaveBeenCalledWith(URL_PR));
    });

    it("sessão sem PR: avisa que não tem PR e não abre nada", async () => {
      const u = userEvent.setup();
      const p = ponte();
      daemon();
      render(<App />);
      await abrirCartao(u, "Sem PR");
      await u.keyboard("p");
      expect(await screen.findByRole("alert")).toHaveTextContent("“Sem PR” não tem PR aberto.");
      expect(p.abrirPR).not.toHaveBeenCalled();
    });

    it("PR com endereço fora do github.com: avisa e não abre", async () => {
      const u = userEvent.setup();
      const p = ponte();
      daemon();
      render(<App />);
      await abrirCartao(u, "PR estranho");
      await u.keyboard("p");
      expect(await screen.findByRole("alert")).toHaveTextContent("tem um endereço que não é de github.com");
      expect(p.abrirPR).not.toHaveBeenCalled();
    });

    it("erro do app ao abrir vira texto na tela", async () => {
      const u = userEvent.setup();
      ponte({ abrirPR: vi.fn(async () => ({ ok: false as const, erro: "Não consegui abrir o navegador." })) });
      daemon();
      render(<App />);
      await abrirCartao(u, "Com PR");
      await u.keyboard("p");
      expect(await screen.findByRole("alert")).toHaveTextContent("Não consegui abrir o navegador.");
    });

    it("pela paleta: 'Abrir o PR da sessão' abre o PR", async () => {
      const u = userEvent.setup();
      const p = ponte();
      daemon();
      render(<App />);
      await abrirCartao(u, "Com PR");
      await u.keyboard("{Control>}k{/Control}");
      await u.click(await screen.findByRole("option", { name: /Abrir o PR da sessão/ }));
      await waitFor(() => expect(p.abrirPR).toHaveBeenCalledWith(URL_PR));
    });

    it("digitando num campo (a paleta), a letra p não dispara a ação", async () => {
      const u = userEvent.setup();
      const p = ponte();
      daemon();
      render(<App />);
      await abrirCartao(u, "Com PR");
      await u.keyboard("{Control>}k{/Control}");
      await u.keyboard("pr");
      await new Promise((r) => setTimeout(r, 50));
      expect(p.abrirPR).not.toHaveBeenCalled();
    });
  });

  describe("B: abrir no editor", () => {
    it("a tecla E abre a sessão no editor padrão (code), mandando só o id", async () => {
      const u = userEvent.setup();
      const p = ponte();
      daemon();
      render(<App />);
      await abrirCartao(u, "Sem PR");
      await u.keyboard("e");
      await waitFor(() => expect(p.abrirNoEditor).toHaveBeenCalledWith(semPR.id, "code"));
    });

    it("usa o editor escolhido nas configurações", async () => {
      const u = userEvent.setup();
      const p = ponte();
      localStorage.setItem("podium.editor", "zed");
      daemon();
      render(<App />);
      await abrirCartao(u, "Sem PR");
      await u.keyboard("e");
      await waitFor(() => expect(p.abrirNoEditor).toHaveBeenCalledWith(semPR.id, "zed"));
    });

    it("plano 262: o cabeçalho não tem botão 'Abrir no ...' (a ação fica só no menu ⋯)", async () => {
      const u = userEvent.setup();
      ponte();
      daemon();
      render(<App />);
      await abrirCartao(u, "Sem PR");
      expect(within(centro()).queryByTestId("botao-editor")).toBeNull();
      expect(within(centro()).queryByRole("button", { name: /^Abrir no / })).toBeNull();
      await u.click(within(centro()).getByRole("button", { name: "Ações de Sem PR" }));
      expect(screen.getByRole("menuitem", { name: /Abrir no editor/ })).toBeInTheDocument();
    });

    it("pasta inexistente (erro do app) aparece escrito na tela", async () => {
      const u = userEvent.setup();
      ponte({ abrirNoEditor: vi.fn(async () => ({ ok: false as const, erro: "A pasta /tmp/x não existe mais." })) });
      daemon();
      render(<App />);
      await abrirCartao(u, "Sem PR");
      await u.keyboard("e");
      expect(await screen.findByRole("alert")).toHaveTextContent("A pasta /tmp/x não existe mais.");
    });

    it("pelo menu ⋯ e pela paleta; e a paleta deixa escolher o editor", async () => {
      const u = userEvent.setup();
      const p = ponte();
      daemon();
      render(<App />);
      await abrirCartao(u, "Sem PR");
      await u.click(within(centro()).getByRole("button", { name: "Ações de Sem PR" }));
      await u.click(screen.getByRole("menuitem", { name: /Abrir no editor/ }));
      await waitFor(() => expect(p.abrirNoEditor).toHaveBeenCalledTimes(1));
      await u.keyboard("{Control>}k{/Control}");
      await u.click(await screen.findByRole("option", { name: /Escolher o editor/ }));
      await u.click(within(await screen.findByRole("dialog", { name: /Editor para abrir/ })).getByRole("radio", { name: "Cursor" }));
      expect(localStorage.getItem("podium.editor")).toBe("cursor");
    });

    it("no PWA/celular (sem a ponte do app) o editor some do menu, da paleta e do atalho", async () => {
      const u = userEvent.setup();
      daemon();
      render(<App />);
      await abrirCartao(u, "Sem PR");
      await u.keyboard("e");
      await u.click(within(centro()).getByRole("button", { name: "Ações de Sem PR" }));
      expect(screen.queryByRole("menuitem", { name: /Abrir no editor/ })).not.toBeInTheDocument();
      expect(screen.getByRole("menuitem", { name: /Mover para outra conta/ })).toBeInTheDocument();
      await u.keyboard("{Escape}");
      await u.keyboard("{Control>}k{/Control}");
      await screen.findByRole("option", { name: /Nova sessão/ });
      expect(screen.queryByRole("option", { name: /editor/i })).not.toBeInTheDocument();
    });
  });

  describe("C: mover de conta", () => {
    const abrirMover = async (u: ReturnType<typeof userEvent.setup>, titulo: string) => {
      await abrirCartao(u, titulo);
      await u.keyboard("@");
      return screen.findByRole("dialog", { name: "Mover para outra conta" });
    };

    it("sessão viva e parada: encerra e retoma na conta escolhida, nesta ordem, sem cascata", async () => {
      const u = userEvent.setup();
      ponte();
      const d = daemon();
      render(<App />);
      const dlg = await abrirMover(u, "Com PR");
      expect(dlg).toHaveTextContent("Vou encerrar a sessão agora");
      await u.click(within(dlg).getByRole("radio", { name: /principal/ }));
      await u.click(within(dlg).getByRole("button", { name: "Encerrar e retomar em principal" }));
      await waitFor(() => expect(d.de("POST", `/v1/sessions/${comPR.id}/resume`)).toHaveLength(1));
      expect(d.de("POST", `/v1/sessions/${comPR.id}/resume`)[0].body).toEqual({ account: "principal" });
      const fim = d.chamadas.filter((c) => c.method !== "GET");
      expect(fim.map((c) => `${c.method} ${c.url.replace("http://127.0.0.1:7420", "")}`)).toEqual([`DELETE /v1/sessions/${comPR.id}`, `POST /v1/sessions/${comPR.id}/resume`]);
      await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    });

    it("mostra a cota real das contas e desabilita a conta atual e a de outro provedor, com o motivo", async () => {
      const u = userEvent.setup();
      daemon();
      render(<App />);
      const dlg = await abrirMover(u, "Com PR");
      await within(dlg).findByRole("radio", { name: /principal/ });
      expect(within(dlg).getByRole("radio", { name: /trabalho/ })).toBeDisabled();
      expect(within(dlg).getByText("É a conta atual da sessão.")).toBeInTheDocument();
      expect(within(dlg).getByRole("radio", { name: /openai-1/ })).toBeDisabled();
      expect(within(dlg).getByText("Claude Code usa conta Anthropic; esta é OpenAI.")).toBeInTheDocument();
      expect(within(dlg).getAllByRole("meter", { name: "Uso em 5 h" }).length).toBeGreaterThan(0);
      expect(within(dlg).getByRole("button", { name: "Encerrar e retomar" })).toBeDisabled(); // nenhuma conta sugerida
    });

    it.each([
      ["esperando o dono", "Esperando você", "“Esperando você” espera uma resposta sua. Responda antes de mover de conta."],
    ])("sessão %s é recusada: aviso escrito, sem diálogo e sem tocar na sessão", async (_n, titulo, texto) => {
      const u = userEvent.setup();
      const d = daemon();
      render(<App />);
      await abrirCartao(u, titulo);
      await u.keyboard("@");
      expect(await screen.findByRole("alert")).toHaveTextContent(texto);
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(d.chamadas.filter((c) => c.method !== "GET")).toEqual([]);
    });

    it("plano 57: orquestradora com executora viva também muda de conta (POST /move sem interrupt; nada de DELETE nem /resume)", async () => {
      const u = userEvent.setup();
      const d = daemon();
      render(<App />);
      const dlg = await abrirMover(u, "Mãe das filhas");
      expect(within(dlg).getByTestId("aviso-executoras")).toHaveTextContent("A executora segue viva");
      await u.click(within(dlg).getByRole("radio", { name: /principal/ }));
      await u.click(within(dlg).getByRole("button", { name: "Mover em principal" }));
      await waitFor(() => expect(d.de("POST", `/v1/sessions/${orq.id}/move`)).toHaveLength(1));
      expect(d.de("POST", `/v1/sessions/${orq.id}/move`)[0].body).toEqual({ account: "principal", interrupt: false });
      expect(d.chamadas.filter((c) => c.method !== "GET")).toHaveLength(1);
    });

    it("a tela dizia parada mas o daemon diz ativa: não encerra (cortaria o turno) e manda reabrir o quadro", async () => {
      const u = userEvent.setup();
      const d = daemon({ statusAgora: (id) => (id === comPR.id ? "ativa" : undefined) });
      render(<App />);
      const dlg = await abrirMover(u, "Com PR");
      await u.click(within(dlg).getByRole("radio", { name: /principal/ }));
      await u.click(within(dlg).getByRole("button", { name: "Encerrar e retomar em principal" }));
      expect(await within(dlg).findByRole("alert")).toHaveTextContent("voltou a trabalhar");
      expect(d.chamadas.filter((c) => c.method !== "GET")).toEqual([]);
    });

    describe("plano 52: sessão trabalhando", () => {
      it("o quadro avisa que ela será interrompida e o botão diz isso; confirmar chama só POST /move com interrupt, sem encerrar nem retomar", async () => {
        const u = userEvent.setup();
        const d = daemon();
        render(<App />);
        const dlg = await abrirMover(u, "Trabalhando");
        expect(within(dlg).getByTestId("aviso-interromper")).toHaveTextContent("vai ser interrompida");
        await u.click(within(dlg).getByRole("radio", { name: /principal/ }));
        expect(within(dlg).getByTestId("aviso-interromper")).toHaveTextContent("Ela vai ser interrompida, trocar para principal e continuar de onde parou.");
        await u.click(within(dlg).getByRole("button", { name: "Interromper e mover para principal" }));
        await waitFor(() => expect(d.de("POST", `/v1/sessions/${trabalhando.id}/move`)).toHaveLength(1));
        expect(d.de("POST", `/v1/sessions/${trabalhando.id}/move`)[0].body).toEqual({ account: "principal", interrupt: true });
        const fim = d.chamadas.filter((c) => c.method !== "GET");
        expect(fim).toHaveLength(1); // nada de DELETE nem /resume: a orquestração é do daemon
        await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
        expect(await screen.findByRole("alert")).toHaveTextContent("Movendo “Trabalhando” para a conta principal");
      });

      it("o card mostra “movendo para principal…” enquanto o daemon troca", async () => {
        const u = userEvent.setup();
        daemon();
        render(<App />);
        const dlg = await abrirMover(u, "Trabalhando");
        await u.click(within(dlg).getByRole("radio", { name: /principal/ }));
        await u.click(within(dlg).getByRole("button", { name: "Interromper e mover para principal" }));
        expect((await screen.findAllByText("movendo para principal…")).length).toBeGreaterThan(0);
      });

      it("daemon recusa (409): o quadro continua aberto com a mensagem do daemon e a sessão não é tocada", async () => {
        const u = userEvent.setup();
        const d = daemon({ move: () => json({ error: { code: "session_busy", message: "Já estou movendo esta sessão para outra conta." } }, 409) });
        render(<App />);
        const dlg = await abrirMover(u, "Trabalhando");
        await u.click(within(dlg).getByRole("radio", { name: /principal/ }));
        await u.click(within(dlg).getByRole("button", { name: "Interromper e mover para principal" }));
        expect(await within(dlg).findByRole("alert")).toHaveTextContent("Já estou movendo esta sessão para outra conta.");
        expect(d.chamadas.filter((c) => c.method !== "GET")).toHaveLength(1);
      });
    });

    it("erro ao encerrar: o diálogo fica aberto com o erro e a retomada nem é tentada", async () => {
      const u = userEvent.setup();
      const d = daemon({ delete: () => json({ error: { code: "internal", message: "O daemon falhou ao encerrar." } }, 500) });
      render(<App />);
      const dlg = await abrirMover(u, "Com PR");
      await u.click(within(dlg).getByRole("radio", { name: /principal/ }));
      await u.click(within(dlg).getByRole("button", { name: "Encerrar e retomar em principal" }));
      expect(await within(dlg).findByRole("alert")).toHaveTextContent("Não consegui mover “Com PR” para a conta principal. O daemon falhou ao encerrar.");
      expect(d.de("POST", `/v1/sessions/${comPR.id}/resume`)).toHaveLength(0);
    });

    it("encerrou mas a conta nova está sem cota (429): diz que encerrou, que está no Histórico e fecha o diálogo", async () => {
      const u = userEvent.setup();
      const d = daemon({ resume: () => json({ error: { code: "quota_exhausted", message: "Conta sem cota." } }, 429) });
      render(<App />);
      const dlg = await abrirMover(u, "Com PR");
      await u.click(within(dlg).getByRole("radio", { name: /principal/ }));
      await u.click(within(dlg).getByRole("button", { name: "Encerrar e retomar em principal" }));
      const aviso = await screen.findByRole("alert");
      expect(aviso).toHaveTextContent("Encerrei “Com PR”, mas não consegui retomar na conta principal.");
      expect(aviso).toHaveTextContent("Ela está no Histórico: retome de lá.");
      expect(aviso).toHaveTextContent("sem cota");
      expect(d.de("DELETE", `/v1/sessions/${comPR.id}`)).toHaveLength(1);
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });

    it("sessão encerrada: retoma direto na conta escolhida, sem encerrar nada", async () => {
      const u = userEvent.setup();
      ponte();
      const d = daemon();
      render(<App />);
      await abrirCartao(u, "Com PR");
      conectou();
      await waitFor(() => expect(d.chamadas.filter((c) => c.method === "GET" && /\/v1\/sessions$/.test(c.url)).length).toBeGreaterThanOrEqual(2));
      await new Promise((r) => setTimeout(r, 100));
      act(() => FakeWS.instances.find((w) => w.url.endsWith("/v1/events"))!.recv(JSON.stringify({ type: "session.status", at: "2026-11-29T12:00:00Z", data: { session_id: comPR.id, status: "encerrada", previous: "parada" } })));
      await u.click(within(centro()).getByRole("button", { name: "Ações de Com PR" }));
      await u.click(screen.getByRole("menuitem", { name: /Mover para outra conta/ }));
      const dlg = await screen.findByRole("dialog", { name: "Mover para outra conta" });
      expect(dlg).not.toHaveTextContent("Vou encerrar");
      await u.click(within(dlg).getByRole("radio", { name: /principal/ }));
      await u.click(within(dlg).getByRole("button", { name: "Retomar em principal" }));
      await waitFor(() => expect(d.de("POST", `/v1/sessions/${comPR.id}/resume`)).toHaveLength(1));
      expect(d.de("POST", `/v1/sessions/${comPR.id}/resume`)[0].body).toEqual({ account: "principal" });
      expect(d.chamadas.filter((c) => c.method === "DELETE")).toHaveLength(0);
    });

    // Plano 64 (item A): o menu de cada card do painel Executoras. Mover uma não mexe na mãe nem nas irmãs.
    describe("executoras: mover uma só", () => {
      const irma = sess({ title: "Irmã parada", area: "pessoal", parent_id: orq.id, status: "parada", account: "trabalho" });
      const executoras = () => screen.getByRole("complementary", { name: "Executoras" });

      it("Mover pelo ⋯ do card chama POST /move só da filha (interrompe, pois ela trabalha); mãe e irmã não recebem nada", async () => {
        const u = userEvent.setup();
        const d = daemon({ extras: [irma] });
        render(<App />);
        await abrirCartao(u, "Mãe das filhas");
        await u.click(await within(executoras()).findByRole("button", { name: "Ações de Filha viva" }));
        await u.click(screen.getByRole("menuitem", { name: /Mover para outra conta/ }));
        const dlg = await screen.findByRole("dialog", { name: "Mover para outra conta" });
        expect(dlg).toHaveTextContent("Filha viva");
        await u.click(within(dlg).getByRole("radio", { name: /principal/ }));
        await u.click(within(dlg).getByRole("button", { name: /principal/ }));
        await waitFor(() => expect(d.de("POST", `/v1/sessions/${filha.id}/move`)).toHaveLength(1));
        expect(d.de("POST", `/v1/sessions/${filha.id}/move`)[0].body).toEqual({ account: "principal", interrupt: true });
        expect(d.chamadas.filter((c) => c.method !== "GET")).toHaveLength(1); // nada na mãe, nada na irmã, sem DELETE nem /resume
        await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
      });

      it("executora parada move direto (sem interromper) pelo menu de contexto do card", async () => {
        const u = userEvent.setup();
        const d = daemon({ extras: [irma] });
        render(<App />);
        await abrirCartao(u, "Mãe das filhas");
        const card = await within(executoras()).findByRole("button", { name: /^Irmã parada/ });
        fireEvent.contextMenu(card, { clientX: 30, clientY: 30 });
        await u.click(await screen.findByRole("menuitem", { name: /Mover para outra conta/ }));
        const dlg = await screen.findByRole("dialog", { name: "Mover para outra conta" });
        expect(within(dlg).getByTestId("aviso-executora-sozinha")).toHaveTextContent("A orquestradora e as outras executoras não são afetadas");
        await u.click(within(dlg).getByRole("radio", { name: /principal/ }));
        await u.click(within(dlg).getByRole("button", { name: /principal/ }));
        await waitFor(() => expect(d.de("POST", `/v1/sessions/${irma.id}/move`)).toHaveLength(1));
        expect(d.de("POST", `/v1/sessions/${irma.id}/move`)[0].body).toEqual({ account: "principal", interrupt: false });
        expect(d.de("POST", `/v1/sessions/${orq.id}/move`)).toHaveLength(0);
      });

      it("executora esperando o dono é recusada com aviso escrito, como a sessão normal", async () => {
        const u = userEvent.setup();
        const espera = sess({ title: "Filha esperando", area: "pessoal", parent_id: orq.id, status: "precisa_voce", account: "trabalho" });
        const d = daemon({ extras: [espera] });
        render(<App />);
        await abrirCartao(u, "Mãe das filhas");
        await u.click(await within(executoras()).findByRole("button", { name: "Ações de Filha esperando" }));
        await u.click(screen.getByRole("menuitem", { name: /Mover para outra conta/ }));
        expect(await screen.findByRole("alert")).toHaveTextContent("“Filha esperando” espera uma resposta sua. Responda antes de mover de conta.");
        expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
        expect(d.chamadas.filter((c) => c.method !== "GET")).toEqual([]);
      });

      it("Encerrar pelo ⋯ do card abre a confirmação da executora (não da mãe) e Copiar id copia o id dela", async () => {
        const u = userEvent.setup();
        const gravar = vi.fn(async () => {});
        Object.defineProperty(navigator, "clipboard", { value: { writeText: gravar }, configurable: true });
        daemon();
        render(<App />);
        await abrirCartao(u, "Mãe das filhas");
        await u.click(await within(executoras()).findByRole("button", { name: "Ações de Filha viva" }));
        await u.click(screen.getByRole("menuitem", { name: /Copiar id/ }));
        await waitFor(() => expect(gravar).toHaveBeenCalledWith(filha.id));
        await u.click(within(executoras()).getByRole("button", { name: "Ações de Filha viva" }));
        await u.click(screen.getByRole("menuitem", { name: /Encerrar/ }));
        const dlg = await screen.findByRole("dialog");
        expect(dlg).toHaveTextContent("Filha viva");
        expect(dlg).not.toHaveTextContent("Mãe das filhas");
      });
    });

    it("Cancelar fecha o diálogo sem chamar nada", async () => {
      const u = userEvent.setup();
      const d = daemon();
      render(<App />);
      const dlg = await abrirMover(u, "Com PR");
      await u.click(within(dlg).getByRole("button", { name: "Cancelar" }));
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(d.chamadas.filter((c) => c.method !== "GET")).toEqual([]);
    });
  });
  // Plano 64: o dono clicava em "Fazer login", fazia o login na sessão e a sessão de login ficava aberta para sempre.
  describe("plano 64: sessão de login", () => {
    it("a conta sem login passa a ter login: o app encerra a sessão de login sozinho e avisa", async () => {
      const original = contas[1];
      contas[1] = conta({ id: "trabalho", name: "trabalho", login: "logged_out" });
      try {
        const login = sess({ title: "Login — trabalho", area: "pessoal", status: "parada", account: "trabalho" });
        const d = daemon({ extras: [login] });
        render(<App />);
        await waitFor(() => within(lista()).getByText("Login — trabalho"));
        await new Promise((r) => setTimeout(r, 4600)); // 1º ciclo do hook: guarda "sem login" como base
        expect(d.de("DELETE", `/v1/sessions/${login.id}`)).toHaveLength(0);
        contas[1] = conta({ id: "trabalho", name: "trabalho", login: "logged_in" }); // o dono concluiu o /login
        await waitFor(() => expect(d.de("DELETE", `/v1/sessions/${login.id}`)).toHaveLength(1), { timeout: 9000 });
        expect(await screen.findByText(/Login de trabalho concluído/)).toBeInTheDocument();
      } finally {
        contas[1] = original;
      }
    }, 25000);
  });
});
