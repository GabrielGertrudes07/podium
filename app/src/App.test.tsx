import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { FakeWS, pedido, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { App } from "./App";
import { limparContas } from "@/lib/accountsCache";

// xterm precisa de canvas/layout; aqui só interessa a lista e a conexão.
vi.mock("@/components/TerminalView", () => ({
  TerminalView: ({ sessionId, focar, onFoco, onSair }: { sessionId: string; focar?: boolean; onFoco?: (v: boolean) => void; onSair?: () => void }) => (
    <div data-testid="terminal-mock" data-focar={focar ? "sim" : "nao"}>
      {sessionId}
      <button type="button" onClick={() => onFoco?.(true)}>
        mock-ganhou-foco
      </button>
      <button type="button" onClick={() => { onFoco?.(false); onSair?.(); }}>
        mock-ctrl-q
      </button>
    </div>
  ),
}));

const orq = sess({ title: "Revisão pós-Core", orchestrator: true, cost_usd: 1.2 });

/** Roteia por URL, como o daemon: sessões e resumo de custo respondem coisas diferentes. */
let resumo = summary();
function mockDaemon(handler: (url: string) => Response | Promise<Response>) {
  const f = vi.fn(async (url: string) => handler(String(url)));
  vi.stubGlobal("fetch", f);
  return f;
}
const ok = (url: string) => {
  if (url.includes("/v1/cost/summary")) return json(resumo);
  if (url.includes("/v1/sessions")) return json({ items: [orq] });
  return json({ error: { code: "not_found", message: "?" } }, 404);
};
const carregouResumo = (f: ReturnType<typeof mockDaemon>) => f.mock.calls.filter((c) => String(c[0]).includes("/v1/cost/summary")).length;

describe("App", () => {
  beforeEach(() => {
    localStorage.clear();
    resumo = summary();
    localStorage.setItem("podium.config", JSON.stringify({ addr: "http://127.0.0.1:7420", token: "tok" }));
    FakeWS.reset();
    vi.stubGlobal("WebSocket", FakeWS);
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it("lista as sessões do daemon e abre o terminal da primeira", async () => {
    mockDaemon(ok);
    render(<App />);
    expect(await screen.findByText("Revisão pós-Core")).toBeInTheDocument();
    expect(await screen.findByTestId("terminal-mock")).toHaveTextContent(orq.id);
    expect(document.querySelector('[data-session-id][title*="US$ 1,20"]')).not.toBeNull(); // o gasto fica no tooltip do cartão (plano 79)
  });

  it("daemon fora do ar: mensagem clara e tenta de novo até voltar", async () => {
    let up = false;
    const f = mockDaemon((url) => {
      if (!up) throw new TypeError("fetch failed");
      return ok(url);
    });
    render(<App />);
    expect(await screen.findByText(/O Podium parou de responder/)).toBeInTheDocument();
    up = true;
    await waitFor(() => expect(screen.getByText("Revisão pós-Core")).toBeInTheDocument(), { timeout: 6000 });
    expect(f.mock.calls.length).toBeGreaterThanOrEqual(2);
    expect(screen.queryByText(/O Podium parou de responder/)).not.toBeInTheDocument();
  }, 10_000);

  it("token recusado (401) pede o token em vez de ficar tentando", async () => {
    mockDaemon(() => json({ error: { code: "unauthorized", message: "Token inválido." } }, 401));
    render(<App />);
    expect(await screen.findByRole("alert")).toHaveTextContent(/Token recusado/);
    expect(screen.getByRole("button", { name: "Conectar" })).toBeInTheDocument();
  });

  it("evento session.status atualiza o status na lista; recarregar mantém a seleção", async () => {
    mockDaemon(ok);
    const { unmount } = render(<App />);
    await screen.findByText("Revisão pós-Core");
    expect(screen.getAllByText("ativa").length).toBeGreaterThan(0);
    const ev = FakeWS.instances.find((w) => w.url.endsWith("/v1/events"))!;
    act(() => {
      ev.open();
      ev.recv(JSON.stringify({ type: "session.status", at: "2026-11-28T12:00:00Z", data: { session_id: orq.id, status: "precisa_voce", previous: "ativa" } }));
    });
    expect((await screen.findAllByText("precisa de você")).length).toBeGreaterThan(0);
    unmount();
    FakeWS.reset();
    render(<App />); // "recarregar"
    expect(await screen.findByTestId("terminal-mock")).toHaveTextContent(orq.id);
  });

  it("plano 285: a barra não tem as abas Fila, Esforços nem Para você; o pedido pendente marca Sessões", async () => {
    mockDaemon((url) => (url.includes("/v1/queue") ? json({ items: [pedido({ session_id: orq.id, command: "ls" })] }) : ok(url)));
    render(<App />);
    const nav = await screen.findByRole("navigation", { name: "Telas" });
    await within(nav).findByTestId("indicador-sessoes");
    expect(within(nav).getAllByRole("button").map((b) => b.textContent)).toEqual(["Sessões (1 sessão espera você)1", "Dashboard", "Agentes", "Histórico", "Contas"]);
    expect(within(nav).queryByRole("button", { name: /Fila|Esforços|Para você/ })).not.toBeInTheDocument();
  });

  it("plano 285: reinício pendente vira faixa no topo, com [Reiniciar agora]; a contagem do ícone soma pedido + reinício", async () => {
    const enviarContagem = vi.fn().mockResolvedValue(undefined);
    (window as unknown as { podium?: unknown }).podium = { getConfig: async () => ({ addr: "http://127.0.0.1:7420", token: "tok" }), setConfig: async () => {}, enviarContagem };
    try {
      const status = { version: "x", restart_pending: true, restart_blocked: false, idle_minutes: 10 };
      mockDaemon((url) => (url.includes("/v1/status") ? json(status) : url.includes("/v1/queue") ? json({ items: [pedido({ session_id: orq.id, command: "ls -la" })] }) : ok(url)));
      render(<App />);
      const faixa = await screen.findByTestId("faixa-reinicio-pendente");
      expect(faixa).toHaveTextContent("Reinício pendente");
      expect(within(faixa).getByRole("button", { name: "Reiniciar agora" })).toBeInTheDocument();
      await waitFor(() => expect(enviarContagem).toHaveBeenLastCalledWith(2)); // 1 pedido + o reinício
    } finally {
      delete (window as unknown as { podium?: unknown }).podium;
    }
  });

  it("plano 175: sessão em terminal mostra os pedidos pendentes numa faixa e acompanha queue.added e queue.decided", async () => {
    const a = pedido({ session_id: orq.id, command: "ls" });
    const b = pedido({ session_id: orq.id, command: "pwd" });
    mockDaemon((url) => (url.includes("/v1/queue") ? json({ items: [a, b] }) : ok(url)));
    render(<App />);
    const faixa = await screen.findByTestId("faixa-pedidos");
    expect(within(faixa).getAllByTestId("pedido-pendente")).toHaveLength(2);
    const ev = FakeWS.instances.find((w) => w.url.endsWith("/v1/events"))!;
    const c = pedido({ session_id: orq.id, command: "date" });
    act(() => {
      ev.open();
      ev.recv(JSON.stringify({ type: "queue.added", at: "2026-11-28T12:00:00Z", data: c }));
    });
    await waitFor(() => expect(within(screen.getByTestId("faixa-pedidos")).getAllByTestId("pedido-pendente")).toHaveLength(3));
    act(() => ev.recv(JSON.stringify({ type: "queue.decided", at: "2026-11-28T12:01:00Z", data: { ...a, status: "aprovado", reason: "dono" } })));
    await waitFor(() => expect(within(screen.getByTestId("faixa-pedidos")).getAllByTestId("pedido-pendente")).toHaveLength(2));
    expect(screen.getByTestId("faixa-pedidos")).not.toHaveTextContent("echo");
  });

  it("plano 285 (lote 20): sem a aba Para você, pedido de automação (sem sessão) e de sessão encerrada ainda se decidem pela faixa do topo de Sessões", async () => {
    const encerrada = sess({ title: "Filha que saiu", status: "encerrada" });
    const automacao = pedido({ session_id: "", kind: "automacao", command: "Reiniciar o daemon quando houver versão nova" });
    const virar = pedido({ session_id: encerrada.id, kind: "virar_orquestradora", command: "virar orquestradora" });
    const f = mockDaemon((url) => {
      if (url.includes("/v1/queue/") && url.endsWith("/decide")) return json({ ...automacao, status: "aprovado" });
      if (url.includes("/v1/queue")) return json({ items: [automacao, virar] });
      if (url.includes("/v1/sessions")) return json({ items: [orq, encerrada] });
      return ok(url);
    });
    render(<App />);
    const topo = await screen.findByTestId("pedidos-sem-sessao");
    expect(topo).toHaveTextContent("2 pedidos de sessões que já saíram");
    expect(topo).toHaveTextContent("Reiniciar o daemon quando houver versão nova");
    const cartaoAutomacao = within(topo).getAllByTestId("pedido-pendente").find((c) => c.textContent?.includes("Reiniciar o daemon"))!;
    await userEvent.click(within(cartaoAutomacao).getByRole("button", { name: "Aprovar" }));
    await waitFor(() => {
      const chamada = f.mock.calls.find((c) => String(c[0]).endsWith(`/v1/queue/${automacao.id}/decide`));
      expect(chamada).toBeTruthy();
      expect((chamada as unknown as [string, RequestInit])[1].method).toBe("POST");
    });
    await waitFor(() => expect(within(screen.getByTestId("pedidos-sem-sessao")).queryByText(/Reiniciar o daemon/)).not.toBeInTheDocument());
    expect(within(screen.getByTestId("pedidos-sem-sessao")).getByRole("button", { name: "Virar orquestradora" })).toBeInTheDocument(); // o outro continua à espera
  });

  it("plano 285 (lote 20): com uma executora expandida (lista vira a tira da orquestradora), o pedido sem sessão continua à vista e decidível no topo", async () => {
    const filha = sess({ title: "Executora A", parent_id: orq.id, status: "ativa" });
    const automacao = pedido({ session_id: "", kind: "automacao", command: "Reiniciar o daemon quando houver versão nova" });
    const f = mockDaemon((url) => {
      if (url.includes("/v1/queue/") && url.endsWith("/decide")) return json({ ...automacao, status: "aprovado" });
      if (url.includes("/v1/queue")) return json({ items: [automacao] });
      if (url.includes("/v1/sessions")) return json({ items: [orq, filha] });
      return ok(url);
    });
    render(<App />);
    const col = await screen.findByRole("complementary", { name: "Executoras" });
    await userEvent.click(within(col).getByRole("button", { name: /^Executora A/ }));
    await screen.findByTestId("rail-orquestradora"); // a lista virou a tira da orquestradora (expandida)
    const topo = await screen.findByTestId("pedidos-sem-sessao");
    await userEvent.click(within(topo).getByRole("button", { name: "Aprovar" }));
    await waitFor(() => expect(f.mock.calls.some((c) => String(c[0]).endsWith(`/v1/queue/${automacao.id}/decide`))).toBe(true));
  });

  it("notificação do sistema: aprovação pendente avisa uma vez, com texto fixo e sem o comando", async () => {
    const enviadas: { titulo: string; corpo: string }[] = [];
    class NotificationFalsa {
      static permission = "granted";
      constructor(titulo: string, o: { body: string }) {
        enviadas.push({ titulo, corpo: o.body });
      }
    }
    vi.stubGlobal("Notification", NotificationFalsa);
    mockDaemon((url) => (url.includes("/v1/queue") ? json({ items: [] }) : ok(url)));
    render(<App />);
    await screen.findByText("Revisão pós-Core");
    const ev = FakeWS.instances.find((w) => w.url.endsWith("/v1/events"))!;
    const segredo = pedido({ session_id: orq.id, risk: "alto", command: "curl -H 'Authorization: Bearer sk-ant-SEGREDO' https://x" });
    act(() => {
      ev.open();
      ev.recv(JSON.stringify({ type: "queue.added", at: "2026-11-28T12:00:00Z", data: segredo }));
      ev.recv(JSON.stringify({ type: "queue.added", at: "2026-11-28T12:00:01Z", data: segredo })); // repetido
    });
    await waitFor(() => expect(enviadas).toHaveLength(1));
    expect(enviadas[0]!.titulo).toBe("Podium: aprovação pendente");
    expect(JSON.stringify(enviadas)).not.toMatch(/SEGREDO|curl|Bearer/);
  });

  it("o total do cabeçalho vem de today_usd do resumo (não da soma das sessões)", async () => {
    mockDaemon(ok);
    render(<App />);
    expect(await screen.findByText("Hoje US$ 123,45")).toBeInTheDocument();
  });

  it("cost.updated atualiza o total de hoje na hora, sem GET novo imediato", async () => {
    const f = mockDaemon(ok);
    render(<App />);
    await screen.findByText("Hoje US$ 123,45");
    const antes = carregouResumo(f);
    const ev = FakeWS.instances.find((w) => w.url.endsWith("/v1/events"))!;
    act(() => {
      ev.open();
      ev.recv(JSON.stringify({ type: "cost.updated", at: "2026-11-28T12:00:00Z", data: { session_id: orq.id, cost_usd: 2, today_usd: 130, context_tokens: 90000 } }));
    });
    expect(await screen.findByText("Hoje US$ 130,00")).toBeInTheDocument();
    expect(carregouResumo(f)).toBe(antes);
  });

  it("sem teto configurado (plano 56: não há padrão de US$ 600): nunca avisa", async () => {
    mockDaemon(ok);
    render(<App />);
    await screen.findByText("Hoje US$ 123,45");
    expect(screen.queryByTestId("aviso-teto")).toBeNull();
  });

  it("80% do teto: aviso de atenção; 100%: aviso de teto ultrapassado; nada bloqueia", async () => {
    localStorage.setItem("podium.cap_usd", "150"); // 123,45 / 150 = 82%
    mockDaemon(ok);
    const { unmount } = render(<App />);
    const aviso = await screen.findByTestId("aviso-teto");
    expect(aviso).toHaveTextContent("Perto do teto diário: US$ 123,45 de US$ 150,00 (82%)");
    expect(aviso).toHaveTextContent("nada foi bloqueado");
    expect(screen.getByText(/perto do teto/, { selector: "span" })).toBeInTheDocument();
    unmount();
    FakeWS.reset();
    localStorage.setItem("podium.cap_usd", "100");
    render(<App />);
    expect(await screen.findByTestId("aviso-teto")).toHaveTextContent("Teto diário ultrapassado: US$ 123,45 de US$ 100,00 (123%)");
    expect(screen.getByRole("button", { name: "Sessões" })).toBeEnabled();
  });

  it("sem teto (campo vazio): nunca avisa", async () => {
    localStorage.setItem("podium.cap_usd", "");
    mockDaemon(ok);
    render(<App />);
    await screen.findByText("Hoje US$ 123,45");
    expect(screen.queryByTestId("aviso-teto")).toBeNull();
  });

  it("Dashboard: abre pela navegação e reaproveita o resumo já carregado (um GET só)", async () => {
    const f = mockDaemon(ok);
    render(<App />);
    await screen.findByText("Hoje US$ 123,45");
    await userEvent.click(screen.getByRole("button", { name: "Dashboard" }));
    const dash = await screen.findByTestId("dashboard");
    expect(within(await within(dash).findByRole("group", { name: "Últimos 7 dias" })).getByText("US$ 1.234,50")).toBeInTheDocument();
    expect(carregouResumo(f)).toBe(1);
  });

  it("aba Custo da sessão mostra o resumo da sessão e volta para o Terminal", async () => {
    mockDaemon((url) => (url.includes(`/v1/cost/sessions/${orq.id}`) || url.includes(`/v1/sessions/${orq.id}/cost`) ? json({ session_id: orq.id, total_usd: 5.24, by_model: [], by_executor: [], by_task: [] }) : ok(url)));
    render(<App />);
    await screen.findByTestId("terminal-mock");
    await userEvent.click(screen.getByRole("tab", { name: "Custo" }));
    expect(await screen.findByTestId("total-usd")).toHaveTextContent("US$ 5,24");
    await userEvent.click(screen.getByRole("tab", { name: "Terminal" }));
    expect(await screen.findByTestId("terminal-mock")).toBeInTheDocument();
  });

  describe("orquestradora (plano 04)", () => {
    const k1 = sess({ title: "Executora A", parent_id: orq.id, status: "ativa" });
    const k2 = sess({ title: "Executora B", parent_id: orq.id, status: "precisa_voce" });
    const normal = sess({ title: "Sessão normal", area: "pessoal", status: "parada" });

    /** Daemon com orquestradora, duas executoras e uma sessão normal; `orchestrator` responde à marcação. */
    function daemonComArvore(marcar: (url: string, init?: RequestInit) => Response) {
      const f = vi.fn(async (url: string, init?: RequestInit) => {
        const u = String(url);
        if (u.includes("/orchestrator")) return marcar(u, init);
        if (u.includes("/v1/cost/summary")) return json(resumo);
        if (u.includes("/v1/sessions")) return json({ items: [orq, k1, k2, normal] });
        return json({ error: { code: "not_found", message: "?" } }, 404);
      });
      vi.stubGlobal("fetch", f);
      return f;
    }

    const naLista = (t: string) => within(screen.getByRole("complementary", { name: "Sessões" })).getByText(t).closest("button")!;

    const corpoDe = (f: ReturnType<typeof daemonComArvore>) =>
      f.mock.calls.filter((c) => String(c[0]).includes("/orchestrator")).map((c) => JSON.parse(String((c[1] as RequestInit).body)));

    it("plano 71: com executora viva, 'Voltar a normal' fica desabilitado, com a explicação visível, e clicar não chama a API", async () => {
      const f = daemonComArvore(() => json({ ...orq, orchestrator: false }));
      render(<App />);
      await screen.findByText("Executora A");
      fireEvent.contextMenu(naLista("Revisão pós-Core"));
      const item = screen.getByRole("menuitem", { name: /Voltar a normal/ });
      expect(item).toHaveAttribute("aria-disabled", "true");
      expect(screen.getByText("Encerre ou conclua as 2 executoras vivas antes de voltar a normal.")).toBeVisible();
      await userEvent.click(item);
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(corpoDe(f)).toEqual([]);
      expect(screen.getByRole("menu")).toBeInTheDocument(); // o menu não fecha nem age
    });

    it("plano 71: lista local velha (sem executoras) e 409 do daemon: o texto do daemon aparece e nada abre", async () => {
      const velha = sess({ title: "Orq velha", orchestrator: true, status: "parada" });
      const f = vi.fn(async (url: string) => {
        const u = String(url);
        if (u.includes("/orchestrator")) return json({ error: { code: "orchestrator_has_children", message: "a sessão ainda tem 1 executora viva: encerre ou conclua a executora antes de voltar a normal" } }, 409);
        if (u.includes("/v1/cost/summary")) return json(resumo);
        return json({ items: [velha] }); // a lista local acha que não há executoras
      });
      vi.stubGlobal("fetch", f);
      render(<App />);
      await screen.findByTestId("terminal-mock");
      fireEvent.contextMenu(naLista("Orq velha"));
      await userEvent.click(screen.getByRole("menuitem", { name: "Voltar a normal" }));
      expect(await screen.findByText(/ainda tem 1 executora viva/)).toBeInTheDocument();
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });

    it("sessão parada vira orquestradora direto, sem diálogo", async () => {
      const f = daemonComArvore(() => json({ ...normal, orchestrator: true }));
      render(<App />);
      await screen.findByText("Sessão normal");
      fireEvent.contextMenu(naLista("Sessão normal"));
      await userEvent.click(screen.getByRole("menuitem", { name: "Tornar orquestradora" }));
      await waitFor(() => expect(corpoDe(f)).toEqual([{ orchestrator: true }]));
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });

    describe("sessão em turno", () => {
      const trabalhando = sess({ title: "Em turno", area: "pessoal", status: "ativa" });
      function daemonEmTurno() {
        const f = vi.fn(async (url: string) => {
          const u = String(url);
          if (u.includes("/orchestrator")) return json({ ...trabalhando, orchestrator: true });
          if (u.includes("/v1/cost/summary")) return json(resumo);
          return json({ items: [trabalhando] });
        });
        vi.stubGlobal("fetch", f);
        return f;
      }
      const abrirDialogo = async () => {
        render(<App />);
        await screen.findByTestId("terminal-mock");
        fireEvent.contextMenu(naLista("Em turno"));
        await userEvent.click(screen.getByRole("menuitem", { name: "Tornar orquestradora" }));
        return within(await screen.findByRole("dialog", { name: "Interromper o turno e virar orquestradora?" }));
      };

      it("'Interromper e virar' manda interrupt=true", async () => {
        const f = daemonEmTurno();
        const dlg = await abrirDialogo();
        expect(corpoDe(f)).toEqual([]);
        await userEvent.click(dlg.getByRole("button", { name: "Interromper e virar" }));
        await waitFor(() => expect(corpoDe(f)).toEqual([{ orchestrator: true, interrupt: true }]));
      });

      it("'Esperar o turno acabar' marca sem interromper", async () => {
        const f = daemonEmTurno();
        const dlg = await abrirDialogo();
        await userEvent.click(dlg.getByRole("button", { name: "Esperar o turno acabar" }));
        await waitFor(() => expect(corpoDe(f)).toEqual([{ orchestrator: true }]));
      });

      it("erro do daemon vira aviso e o diálogo fecha para tentar de novo", async () => {
        const f = vi.fn(async (url: string) => {
          const u = String(url);
          if (u.includes("/orchestrator")) return json({ error: { code: "conflict", message: "a sessão está sendo movida de conta: espere terminar" } }, 409);
          if (u.includes("/v1/cost/summary")) return json(resumo);
          return json({ items: [trabalhando] });
        });
        vi.stubGlobal("fetch", f);
        render(<App />);
        await screen.findByTestId("terminal-mock");
        fireEvent.contextMenu(naLista("Em turno"));
        await userEvent.click(screen.getByRole("menuitem", { name: "Tornar orquestradora" }));
        const dlg = within(await screen.findByRole("dialog"));
        await userEvent.click(dlg.getByRole("button", { name: "Interromper e virar" }));
        expect(await screen.findByTestId("aviso-orquestradora")).toHaveTextContent(/movida de conta/);
      });
    });

    it("abrir uma executora: a orquestradora vira tira, o Chat é a última aba e dá para voltar", async () => {
      daemonComArvore(() => json({}));
      const u = userEvent.setup();
      render(<App />);
      await screen.findByText("Revisão pós-Core");
      expect(screen.queryByTestId("rail-orquestradora")).not.toBeInTheDocument();
      expect(screen.queryByRole("tab", { name: "Chat" })).not.toBeInTheDocument(); // orquestradora aberta: sem aba Chat
      await u.click((await screen.findByText("Executora A")).closest("button")!); // a coluna de executoras entra um render depois da lista (a seleção inicial é feita por efeito)
      const tira = await screen.findByTestId("rail-orquestradora");
      expect(tira).toHaveAccessibleName("Voltar para a orquestradora Revisão pós-Core");
      expect(screen.queryByRole("complementary", { name: "Sessões" })).not.toBeInTheDocument();
      const abas = screen.getAllByRole("tab").map((t) => t.textContent);
      expect(abas.slice(-1)).toEqual(["Chat"]);
      expect(screen.getByTestId("terminal-mock")).toHaveTextContent(k1.id);
      await u.click(screen.getByRole("tab", { name: "Chat" })); // o chat é o terminal da orquestradora
      expect(screen.getByTestId("terminal-mock")).toHaveTextContent(orq.id);
      await u.click(tira);
      expect(screen.queryByTestId("rail-orquestradora")).not.toBeInTheDocument();
      expect(screen.getByRole("complementary", { name: "Sessões" })).toBeInTheDocument();
      expect(screen.getByTestId("terminal-mock")).toHaveTextContent(orq.id);
    });

    it("Esc volta à orquestradora quando o foco não está no terminal", async () => {
      daemonComArvore(() => json({}));
      const u = userEvent.setup();
      render(<App />);
      await screen.findByText("Revisão pós-Core");
      await u.click((await screen.findByText("Executora B")).closest("button")!); // idem: espera a coluna de executoras
      await screen.findByTestId("rail-orquestradora");
      await u.keyboard("{Escape}");
      expect(screen.queryByTestId("rail-orquestradora")).not.toBeInTheDocument();
    });

    it("muitas executoras não quebram o layout: lista rola dentro da coluna e nada fixa largura da página", async () => {
      const muitas = Array.from({ length: 40 }, (_, i) => sess({ title: `Exec ${i}`, parent_id: orq.id }));
      vi.stubGlobal("fetch", vi.fn(async (url: string) => (String(url).includes("/v1/cost/summary") ? json(resumo) : json({ items: [orq, ...muitas] }))));
      render(<App />);
      await screen.findByText("Exec 39");
      const col = screen.getByRole("complementary", { name: "Executoras" });
      expect(col.className).toMatch(/\bmax-h-\[40vh\]/); // empilhada no estreito, com teto de altura
      expect(col.className).toMatch(/\bmd:w-\[var\(--col-dir/); // lado a lado só de md para cima
      expect(col.querySelector(".scroll-y")).not.toBeNull(); // rolagem vertical da coluna, não da página (plano 173: sem horizontal)
      expect(col).toHaveTextContent("40 rodando");
    });
  });

  describe("largura das colunas (plano 14, item A)", () => {
    const colunas = () => screen.getByTestId("colunas");
    const montar = async () => {
      mockDaemon(ok);
      render(<App />);
      await screen.findByTestId("terminal-mock");
    };

    it("sem nada salvo usa o padrão (320 / 300 px, plano 267)", async () => {
      await montar();
      expect(colunas().style.getPropertyValue("--col-esq")).toBe("320px");
      expect(colunas().style.getPropertyValue("--col-dir")).toBe("300px");
    });

    it("restaura a largura salva e ignora lixo no localStorage", async () => {
      localStorage.setItem("podium.layout.v1", JSON.stringify({ esq: 260, dir: 410 }));
      await montar();
      expect(colunas().style.getPropertyValue("--col-esq")).toBe("260px");
      expect(colunas().style.getPropertyValue("--col-dir")).toBe("410px");
    });

    it("valor inválido salvo: padrão, sem erro", async () => {
      localStorage.setItem("podium.layout.v1", "{quebrado");
      await montar();
      expect(colunas().style.getPropertyValue("--col-esq")).toBe("320px");
    });

    it("setas na alça mudam a largura e gravam; duplo clique volta ao padrão", async () => {
      await montar();
      const alca = screen.getByRole("separator", { name: "Largura da coluna Sessões" });
      fireEvent.keyDown(alca, { key: "ArrowRight" });
      fireEvent.keyDown(alca, { key: "ArrowRight" });
      expect(colunas().style.getPropertyValue("--col-esq")).toBe("352px");
      expect(alca).toHaveAttribute("aria-valuenow", "352");
      expect(JSON.parse(localStorage.getItem("podium.layout.v1")!)).toEqual({ esq: 352, dir: 300 });
      fireEvent.doubleClick(alca);
      expect(colunas().style.getPropertyValue("--col-esq")).toBe("320px");
      expect(JSON.parse(localStorage.getItem("podium.layout.v1")!).esq).toBe(320);
    });

    it("a alça da direita: seta esquerda alarga a coluna Executoras", async () => {
      await montar();
      fireEvent.keyDown(screen.getByRole("separator", { name: "Largura da coluna Executoras" }), { key: "ArrowLeft" });
      expect(colunas().style.getPropertyValue("--col-dir")).toBe("316px");
    });
  });

  describe("modo foco (plano 14, item C)", () => {
    it("clique na sessão não foca o terminal; Enter foca; Ctrl+Q devolve o teclado à lista e a borda acompanha", async () => {
      mockDaemon(ok);
      const u = userEvent.setup();
      render(<App />);
      const term = await screen.findByTestId("terminal-mock");
      const cartao = document.querySelector<HTMLElement>(`[data-session-id="${orq.id}"]`)!;
      expect(term).toHaveAttribute("data-focar", "nao");
      await u.click(cartao);
      expect(screen.getByTestId("terminal-mock")).toHaveAttribute("data-focar", "nao");

      cartao.focus();
      await u.keyboard("{Enter}");
      expect(screen.getByTestId("terminal-mock")).toHaveAttribute("data-focar", "sim");

      const centro = screen.getByRole("main", { name: "Terminal" });
      expect(centro.className).toMatch(/\bborder-border\b/);
      await u.click(screen.getByText("mock-ganhou-foco"));
      expect(centro.className).toMatch(/\bborder-primary\b/);

      await u.click(screen.getByText("mock-ctrl-q"));
      expect(centro.className).toMatch(/\bborder-border\b/);
      expect(screen.getByTestId("terminal-mock")).toHaveAttribute("data-focar", "nao");
      expect(document.activeElement).toBe(cartao);
    });

    it("Ctrl+K com o foco no terminal não abre a paleta (é da sessão); ⌘K abre", async () => {
      mockDaemon(ok);
      render(<App />);
      await screen.findByTestId("terminal-mock");
      const xterm = document.createElement("div");
      xterm.className = "xterm";
      const ta = document.createElement("textarea");
      xterm.appendChild(ta);
      document.body.appendChild(xterm);
      fireEvent.keyDown(ta, { key: "k", ctrlKey: true });
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      fireEvent.keyDown(ta, { key: "k", metaKey: true });
      expect(await screen.findByRole("dialog")).toBeInTheDocument();
      xterm.remove();
    });
  });
});

describe("Primeiros passos (plano 56)", () => {
  const it_ = (id: string, estado: string, essencial = true) => ({ id, titulo: id === "agente" ? "Um agente instalado" : id, estado, essencial, mensagem: `m ${id}` });
  const diag = (agente: string, conta = "ok") => ({ items: [it_("daemon", "ok"), it_("agente", agente), it_("conta", conta)], essencial_ok: agente === "ok" && conta === "ok" });
  let setupResp: () => Response;
  const daemon = (url: string) => (url.includes("/v1/setup") ? setupResp() : url.includes("/v1/cost/summary") ? json(resumo) : url.includes("/v1/sessions") ? json({ items: [orq] }) : json({ items: [] }));

  beforeEach(() => {
    limparContas(); // o cache de contas é do módulo: sobra de teste anterior apareceria na etapa 2
    localStorage.clear();
    resumo = summary();
    localStorage.setItem("podium.config", JSON.stringify({ addr: "http://127.0.0.1:7420", token: "tok" }));
    FakeWS.reset();
    vi.stubGlobal("WebSocket", FakeWS);
    vi.stubGlobal("matchMedia", undefined);
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    delete (window as unknown as { podium?: unknown }).podium;
  });

  it("sem o essencial, a tela Primeiros passos toma o lugar do app e não tem como pular", async () => {
    setupResp = () => json(diag("falta"));
    mockDaemon(daemon);
    render(<App />);
    expect(await screen.findByTestId("primeiros-passos")).toBeInTheDocument();
    expect(screen.queryByTestId("shell")).toBeNull();
    expect(screen.getByRole("button", { name: "Concluir" })).toBeDisabled();
    expect(screen.getByTestId("faltam")).toHaveTextContent("Um agente instalado");
  });

  it("com o essencial ok o app abre direto, sem tela forçada", async () => {
    setupResp = () => json(diag("ok"));
    mockDaemon(daemon);
    render(<App />);
    expect(await screen.findByTestId("shell")).toBeInTheDocument();
    expect(screen.queryByTestId("primeiros-passos")).toBeNull();
  });

  it("daemon antigo sem /v1/setup (404) ou resposta que não é diagnóstico: não bloqueia", async () => {
    setupResp = () => json({ error: { code: "not_found", message: "?" } }, 404);
    mockDaemon(daemon);
    const { unmount } = render(<App />);
    expect(await screen.findByTestId("shell")).toBeInTheDocument();
    expect(screen.queryByTestId("primeiros-passos")).toBeNull();
    unmount();
    FakeWS.reset();
    setupResp = () => json({ items: [orq] });
    render(<App />);
    expect(await screen.findByTestId("shell")).toBeInTheDocument();
    expect(screen.queryByTestId("primeiros-passos")).toBeNull();
  });

  it("a paleta reabre Primeiros passos mesmo com tudo ok, e Concluir volta ao app", async () => {
    setupResp = () => json(diag("ok"));
    mockDaemon(daemon);
    render(<App />);
    await screen.findByTestId("terminal-mock");
    fireEvent.keyDown(document, { key: "k", metaKey: true });
    await userEvent.type(await screen.findByLabelText("Buscar ações e sessões"), "primeiros");
    await userEvent.click(await screen.findByText(/Primeiros passos: conferir/));
    expect(await screen.findByTestId("primeiros-passos")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Concluir" }));
    expect(await screen.findByTestId("shell")).toBeInTheDocument();
  });

  it("quando o essencial passa a ok, a tela sai sozinha na releitura", async () => {
    let falta = true;
    setupResp = () => json(diag(falta ? "falta" : "ok"));
    mockDaemon(daemon);
    render(<App />);
    await screen.findByTestId("primeiros-passos");
    falta = false;
    await userEvent.click(screen.getAllByRole("button", { name: "Verificar de novo" })[0]);
    expect(await screen.findByTestId("shell")).toBeInTheDocument();
  });

  it("Electron sem daemon e sem sessões: mostra como ligar, não o formulário de endereço e token", async () => {
    (window as unknown as { podium: unknown }).podium = { getConfig: async () => ({ addr: "http://127.0.0.1:7420", token: "tok" }), setConfig: async () => undefined };
    mockDaemon(() => {
      throw new TypeError("fetch failed");
    });
    render(<App />);
    expect(await screen.findByTestId("daemon-fora-do-ar")).toBeInTheDocument();
    expect(screen.getByText(/launchctl bootstrap/)).toBeInTheDocument();
  });

  it("Electron sem configuração (daemon nunca rodou): também mostra como ligar", async () => {
    localStorage.clear();
    (window as unknown as { podium: unknown }).podium = { getConfig: async () => null, setConfig: async () => undefined };
    render(<App />);
    expect(await screen.findByTestId("daemon-fora-do-ar")).toBeInTheDocument();
  });
});
