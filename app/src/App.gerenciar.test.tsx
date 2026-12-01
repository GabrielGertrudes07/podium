// Plano 19: gerenciar sessões na interface (renomear, encerrar, cascata, desfazer, retomar, copiar id).
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, configure, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Session } from "@contrato/types";
import { FakeWS, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { App } from "./App";
import { expectLimitesDoModal } from "@/test/modal";

// No jsdom o GSAP, ao limpar os estilos do fadeIn, tira o <main> do DOM e o recoloca: o foco do campo em edição se perde
// (o jsdom não tem layout: offsetParent é sempre null e o GSAP acha que o elemento está fora do documento).
// No app real (Electron) isso não acontece, e o e2e "plano 23: o fadeIn do GSAP…" garante; aqui a animação sai para o foco ser testável.
vi.mock("@/lib/motion", async (orig) => ({ ...(await orig<typeof import("@/lib/motion")>()), fadeIn: () => {} }));

vi.mock("@/components/TerminalView", () => ({
  TerminalView: ({ sessionId }: { sessionId: string }) => <div data-testid="terminal-mock">{sessionId}</div>,
}));

const orq = sess({ title: "Revisão pós-Core", orchestrator: true, status: "parada", children_active: 2 });
const k1 = sess({ title: "Executora A", parent_id: orq.id, status: "ativa" });
const k2 = sess({ title: "Executora B", parent_id: orq.id, status: "precisa_voce" });
const normal = sess({ title: "Sessão normal", area: "pessoal", status: "parada" });
const solta = sess({ title: "Sessão solta", area: "pessoal", status: "ativa" });

interface Chamada {
  method: string;
  url: string;
  body: unknown;
}

/** Daemon falso com estado: DELETE encerra, /rename troca o título, /resume reabre. Cada rota pode ser trocada pelo teste. */
function daemon(over: { delete?: (id: string, cascade: boolean) => Response; rename?: (id: string, title: string) => Response; resume?: (id: string) => Response } = {}) {
  const todas = new Map<string, Session>([orq, k1, k2, normal, solta].map((s) => [s.id, { ...s }]));
  const chamadas: Chamada[] = [];
  const f = vi.fn(async (url: string, init?: RequestInit) => {
    const u = String(url);
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    chamadas.push({ method, url: u, body });
    if (u.includes("/v1/cost/summary")) return json(summary());
    const m = u.match(/\/v1\/sessions\/([^/?]+)(\/[a-z]+)?(\?.*)?$/);
    if (m && method === "DELETE") {
      if (over.delete) {
        const r = over.delete(m[1], !!m[3]);
        if (r.status !== 204) return r;
      }
      const ids = m[3] ? [m[1], ...[...todas.values()].filter((s) => s.parent_id === m[1]).map((s) => s.id)] : [m[1]];
      for (const id of ids) todas.set(id, { ...todas.get(id)!, status: "encerrada", ended_at: "2026-11-28T12:00:00Z" });
      return new Response(null, { status: 204 });
    }
    if (m && m[2] === "/rename" && method === "POST") {
      if (over.rename) {
        const r = over.rename(m[1], body.title);
        if (!r.ok) return r;
      }
      const novo = { ...todas.get(m[1])!, title: body.title as string };
      todas.set(m[1], novo);
      return json(novo);
    }
    if (m && m[2] === "/resume" && method === "POST") {
      if (over.resume) {
        const r = over.resume(m[1]);
        if (!r.ok) return r;
      }
      const novo = { ...todas.get(m[1])!, status: "parada" as const, ended_at: null };
      todas.set(m[1], novo);
      return json(novo);
    }
    if (u.includes("/v1/sessions")) return json({ items: [...todas.values()].filter((s) => s.status !== "encerrada") });
    return json({ error: { code: "not_found", message: "?" } }, 404);
  });
  vi.stubGlobal("fetch", f);
  return { chamadas, todas, deletes: () => chamadas.filter((c) => c.method === "DELETE") };
}

const lista = () => screen.getByRole("complementary", { name: "Sessões" });
const centro = () => screen.getByRole("main", { name: "Terminal" });
const maisNaLista = (t: string) => within(lista()).getByRole("button", { name: `Ações de ${t}` });
async function menuDoCartao(u: ReturnType<typeof userEvent.setup>, titulo: string, item: string) {
  await u.click(maisNaLista(titulo));
  await u.click(screen.getByRole("menuitem", { name: item }));
}
const conectou = () => {
  const ev = FakeWS.instances.find((w) => w.url.endsWith("/v1/events"))!;
  act(() => ev.open());
  return ev;
};

describe("gerenciar sessões (plano 19)", () => {
  beforeEach(() => {
    configure({ asyncUtilTimeout: 4000 }); // o App inteiro monta por teste: com a máquina carregada 1 s é pouco
    localStorage.clear();
    localStorage.setItem("podium.config", JSON.stringify({ addr: "http://127.0.0.1:7420", token: "tok" }));
    FakeWS.reset();
    vi.stubGlobal("WebSocket", FakeWS);
  });
  afterEach(() => vi.unstubAllGlobals());

  describe("A: renomear", () => {
    it("duplo clique no cartão + Enter chama /rename com o texto novo e a lista mostra o nome novo", async () => {
      const d = daemon();
      render(<App />);
      await screen.findByText("Sessão normal");
      await userEvent.dblClick(within(lista()).getByText("Sessão normal"));
      await userEvent.keyboard("Nome novo{Enter}");
      await waitFor(() => expect(d.chamadas.find((c) => c.url.endsWith(`/v1/sessions/${normal.id}/rename`))?.body).toEqual({ title: "Nome novo" }));
      expect(await within(lista()).findByText("Nome novo")).toBeInTheDocument();
    });

    it("duplo clique no título do cabeçalho do chat também renomeia", async () => {
      const d = daemon();
      render(<App />);
      await screen.findByTestId("terminal-mock");
      await userEvent.dblClick(within(centro()).getByText("Revisão pós-Core"));
      await userEvent.keyboard("{Control>}a{/Control}Orq renomeada{Enter}");
      await waitFor(() => expect(d.chamadas.find((c) => c.url.endsWith(`/v1/sessions/${orq.id}/rename`))?.body).toEqual({ title: "Orq renomeada" }));
      expect(await within(centro()).findByText("Orq renomeada")).toBeInTheDocument();
    });

    it("evento ou recarga chegando no meio da digitação não fecha nem apaga o campo do cabeçalho", async () => {
      const d = daemon();
      render(<App />);
      await screen.findByTestId("terminal-mock");
      const ev = conectou(); // abrir a conexão dispara uma releitura da lista
      await userEvent.dblClick(within(centro()).getByText("Revisão pós-Core"));
      await userEvent.keyboard("Novo");
      act(() => ev.recv(JSON.stringify({ type: "session.updated", at: "2026-11-28T12:00:00Z", data: { ...orq, cost_usd: 3 } })));
      await new Promise((r) => setTimeout(r, 300)); // deixa a releitura da lista terminar
      const campo = screen.getByRole("textbox", { name: "Novo título" }) as HTMLInputElement;
      expect(campo.value).toBe("Novo");
      expect(campo).toHaveFocus();
      await userEvent.keyboard("{Enter}");
      await waitFor(() => expect(d.chamadas.find((c) => c.url.endsWith(`/v1/sessions/${orq.id}/rename`))?.body).toEqual({ title: "Novo" }));
    });

    it("Esc e título vazio não chamam a API", async () => {
      const d = daemon();
      render(<App />);
      await screen.findByText("Sessão normal");
      await userEvent.dblClick(within(lista()).getByText("Sessão normal"));
      await userEvent.keyboard("abc{Escape}");
      await userEvent.dblClick(within(lista()).getByText("Sessão normal"));
      await userEvent.keyboard("{Control>}a{/Control}{Backspace}{Enter}");
      expect(d.chamadas.some((c) => c.url.includes("/rename"))).toBe(false);
    });

    it("erro da API aparece em português e o título antigo fica", async () => {
      daemon({ rename: () => json({ error: { code: "invalid_request", message: "Título inválido." } }, 400) });
      render(<App />);
      await screen.findByText("Sessão normal");
      await userEvent.dblClick(within(lista()).getByText("Sessão normal"));
      await userEvent.keyboard("Falha{Enter}");
      expect(await screen.findByRole("alert")).toHaveTextContent("Título inválido.");
      expect(within(lista()).getByText("Sessão normal")).toBeInTheDocument();
    });

    it("item G: renomeada por fora (evento session.updated), a lista e o cabeçalho atualizam sem recarregar", async () => {
      daemon();
      render(<App />);
      await screen.findByTestId("terminal-mock");
      const ev = conectou();
      act(() => ev.recv(JSON.stringify({ type: "session.updated", at: "2026-11-28T12:00:00Z", data: { ...orq, title: "Nome vindo do evento" } })));
      expect(within(lista()).getByText("Nome vindo do evento")).toBeInTheDocument();
      expect(within(centro()).getByText("Nome vindo do evento")).toBeInTheDocument();
    });
  });

  describe("C: encerrar com confirmação", () => {
    it("o texto é claro e Cancelar não chama a API", async () => {
      const u = userEvent.setup();
      const d = daemon();
      render(<App />);
      await screen.findByText("Sessão normal");
      await menuDoCartao(u, "Sessão normal", "Encerrar");
      const dlg = screen.getByRole("dialog", { name: /Encerrar/ });
      expect(dlg).toHaveTextContent(/Encerrar «Sessão normal»\?\s*Ela vai para o Histórico e pode ser retomada\./);
      expect(dlg).not.toHaveTextContent(/interrompido/); // parada: nada a interromper
      expectLimitesDoModal(dlg, "sm"); // plano 26
      await u.click(within(dlg).getByRole("button", { name: "Cancelar" }));
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(d.deletes()).toHaveLength(0);
      expect(within(lista()).getByText("Sessão normal")).toBeInTheDocument();
    });

    it("Esc também cancela", async () => {
      const u = userEvent.setup();
      const d = daemon();
      render(<App />);
      await screen.findByText("Sessão normal");
      await menuDoCartao(u, "Sessão normal", "Encerrar");
      await u.keyboard("{Escape}");
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(d.deletes()).toHaveLength(0);
    });

    it("sessão ativa avisa que o agente será interrompido", async () => {
      const u = userEvent.setup();
      daemon();
      render(<App />);
      await screen.findByText("Sessão solta");
      await menuDoCartao(u, "Sessão solta", "Encerrar");
      expect(screen.getByRole("dialog")).toHaveTextContent(/O agente está trabalhando e será interrompido/);
    });

    it("confirmar chama DELETE sem cascade, tira a sessão da lista e oferece Desfazer", async () => {
      const u = userEvent.setup();
      const d = daemon();
      render(<App />);
      await screen.findByText("Sessão normal");
      await menuDoCartao(u, "Sessão normal", "Encerrar");
      await u.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Encerrar" }));
      await waitFor(() => expect(d.deletes()).toHaveLength(1));
      expect(d.deletes()[0].url).toBe(`http://127.0.0.1:7420/v1/sessions/${normal.id}`);
      const aviso = await screen.findByTestId("aviso-desfazer");
      expect(aviso).toHaveTextContent("Encerrada.");
      expect(within(aviso).getByRole("button", { name: "Desfazer" })).toBeInTheDocument();
      await waitFor(() => expect(within(lista()).queryByText("Sessão normal")).not.toBeInTheDocument());
    });

    it("encerrar a sessão aberta leva a seleção a outra sessão viva", async () => {
      const u = userEvent.setup();
      daemon();
      localStorage.setItem("podium.selected", normal.id);
      render(<App />);
      await waitFor(() => expect(screen.getByTestId("terminal-mock")).toHaveTextContent(normal.id));
      await menuDoCartao(u, "Sessão normal", "Encerrar");
      await u.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Encerrar" }));
      await waitFor(() => expect(screen.getByTestId("terminal-mock")).not.toHaveTextContent(normal.id));
    });

    it("erro do daemon vira mensagem em português; a sessão continua na lista", async () => {
      const u = userEvent.setup();
      daemon({ delete: () => json({ error: { code: "internal", message: "Não consegui encerrar a sessão." } }, 500) });
      render(<App />);
      await screen.findByText("Sessão normal");
      await menuDoCartao(u, "Sessão normal", "Encerrar");
      await u.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Encerrar" }));
      expect(await screen.findByRole("alert")).toHaveTextContent("Não consegui encerrar a sessão.");
      expect(screen.queryByTestId("aviso-desfazer")).not.toBeInTheDocument();
      expect(within(lista()).getByText("Sessão normal")).toBeInTheDocument();
    });
  });

  describe("D: orquestradora com executoras vivas", () => {
    const encerrarOrq = async (u: ReturnType<typeof userEvent.setup>) => {
      await menuDoCartao(u, "Revisão pós-Core", "Encerrar");
      await u.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Encerrar" }));
    };
    const doisVivas = (_id: string, cascade: boolean) =>
      cascade ? new Response(null, { status: 204 }) : json({ error: { code: "has_active_children", message: "tem executoras vivas" } }, 409);

    it("plano 26: confirmar e cascata são modais pequenos (380 px), de perigo, e o clique no fundo NÃO encerra", async () => {
      const u = userEvent.setup();
      const d = daemon({ delete: doisVivas });
      render(<App />);
      await screen.findByText("Executora A");
      await encerrarOrq(u);
      const casc = await screen.findByRole("dialog", { name: /executoras/i });
      expectLimitesDoModal(casc, "sm");
      expect(within(casc).getByRole("button", { name: "Encerrar todas" }).className).toContain("bg-err");
      expect(within(casc).getByRole("button", { name: "Cancelar" }).className).not.toContain("bg-err");
      await u.click(screen.getByTestId("modal-fundo"));
      expect(screen.getByRole("dialog")).toBeInTheDocument(); // destrutivo: fundo não fecha
      expect(d.deletes()).toHaveLength(1);
    });

    it("o 409 abre o diálogo com o número de executoras; sem clicar, nenhum cascade é enviado", async () => {
      const u = userEvent.setup();
      const d = daemon({ delete: doisVivas });
      render(<App />);
      await screen.findByText("Executora A");
      await encerrarOrq(u);
      const dlg = await screen.findByRole("dialog", { name: /executoras/i });
      expect(dlg).toHaveTextContent("2 executoras ainda rodam. Encerrar só a orquestradora não é possível. Encerrar todas?");
      expect(d.deletes().map((c) => c.url)).toEqual([`http://127.0.0.1:7420/v1/sessions/${orq.id}`]); // só a tentativa simples
      await u.click(within(dlg).getByRole("button", { name: "Cancelar" }));
      expect(d.deletes()).toHaveLength(1);
      expect(screen.queryByTestId("aviso-desfazer")).not.toBeInTheDocument();
    });

    it("'Encerrar todas' é o único caminho para ?cascade=true e depois oferece Desfazer", async () => {
      const u = userEvent.setup();
      const d = daemon({ delete: doisVivas });
      render(<App />);
      await screen.findByText("Executora A");
      await encerrarOrq(u);
      const dlg = await screen.findByRole("dialog", { name: /executoras/i });
      await u.click(within(dlg).getByRole("button", { name: "Encerrar todas" }));
      await waitFor(() => expect(d.deletes()).toHaveLength(2));
      expect(d.deletes()[1].url).toBe(`http://127.0.0.1:7420/v1/sessions/${orq.id}?cascade=true`);
      expect(await screen.findByTestId("aviso-desfazer")).toHaveTextContent("Encerradas.");
    });
  });

  describe("E: desfazer", () => {
    it("Desfazer chama /resume na sessão encerrada e ela volta à lista", async () => {
      const u = userEvent.setup();
      const d = daemon();
      render(<App />);
      await screen.findByText("Sessão normal");
      await menuDoCartao(u, "Sessão normal", "Encerrar");
      await u.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Encerrar" }));
      await u.click(await screen.findByRole("button", { name: "Desfazer" }));
      await waitFor(() => expect(d.chamadas.some((c) => c.method === "POST" && c.url.endsWith(`/v1/sessions/${normal.id}/resume`))).toBe(true));
      expect(await within(lista()).findByText("Sessão normal")).toBeInTheDocument();
      expect(screen.queryByTestId("aviso-desfazer")).not.toBeInTheDocument();
    });

    it("desfazer que falha (ex.: 429 de cota) mostra o motivo, nunca em silêncio", async () => {
      const u = userEvent.setup();
      daemon({ resume: () => json({ error: { code: "rate_limited", message: "A conta está sem cota agora." } }, 429) });
      render(<App />);
      await screen.findByText("Sessão normal");
      await menuDoCartao(u, "Sessão normal", "Encerrar");
      await u.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Encerrar" }));
      await u.click(await screen.findByRole("button", { name: "Desfazer" }));
      expect(await screen.findByRole("alert")).toHaveTextContent("A conta está sem cota agora.");
    });
  });

  describe("B: menu no cabeçalho do chat", () => {
    it("sessão encerrada aberta oferece Retomar, que chama /resume", async () => {
      const u = userEvent.setup();
      const d = daemon();
      render(<App />);
      await screen.findByTestId("terminal-mock");
      const ev = conectou();
      // deixa a releitura que a conexão dispara terminar: se chegasse depois do evento, sobrescreveria o status
      await waitFor(() => expect(d.chamadas.filter((c) => c.method === "GET" && /\/v1\/sessions$/.test(c.url)).length).toBeGreaterThanOrEqual(2));
      await new Promise((r) => setTimeout(r, 100));
      act(() => ev.recv(JSON.stringify({ type: "session.status", at: "2026-11-28T12:00:00Z", data: { session_id: orq.id, status: "encerrada", previous: "parada" } })));
      await u.click(within(centro()).getByRole("button", { name: `Ações de ${orq.title}` }));
      await u.click(screen.getByRole("menuitem", { name: "Retomar" }));
      await waitFor(() => expect(d.chamadas.some((c) => c.method === "POST" && c.url.endsWith(`/v1/sessions/${orq.id}/resume`))).toBe(true));
    });

    it("Copiar id põe o id na área de transferência e confirma na tela", async () => {
      const u = userEvent.setup();
      daemon();
      render(<App />);
      await screen.findByTestId("terminal-mock");
      const escrever = vi.fn(async () => {});
      Object.defineProperty(navigator, "clipboard", { value: { writeText: escrever }, configurable: true });
      await u.click(within(centro()).getByRole("button", { name: `Ações de ${orq.title}` }));
      await u.click(screen.getByRole("menuitem", { name: "Copiar id" }));
      expect(escrever).toHaveBeenCalledExactlyOnceWith(orq.id);
      expect(await screen.findByTestId("aviso-orquestradora")).toHaveTextContent("Id copiado.");
    });

    it("Copiar id sem permissão do sistema avisa em vez de falhar calado", async () => {
      const u = userEvent.setup();
      daemon();
      render(<App />);
      await screen.findByTestId("terminal-mock");
      Object.defineProperty(navigator, "clipboard", { value: { writeText: vi.fn(async () => { throw new Error("negado"); }) }, configurable: true });
      await u.click(within(centro()).getByRole("button", { name: `Ações de ${orq.title}` }));
      await u.click(screen.getByRole("menuitem", { name: "Copiar id" }));
      expect(await screen.findByTestId("aviso-orquestradora")).toHaveTextContent(/Não consegui copiar/);
    });
  });
});

