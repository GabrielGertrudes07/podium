// Plano 199: o chat da sessão nova mostra o histórico das anteriores acima, com o divisor, só sob demanda e SÓ LEITURA.
import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ChatEvent, SessionAnterior } from "@contrato/types";
import { HistoricoAnterior } from "./HistoricoAnterior";

const cfg = { addr: "http://127.0.0.1:1", token: "t" } as never;
const json = (o: unknown, status = 200) => new Response(JSON.stringify(o), { status, headers: { "content-type": "application/json" } });
const elo = (id: string, para: string, p: Partial<SessionAnterior> = {}): SessionAnterior => ({ id, title: `T-${id}`, para_id: para, para_title: `T-${para}`, trocou_em: "2026-12-02T17:05:00Z", motivo: "contexto", disponivel: true, ...p });
const conversa = (texto: string): { events: ChatEvent[] } => ({
  events: [
    { seq: 1, ts: "2026-12-02T16:00:00Z", turn: 1, kind: "message", role: "user", blocks: [{ type: "text", text: `pergunta ${texto}` }] },
    { seq: 2, ts: "2026-12-02T16:00:05Z", turn: 1, kind: "message", role: "assistant", blocks: [{ type: "text", text: `resposta ${texto}` }] },
  ],
});

/** Daemon de mentira: cadeia + conversa por sessão. `conversas[id] === null` = 404 (transcrição sumiu). */
function daemon(cadeia: SessionAnterior[], conversas: Record<string, { events: ChatEvent[] } | null>) {
  const f = vi.fn(async (u: string | URL | Request, init?: RequestInit) => {
    const url = String(u);
    if (init?.method && init.method !== "GET") return json({}, 500);
    if (url.endsWith("/anteriores")) return json({ items: cadeia });
    const m = /\/v1\/sessions\/([^/]+)\/conversation/.exec(url);
    if (m) {
      const c = conversas[decodeURIComponent(m[1]!)];
      return c ? json(c) : json({ error: { code: "not_found", message: "histórico indisponível" } }, 404);
    }
    return json({}, 404);
  });
  vi.stubGlobal("fetch", f);
  return f;
}
const chamadas = (f: ReturnType<typeof daemon>, sufixo: string) => f.mock.calls.filter((c) => String(c[0]).includes(sufixo)).length;
afterEach(() => vi.unstubAllGlobals());

describe("HistoricoAnterior (plano 199)", () => {
  it("0 rotações: sessão que não nasceu de outra não consulta nem desenha nada", async () => {
    const f = daemon([], {});
    const { container } = render(<HistoricoAnterior cfg={cfg} sessionId="n" agent="claude" renovadaDe={null} />);
    await new Promise((r) => setTimeout(r, 20));
    expect(f).not.toHaveBeenCalled();
    expect(container.firstChild).toBeNull();
  });

  it("1 rotação: o divisor já aparece; a conversa só é lida quando o dono pede (sob demanda)", async () => {
    const f = daemon([elo("a", "n")], { a: conversa("A") });
    render(<HistoricoAnterior cfg={cfg} sessionId="n" agent="claude" renovadaDe="a" />);
    const div = await screen.findByTestId("divisor-troca-sessao");
    expect(div.textContent).toContain("“T-a” → “T-n”");
    expect(chamadas(f, "/conversation")).toBe(0); // não pesou: nada lido ainda
    expect(screen.queryByText("resposta A")).toBeNull();

    await userEvent.click(screen.getByTestId("historico-abrir"));
    expect(await screen.findByText("resposta A")).toBeTruthy();
    expect(screen.getByText("pergunta A")).toBeTruthy();
    expect(chamadas(f, "/conversation")).toBe(1);
    expect(screen.queryByTestId("historico-abrir")).toBeNull(); // era a única anterior
    // a conversa vem ACIMA do divisor
    const bloco = screen.getByTestId("historico-sessoes-anteriores");
    const pos = (el: HTMLElement) => Array.from(bloco.querySelectorAll("*")).indexOf(el);
    expect(pos(screen.getByTestId("historico-anterior"))).toBeLessThan(pos(screen.getByTestId("divisor-troca-sessao")));
  });

  it("3 rotações: abre uma de cada vez, da mais próxima para trás, cada uma com seu divisor, na ordem certa", async () => {
    const cadeia = [elo("a", "b"), elo("b", "c", { motivo: "renovada" }), elo("c", "n")];
    const f = daemon(cadeia, { a: conversa("A"), b: conversa("B"), c: conversa("C") });
    render(<HistoricoAnterior cfg={cfg} sessionId="n" agent="claude" renovadaDe="c" />);
    await screen.findByTestId("divisor-troca-sessao");
    expect(screen.getAllByTestId("divisor-troca-sessao")).toHaveLength(1); // só o da troca mais próxima

    await userEvent.click(screen.getByTestId("historico-abrir"));
    await screen.findByText("resposta C");
    expect(screen.getAllByTestId("divisor-troca-sessao")).toHaveLength(2); // abriu c: aparece o divisor de b → c
    await userEvent.click(screen.getByTestId("historico-abrir"));
    await screen.findByText("resposta B");
    await userEvent.click(screen.getByTestId("historico-abrir"));
    await screen.findByText("resposta A");
    expect(screen.queryByTestId("historico-abrir")).toBeNull();
    expect(chamadas(f, "/conversation")).toBe(3);

    const txt = screen.getByTestId("historico-sessoes-anteriores").textContent ?? "";
    const ordem = ["resposta A", "T-a” → “T-b", "resposta B", "T-b” → “T-c", "resposta C", "T-c” → “T-n"].map((s) => txt.indexOf(s));
    expect(ordem.every((i) => i >= 0)).toBe(true);
    expect([...ordem].sort((x, y) => x - y)).toEqual(ordem); // mais antiga em cima, divisor entre uma e outra
  });

  it("anterior sem transcrição (disponivel=false): divisor + aviso 'histórico indisponível', sem pedir a conversa", async () => {
    const f = daemon([elo("a", "n", { disponivel: false })], {});
    render(<HistoricoAnterior cfg={cfg} sessionId="n" agent="claude" renovadaDe="a" />);
    await userEvent.click(await screen.findByTestId("historico-abrir"));
    expect(screen.getByTestId("historico-indisponivel").textContent).toContain("Histórico indisponível");
    expect(screen.getByTestId("divisor-troca-sessao")).toBeTruthy();
    expect(chamadas(f, "/conversation")).toBe(0);
  });

  it("a leitura falha (404): mesmo aviso, o divisor fica e nada quebra", async () => {
    daemon([elo("a", "n")], { a: null });
    render(<HistoricoAnterior cfg={cfg} sessionId="n" agent="claude" renovadaDe="a" />);
    await userEvent.click(await screen.findByTestId("historico-abrir"));
    expect(await screen.findByTestId("historico-indisponivel")).toBeTruthy();
    expect(screen.getByTestId("divisor-troca-sessao")).toBeTruthy();
  });

  it("a cadeia não carrega (daemon antigo, 404): o chat segue sem histórico, sem erro", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => json({ error: { code: "not_found", message: "x" } }, 404)));
    const { container } = render(<HistoricoAnterior cfg={cfg} sessionId="n" agent="claude" renovadaDe="a" />);
    await new Promise((r) => setTimeout(r, 20));
    expect(container.firstChild).toBeNull();
  });

  it("só leitura: do começo ao fim o app só faz GET (nada é enviado ao agente nem à sessão)", async () => {
    const f = daemon([elo("a", "b"), elo("b", "n")], { a: conversa("A"), b: conversa("B") });
    render(<HistoricoAnterior cfg={cfg} sessionId="n" agent="claude" renovadaDe="b" />);
    await userEvent.click(await screen.findByTestId("historico-abrir"));
    await screen.findByText("resposta B");
    await userEvent.click(screen.getByTestId("historico-abrir"));
    await screen.findByText("resposta A");
    expect(f.mock.calls.length).toBe(3); // /anteriores + 2 conversas
    for (const c of f.mock.calls) {
      const init = c[1] as RequestInit | undefined;
      expect(init?.method ?? "GET").toBe("GET");
      expect(String(c[0])).not.toMatch(/\/(messages|input|interrupt|mode|permission-mode)\b/);
    }
  });

  it("ask que ficou aberto na conversa antiga não vira botão de decisão", async () => {
    const evs: ChatEvent[] = [
      { seq: 1, ts: "2026-12-02T16:00:00Z", turn: 1, kind: "ask", ask: { queue_id: "q1", kind: "permission", tool: "Bash", input: { command: "rm x" }, description: "rodar rm", blocked_path: "", suggestions: [], questions: [], plan: "", risk: "alto" } } as ChatEvent,
      ...conversa("A").events.map((e) => ({ ...e, seq: e.seq + 1 })),
    ];
    daemon([elo("a", "n")], { a: { events: evs } });
    render(<HistoricoAnterior cfg={cfg} sessionId="n" agent="claude" renovadaDe="a" />);
    await userEvent.click(await screen.findByTestId("historico-abrir"));
    const seg = await screen.findByTestId("historico-anterior");
    expect(within(seg).queryByRole("button", { name: /aprovar|permitir|negar|recusar/i })).toBeNull();
    await waitFor(() => expect(within(seg).getByText("resposta A")).toBeTruthy());
  });
});
