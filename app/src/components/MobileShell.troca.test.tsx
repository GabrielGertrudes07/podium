// Plano 22: troca de sessão no teto de contexto no celular: o daemon troca sozinho (sem cartão de aprovação no chat), itens antigos seguem decidíveis
// pela Fila móvel, e o evento session.rotated leva à sessão nova com o aviso "Continuou em nova sessão".
import { act, configure, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { QueueItem } from "@contrato/types";
import { FakeWS, pedido, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { MobileShell } from "./MobileShell";

const cfg = { addr: "https://mac.tail1234.ts.net", token: "tok-disp" };
const COMANDO = 'Mandar "continue" à sessão parada no meio do trabalho: O contexto chegou ao limite e compactar já não adianta; continuar numa sessão nova com este resumo? ESTADO: /p/ESTADO_ATUAL-abcd1234.md';
let chat = sess({ title: "Conversa cheia", status: "parada", mode: "chat", context_tokens: 400000, updated_at: "2026-11-30T12:00:00Z" });
let nova = sess({ title: "Conversa cheia (2)", status: "ativa", mode: "chat", updated_at: "2026-11-30T12:05:00Z" });
let sessoes = [chat];
let fila: QueueItem[];
let decisoes: { id: string; decision: string }[];

function daemon() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      const method = init?.method ?? "GET";
      if (u.includes("/v1/cost/summary")) return json(summary());
      const d = /\/v1\/queue\/([^/]+)\/decide$/.exec(u);
      if (d && method === "POST") {
        decisoes.push({ id: d[1]!, decision: JSON.parse(String(init?.body)).decision });
        return json({ ...fila[0], status: "aprovado", reason: "dono", decided_by: "dono" });
      }
      if (u.includes("/v1/queue")) return json({ items: fila });
      if (u.includes("/rotation")) return json({ session_id: chat.id, state: "pronta", context_tokens: 400000, ceiling: 400000, handover_path: "/p/ESTADO_ATUAL-abcd1234.md", handover_exists: true, handover_bytes: 10, handover_updated_at: "", resume_prompt: "Retome." });
      if (u.includes("/conversation")) return json({ events: [] });
      if (u.includes("/v1/efforts")) return json({ items: [] });
      if (/\/v1\/sessions$/.test(u)) return json({ items: sessoes });
      return json({ error: { code: "not_found", message: "?" } }, 404);
    }),
  );
}

const eventos = () => FakeWS.instances.find((w) => w.url.endsWith("/v1/events"))!;

beforeEach(() => {
  configure({ asyncUtilTimeout: 4000 });
  chat = sess({ title: "Conversa cheia", status: "parada", mode: "chat", context_tokens: 400000, updated_at: "2026-11-30T12:00:00Z" });
  nova = sess({ title: "Conversa cheia (2)", status: "ativa", mode: "chat", updated_at: "2026-11-30T12:05:00Z" });
  sessoes = [chat];
  fila = [pedido({ session_id: chat.id, kind: "automacao", command: COMANDO })];
  decisoes = [];
  localStorage.clear();
  history.replaceState(null, "", "/");
  FakeWS.reset();
  vi.stubGlobal("WebSocket", FakeWS);
  Element.prototype.scrollIntoView = vi.fn();
  daemon();
});
afterEach(() => {
  vi.unstubAllGlobals();
  history.replaceState(null, "", "/");
});

describe("MobileShell: troca de sessão no teto (plano 91.11)", () => {
  it("o chat móvel não mostra mais cartão de aprovação da troca (a troca é do daemon)", async () => {
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    await userEvent.click(await screen.findByRole("button", { name: /Conversa cheia/ }));
    await screen.findByTestId("chat-movel");
    expect(screen.queryByTestId("troca-pendente")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Abrir sessão nova" })).not.toBeInTheDocument();
    expect(screen.queryByTestId("continuou-em-nova")).not.toBeInTheDocument();
  });

  it("a Fila móvel mostra o cartão da troca e Aprovar decide pela mesma rota", async () => {
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    await screen.findByRole("button", { name: /Conversa cheia/ });
    await userEvent.click(screen.getByRole("button", { name: /^Fila/ }));
    const item = await screen.findByTestId("item-fila");
    expect(within(item).getByText("Troca de sessão")).toBeTruthy();
    await userEvent.click(within(item).getByRole("button", { name: "Abrir sessão nova" }));
    await waitFor(() => expect(decisoes).toEqual([{ id: fila[0]!.id, decision: "aprovar" }]));
  });

  it("Depois na Fila móvel nega", async () => {
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    await screen.findByRole("button", { name: /Conversa cheia/ });
    await userEvent.click(screen.getByRole("button", { name: /^Fila/ }));
    await userEvent.click(await screen.findByRole("button", { name: "Depois" }));
    await waitFor(() => expect(decisoes).toEqual([{ id: fila[0]!.id, decision: "negar" }]));
  });

  it("session.rotated leva quem tinha a antiga aberta para a nova", async () => {
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    await userEvent.click(await screen.findByRole("button", { name: /Conversa cheia/ }));
    await screen.findByTestId("chat-movel");
    act(() => eventos().open());
    sessoes = [{ ...chat, status: "encerrada", ended_at: "2026-11-30T12:05:00Z" }, nova];
    act(() => eventos().recv(JSON.stringify({ type: "session.rotated", at: "2026-11-30T12:05:00Z", data: { old_id: chat.id, new_id: nova.id, title: nova.title, message: "" } })));
    await waitFor(() => expect(within(screen.getByTestId("chat-movel")).getByText("Conversa cheia (2)")).toBeTruthy());
    // plano 22: aviso informativo na sessão nova, sem botão de aprovação, com link para a antiga
    const aviso = await screen.findByTestId("continuou-em-nova");
    expect(within(aviso).getByText("Continuou em nova sessão")).toBeTruthy();
    expect(within(aviso).queryByRole("button", { name: "Abrir sessão nova" })).toBeNull();
    expect(within(aviso).getByRole("button", { name: "Ver a sessão antiga" }).className).toContain("min-h-[44px]");
  });

  it("o texto não enviado da antiga vai para a nova quando o daemon troca", async () => {
    localStorage.setItem(`podium:rascunho:${chat.id}`, JSON.stringify({ texto: "meu pedido pela metade", atualizado_em: new Date().toISOString() }));
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    await screen.findByRole("button", { name: /Conversa cheia/ });
    act(() => eventos().open());
    sessoes = [{ ...chat, status: "encerrada", ended_at: "2026-11-30T12:05:00Z" }, nova];
    act(() => eventos().recv(JSON.stringify({ type: "session.rotated", at: "2026-11-30T12:05:00Z", data: { old_id: chat.id, new_id: nova.id, title: nova.title, message: "" } })));
    await waitFor(() => expect(localStorage.getItem(`podium:rascunho:${nova.id}`)).toContain("meu pedido pela metade"));
    expect(localStorage.getItem(`podium:rascunho:${chat.id}`)).toBeNull();
  });

  it("orquestradora parada com executoras vivas aparece como 'acompanhando N'", async () => {
    const mae = sess({ title: "Mãe", status: "parada", mode: "chat", orchestrator: true, children_active: 2, alive_children: 2, updated_at: "2026-11-30T12:00:00Z" });
    sessoes = [mae];
    fila = [];
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    expect(await screen.findByText("acompanhando 2")).toBeTruthy();
  });
});
