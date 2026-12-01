// Plano 22: troca de sessão no teto de contexto no Mac. O daemon troca sozinho: o chat não tem cartão de aprovação; o evento session.rotated
// leva o dono à sessão nova, onde aparece o aviso "Continuou em nova sessão" (com link para a antiga). O app só avisa o daemon do texto no campo.
import { act, configure, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { QueueItem, Session } from "@contrato/types";
import { FakeWS, pedido, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { App } from "./App";

vi.mock("@/lib/motion", async (orig) => ({ ...(await orig<typeof import("@/lib/motion")>()), fadeIn: () => {} }));
vi.mock("@/components/TerminalView", () => ({ TerminalView: ({ sessionId }: { sessionId: string }) => <div data-testid="terminal-mock">{sessionId}</div> }));

const COMANDO = 'Mandar "continue" à sessão parada no meio do trabalho: O contexto chegou ao limite e compactar já não adianta; continuar numa sessão nova com este resumo? ESTADO: /p/ESTADO_ATUAL-abcd1234.md';
let antiga: Session;
let nova: Session;
let sessoes: Session[];
let fila: QueueItem[];
let decisoes: { id: string; decision: string }[];
let rascunhos: { id: string; has_text: boolean }[];

function daemon() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      const metodo = init?.method ?? "GET";
      if (u.includes("/v1/cost/summary")) return json(summary());
      if (u.includes("/conversation")) return json({ events: [] });
      if (u.includes("/rotation")) return json({ session_id: antiga.id, state: "pronta", context_tokens: 400000, ceiling: 400000, handover_path: "/p/ESTADO_ATUAL-abcd1234.md", handover_exists: true, handover_bytes: 1200, handover_updated_at: "", resume_prompt: "Retome daqui." });
      const dr = /\/v1\/sessions\/([^/]+)\/draft$/.exec(u);
      if (dr && metodo === "PUT") {
        rascunhos.push({ id: dr[1]!, has_text: JSON.parse(String(init?.body)).has_text as boolean });
        return json({ accepted: true });
      }
      const d = /\/v1\/queue\/([^/]+)\/decide$/.exec(u);
      if (d && metodo === "POST") {
        const decision = JSON.parse(String(init?.body)).decision as string;
        decisoes.push({ id: d[1]!, decision });
        const it = fila.find((q) => q.id === d[1])!;
        return json({ ...it, status: decision === "aprovar" ? "aprovado" : "negado", reason: "dono", decided_by: "dono" });
      }
      if (u.includes("/v1/queue")) return json({ items: fila });
      if (u.includes("/v1/efforts")) return json({ items: [] });
      if (/\/v1\/sessions\/[^/?]+$/.test(u)) return json(sessoes[0]);
      if (u.includes("/v1/sessions")) return json({ items: sessoes });
      return json({ error: { code: "not_found", message: "?" } }, 404);
    }),
  );
}

const eventos = () => FakeWS.instances.find((w) => w.url.endsWith("/v1/events"))!;
const enviar = (ev: unknown) => act(() => eventos().recv(JSON.stringify(ev)));

async function montar() {
  daemon();
  render(<App />);
  await screen.findByTestId("compositor"); // a sessão em chat (a primeira) abre na Conversa
  act(() => eventos().open());
}

describe("troca automática no chat do Mac (plano 22)", () => {
  beforeEach(() => {
    configure({ asyncUtilTimeout: 4000 });
    antiga = sess({ title: "Sessão cheia", status: "parada", mode: "chat", context_tokens: 400000, updated_at: "2026-11-30T12:00:00Z" });
    nova = sess({ title: "Sessão cheia (2)", status: "ativa", mode: "chat", updated_at: "2026-11-30T12:05:00Z" });
    sessoes = [antiga];
    fila = [pedido({ session_id: antiga.id, kind: "automacao", command: COMANDO })];
    decisoes = [];
    rascunhos = [];
    localStorage.clear();
    localStorage.setItem("podium.config", JSON.stringify({ addr: "http://127.0.0.1:7420", token: "tok" }));
    localStorage.setItem("podium.selected", antiga.id);
    FakeWS.reset();
    vi.stubGlobal("WebSocket", FakeWS);
    Element.prototype.scrollIntoView = vi.fn();
  });
  afterEach(() => vi.unstubAllGlobals());

  it("o chat não mostra cartão de aprovação da troca, mesmo com item antigo pendente na fila", async () => {
    await montar();
    await waitFor(() => expect(screen.getByTestId("compositor")).toBeInTheDocument());
    expect(screen.queryByTestId("troca-pendente")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Abrir sessão nova" })).not.toBeInTheDocument();
    expect(screen.queryByTestId("continuou-em-nova")).not.toBeInTheDocument();
  });

  it("quando o daemon troca, o app navega para a nova e mostra 'Continuou em nova sessão' com link para a antiga; a antiga sai da lista", async () => {
    await montar();
    sessoes = [{ ...antiga, status: "encerrada", ended_at: "2026-11-30T12:05:00Z" }, nova];
    await enviar({ type: "session.rotated", at: "2026-11-30T12:05:00Z", data: { old_id: antiga.id, new_id: nova.id, title: nova.title, message: "" } });
    await waitFor(() => expect(localStorage.getItem("podium.selected")).toBe(nova.id));
    await waitFor(() => expect(screen.getByTestId("cabecalho-titulo")).toHaveTextContent("Sessão cheia (2)"));
    const aviso = await screen.findByTestId("continuou-em-nova");
    expect(within(aviso).getByText("Continuou em nova sessão")).toBeInTheDocument();
    expect(aviso.textContent).toContain("Sessão cheia"); // título da antiga
    expect(within(aviso).queryByRole("button", { name: /Abrir sessão nova|Aprovar/ })).toBeNull(); // nada a decidir
    expect(document.querySelector(`[data-session-id="${antiga.id}"]`)).toBeNull(); // a antiga encerrada saiu da lista
    await userEvent.click(within(aviso).getByTestId("continuou-abrir-antiga"));
    expect(await screen.findByRole("searchbox", { name: "Buscar no histórico" })).toHaveValue("Sessão cheia"); // a antiga está no Histórico
  });

  it("session.rotated de outra sessão não arrasta o dono que olha para outra", async () => {
    await montar();
    await enviar({ type: "session.rotated", at: "2026-11-30T12:05:00Z", data: { old_id: "outra-antiga", new_id: nova.id, title: "x", message: "" } });
    await new Promise((r) => setTimeout(r, 50));
    expect(localStorage.getItem("podium.selected")).toBe(antiga.id);
  });

  it("com texto no campo o app avisa o daemon (só o fato) e ao esvaziar avisa que acabou", async () => {
    await montar();
    const caixa = await screen.findByRole("textbox", { name: "Mensagem para a sessão" });
    await userEvent.type(caixa, "oi");
    await waitFor(() => expect(rascunhos).toContainEqual({ id: antiga.id, has_text: true }));
    await userEvent.clear(caixa);
    await waitFor(() => expect(rascunhos.at(-1)).toEqual({ id: antiga.id, has_text: false }));
    expect(JSON.stringify(rascunhos)).not.toContain("oi"); // nunca o conteúdo
  });

  it("card da lista e cabeçalho mostram 'acompanhando N' para orquestradora parada com executoras vivas", async () => {
    antiga = sess({ title: "Mãe", status: "parada", mode: "chat", orchestrator: true, children_active: 3, alive_children: 3, updated_at: "2026-11-30T12:00:00Z" });
    localStorage.setItem("podium.selected", antiga.id);
    sessoes = [antiga];
    fila = [];
    await montar();
    expect(await screen.findByText("ativa · 3 rodando")).toBeTruthy(); // card: filhas trabalhando de verdade
    expect(within(screen.getByTestId("cabecalho-status")).getByText("acompanhando 3")).toBeTruthy();
  });
});
