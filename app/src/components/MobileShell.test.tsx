import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { QueueItem } from "@contrato/types";
import { FakeWS, pedido, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { MobileShell } from "./MobileShell";

const cfg = { addr: "https://mac.tail1234.ts.net", token: "tok-disp" };
const parada = sess({ title: "Sessão parada", status: "parada", updated_at: "2026-11-29T12:00:00Z" });
const pede = sess({ title: "Pede aprovação", status: "precisa_voce", updated_at: "2026-11-29T09:00:00Z" });
const ativa = sess({ title: "Sessão ativa", status: "ativa", updated_at: "2026-11-29T11:00:00Z" });

let fila: QueueItem[];
let conversa: string;
const chamadas: { url: string; method: string; body?: string; auth?: string }[] = [];

function daemon(over: (url: string, init?: RequestInit) => Response | undefined = () => undefined) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      chamadas.push({ url: String(url), method: init?.method ?? "GET", body: init?.body as string | undefined, auth: (init?.headers as Record<string, string> | undefined)?.Authorization });
      const o = over(String(url), init);
      if (o) return o;
      const u = String(url);
      if (u.includes("/v1/cost/summary")) return json(summary());
      if (u.includes("/v1/queue") && (init?.method ?? "GET") === "GET") return json({ items: fila });
      if (u.includes("/v1/sessions") && u.includes("/output")) return json({ session_id: "x", status: "ativa", text: conversa, truncated: false, source: "transcript" });
      if (u.includes("/input")) return json({ accepted: true });
      if (u.includes("/v1/sessions")) return json({ items: [parada, pede, ativa] });
      return json({ error: { code: "not_found", message: "?" } }, 404);
    }),
  );
}

beforeEach(() => {
  chamadas.length = 0;
  fila = [];
  conversa = "Você: oi\nClaude: olá";
  FakeWS.reset();
  vi.stubGlobal("WebSocket", FakeWS);
  daemon();
});
afterEach(() => vi.unstubAllGlobals());

async function abreLista() {
  render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
  await screen.findByText("Pede aprovação");
}

describe("MobileShell: sessões", () => {
  it("'precisa de você' vem primeiro, depois ativa e parada; cada uma diz o status em texto", async () => {
    await abreLista();
    const itens = within(screen.getByRole("list", { name: "Sessões" })).getAllByRole("button");
    expect(itens.map((b) => b.textContent)).toEqual([expect.stringContaining("Pede aprovação"), expect.stringContaining("Sessão ativa"), expect.stringContaining("Sessão parada")]);
    expect(itens[0]).toHaveTextContent("precisa de você");
  });

  it("toda chamada ao daemon leva o token do dispositivo e vai ao endereço pareado", async () => {
    await abreLista();
    const api = chamadas.filter((c) => c.url.startsWith(cfg.addr + "/v1/"));
    expect(api.length).toBeGreaterThan(0);
    expect(api.every((c) => c.auth === "Bearer tok-disp")).toBe(true);
  });

  it("estado vazio", async () => {
    daemon((u) => (u.endsWith("/v1/sessions") ? json({ items: [] }) : undefined));
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    expect(await screen.findByTestId("sem-sessoes")).toBeInTheDocument();
  });
});

describe("MobileShell: chat", () => {
  it("abre a conversa lida do transcript (como texto) e mostra o botão de voltar", async () => {
    conversa = "Você: <img src=x onerror=alert(1)>";
    await abreLista();
    await userEvent.click(screen.getByText("Sessão ativa"));
    const caixa = await screen.findByTestId("conversa");
    await waitFor(() => expect(caixa).toHaveTextContent("<img src=x onerror=alert(1)>"));
    expect(document.querySelector("img")).toBeNull();
    expect(chamadas.some((c) => c.url.includes("/output?bytes=32768&source=transcript"))).toBe(true);
    await userEvent.click(screen.getByRole("button", { name: "Voltar para as sessões" }));
    expect(screen.getByRole("list", { name: "Sessões" })).toBeInTheDocument();
  });

  it("enviar prompt chama /input com o texto e limpa só se o daemon aceitou", async () => {
    await abreLista();
    await userEvent.click(screen.getByText("Sessão ativa"));
    const campo = await screen.findByLabelText("Mensagem para a sessão");
    await userEvent.type(campo, "continua");
    await userEvent.click(screen.getByRole("button", { name: "Enviar" }));
    await waitFor(() => expect(campo).toHaveValue(""));
    const env = chamadas.find((c) => c.url.includes("/input"))!;
    expect(env.method).toBe("POST");
    expect(JSON.parse(env.body!)).toEqual({ text: "continua" });
  });

  it("falha ao enviar mantém o texto digitado e avisa", async () => {
    daemon((u) => (u.includes("/input") ? json({ error: { code: "session_busy", message: "A sessão não aceita agora." } }, 409) : undefined));
    await abreLista();
    await userEvent.click(screen.getByText("Sessão ativa"));
    const campo = await screen.findByLabelText("Mensagem para a sessão");
    await userEvent.type(campo, "continua");
    await userEvent.click(screen.getByRole("button", { name: "Enviar" }));
    expect(await screen.findByText("A sessão não aceita agora.")).toBeInTheDocument();
    expect(campo).toHaveValue("continua");
  });

  it("sessão encerrada não oferece enviar", async () => {
    const enc = sess({ title: "Velha", status: "encerrada" });
    daemon((u) => (u.endsWith("/v1/sessions") ? json({ items: [enc] }) : undefined));
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    await userEvent.click(await screen.findByText("Velha"));
    expect(await screen.findByText(/Sessão encerrada/)).toBeInTheDocument();
    expect(screen.queryByLabelText("Mensagem para a sessão")).toBeNull();
  });
});

// Plano 175: a aba Fila saiu; o pedido aparece na sessão a que pertence (aqui, sessão em terminal: faixa acima do texto).
describe("MobileShell: pedidos na sessão (sem aba Fila)", () => {
  async function abreSessao() {
    await abreLista();
    await userEvent.click(screen.getByText("Pede aprovação"));
    return await screen.findByTestId("faixa-pedidos");
  }

  it("não há aba Fila nem Esforços; o item Sessões leva o número de sessões que esperam", async () => {
    fila = [pedido({ session_id: pede.id, command: "ls" }), pedido({ session_id: pede.id, command: "pwd" })];
    await abreLista();
    const nav = screen.getByRole("navigation", { name: "Seções" });
    expect(within(nav).queryByRole("button", { name: /^Fila/ })).toBeNull();
    expect(within(nav).queryByRole("button", { name: /Esforços/ })).toBeNull();
    // 'pede' (precisa_voce, com 2 pedidos) conta 1; o 'parada' e o 'ativa' não esperam
    expect(await screen.findByTestId("contagem-sessoes")).toHaveTextContent("1");
  });

  it("mostra o comando como texto na faixa da sessão; risco baixo: um toque em Aprovar decide", async () => {
    const it = pedido({ session_id: pede.id, risk: "baixo", command: "ls -la <b>x</b>" });
    fila = [it];
    daemon((u) => (u.includes("/decide") ? json({ ...it, status: "aprovado", reason: "dono" }) : undefined));
    const faixa = await abreSessao();
    expect(faixa).toHaveTextContent("ls -la <b>x</b>");
    expect(document.querySelector("b")).toBeNull();
    await userEvent.click(within(faixa).getByRole("button", { name: "Aprovar" }));
    await waitFor(() => expect(screen.queryByTestId("faixa-pedidos")).toBeNull());
    expect(JSON.parse(chamadas.find((c) => c.url.includes("/decide"))!.body!)).toEqual({ decision: "aprovar" });
  });

  it("risco ALTO exige segundo toque: o primeiro só arma", async () => {
    const it = pedido({ session_id: pede.id, risk: "alto", command: "rm -rf dist" });
    fila = [it];
    daemon((u) => (u.includes("/decide") ? json({ ...it, status: "aprovado", reason: "dono" }) : undefined));
    await abreSessao();
    await userEvent.click(screen.getByRole("button", { name: "Aprovar" }));
    expect(chamadas.some((c) => c.url.includes("/decide"))).toBe(false);
    await userEvent.click(screen.getByRole("button", { name: "Entendo o risco alto: confirmar" }));
    await waitFor(() => expect(chamadas.some((c) => c.url.includes("/decide"))).toBe(true));
  });

  it("recusar risco alto não pede confirmação extra", async () => {
    const it = pedido({ session_id: pede.id, risk: "alto", command: "rm -rf dist" });
    fila = [it];
    daemon((u) => (u.includes("/decide") ? json({ ...it, status: "negado", reason: "dono" }) : undefined));
    await abreSessao();
    await userEvent.click(screen.getByRole("button", { name: "Recusar" }));
    await waitFor(() => expect(JSON.parse(chamadas.find((c) => c.url.includes("/decide"))!.body!)).toEqual({ decision: "negar" }));
  });

  it("pedido para virar orquestradora: cartão com os dois botões; Continuar aqui nega", async () => {
    const it = pedido({ session_id: pede.id, kind: "virar_orquestradora", command: "duas frentes: relatório e login" });
    fila = [it];
    daemon((u) => (u.includes("/decide") ? json({ ...it, status: "negado", reason: "dono" }) : undefined));
    await abreSessao();
    const cartao = await screen.findByTestId("cartao-virar-orquestradora");
    expect(cartao).toHaveTextContent("duas frentes: relatório e login");
    await userEvent.click(within(cartao).getByRole("button", { name: "Continuar aqui" }));
    await waitFor(() => expect(JSON.parse(chamadas.find((c) => c.url.includes("/decide"))!.body!)).toEqual({ decision: "negar" }));
  });

  it("pergunta não vira botão na faixa (responde-se na sessão)", async () => {
    fila = [pedido({ session_id: pede.id, kind: "pergunta", command: "Qual pasta?" })];
    await abreLista();
    await userEvent.click(screen.getByText("Pede aprovação"));
    expect(screen.queryByTestId("faixa-pedidos")).toBeNull();
  });

  it("os botões de decisão têm pelo menos 44 px de altura mínima (alvo de toque)", async () => {
    fila = [pedido({ session_id: pede.id, command: "ls" })];
    await abreSessao();
    for (const nome of ["Aprovar", "Recusar"]) expect(await screen.findByRole("button", { name: nome })).toHaveClass("min-h-[44px]");
  });

  it("item já decidido em outro lugar (409) mostra o erro no cartão, sem fingir sucesso", async () => {
    fila = [pedido({ session_id: pede.id, command: "ls" })];
    daemon((u) => (u.includes("/decide") ? json({ error: { code: "conflict", message: "já decidido" } }, 409) : undefined));
    await abreSessao();
    await userEvent.click(screen.getByRole("button", { name: "Aprovar" }));
    expect(await screen.findByTestId("ask-erro")).toBeInTheDocument();
    expect(screen.getByTestId("faixa-pedidos")).toBeInTheDocument();
  });

  it("pedido de sessão que já saiu (sem mãe) aparece numa linha no topo da lista de Sessões", async () => {
    fila = [pedido({ session_id: "0192f000-0000-7000-8000-00000000ffff", command: "echo orfao" })];
    await abreLista();
    expect(await screen.findByTestId("pedidos-sem-sessao")).toHaveTextContent("echo orfao");
  });
});

describe("MobileShell: conexão", () => {
  it("sem rede: avisa 'sem conexão', desliga o envio e não inventa fila", async () => {
    await abreLista();
    await userEvent.click(screen.getByText("Sessão ativa"));
    await screen.findByLabelText("Mensagem para a sessão");
    act(() => {
      Object.defineProperty(navigator, "onLine", { configurable: true, value: false });
      window.dispatchEvent(new Event("offline"));
    });
    expect(await screen.findByTestId("sem-conexao")).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("Mensagem para a sessão"), "x");
    expect(screen.getByRole("button", { name: "Enviar" })).toBeDisabled();
    act(() => {
      Object.defineProperty(navigator, "onLine", { configurable: true, value: true });
      window.dispatchEvent(new Event("online"));
    });
    await waitFor(() => expect(screen.queryByTestId("sem-conexao")).toBeNull());
  });

  it("token recusado (revogado): explica e deixa esquecer o acesso guardado", async () => {
    daemon((u) => (u.endsWith("/v1/sessions") ? json({ error: { code: "unauthorized", message: "x" } }, 401) : undefined));
    localStorage.setItem("podium.config", JSON.stringify(cfg));
    const onEsquecer = vi.fn();
    render(<MobileShell cfg={cfg} onEsquecer={onEsquecer} />);
    expect(await screen.findByRole("alert")).toHaveTextContent("perdeu o acesso");
    await userEvent.click(screen.getByRole("button", { name: "Esquecer este dispositivo" }));
    expect(localStorage.getItem("podium.config")).toBeNull();
    expect(onEsquecer).toHaveBeenCalled();
  });

  it("reconexão do WebSocket refaz a fila pelo GET, sem duplicar itens", async () => {
    const it = pedido({ session_id: pede.id, command: "ls" });
    fila = [it];
    await abreLista();
    await screen.findByTestId("contagem-sessoes");
    const ws = FakeWS.instances.at(-1)!;
    act(() => ws.open());
    act(() => ws.drop());
    await act(async () => {
      await new Promise((r) => setTimeout(r, 1200));
    });
    const novo = FakeWS.instances.at(-1)!;
    act(() => novo.open());
    await userEvent.click(screen.getByText("Pede aprovação"));
    expect(await screen.findAllByTestId("pedido-pendente")).toHaveLength(1);
  });
});

describe("MobileShell: aparelho", () => {
  it("esquecer pede confirmação e só então apaga o acesso", async () => {
    localStorage.setItem("podium.config", JSON.stringify(cfg));
    const onEsquecer = vi.fn();
    render(<MobileShell cfg={cfg} onEsquecer={onEsquecer} />);
    await userEvent.click(screen.getByRole("button", { name: "Aparelho" }));
    await userEvent.click(screen.getByRole("button", { name: "Esquecer este dispositivo" }));
    expect(localStorage.getItem("podium.config")).not.toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Sim, esquecer" }));
    await waitFor(() => expect(onEsquecer).toHaveBeenCalled());
    expect(localStorage.getItem("podium.config")).toBeNull();
  });

  it("notificações em navegador sem suporte explicam o que fazer, sem botão", async () => {
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Aparelho" }));
    expect(await screen.findByTestId("texto-push")).toHaveTextContent("Instale o Podium na tela inicial");
    expect(screen.queryByRole("button", { name: /avisos/i })).toBeNull();
  });
});

describe("MobileShell: conversa aberta por evento (plano 246)", () => {
  const saidas = () => chamadas.filter((c) => c.url.includes("/output")).length;

  it("parada com a conversa aberta não relê a cada 4 s; evento da sessão atualiza em < 2 s; poll lento só como rede", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const u = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    await abreLista();
    await u.click(screen.getByRole("button", { name: /Sessão ativa/ }));
    await screen.findByText(/olá/);
    const ws = FakeWS.instances[0];
    ws.open();
    await waitFor(() => expect(saidas()).toBeGreaterThan(0));
    try {
      const antes = saidas();
      await act(async () => { await vi.advanceTimersByTimeAsync(55_000); });
      expect(saidas() - antes).toBe(0); // 55 s parado: nenhuma leitura (antes eram ~15)
      conversa = "Você: oi\nClaude: olá\nClaude: mensagem nova";
      await act(async () => {
        ws.recv(JSON.stringify({ type: "session.status", at: "2026-11-30T12:00:00Z", data: { session_id: ativa.id, status: "ativa" } }));
        await vi.advanceTimersByTimeAsync(500);
      });
      expect(screen.getByText(/mensagem nova/)).toBeInTheDocument();
      // evento de outra sessão não relê
      const n = saidas();
      await act(async () => {
        ws.recv(JSON.stringify({ type: "session.status", at: "2026-11-30T12:00:01Z", data: { session_id: parada.id, status: "parada" } }));
        await vi.advanceTimersByTimeAsync(500);
      });
      expect(saidas()).toBe(n);
      // rede de segurança: 60 s sem evento relê uma vez
      await act(async () => { await vi.advanceTimersByTimeAsync(10_000); });
      expect(saidas() - n).toBe(1);
    } finally {
      vi.useRealTimers();
    }
  });
});
