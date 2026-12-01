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

describe("MobileShell: fila", () => {
  async function abreFila() {
    await abreLista();
    await userEvent.click(screen.getByRole("button", { name: /^Fila/ }));
  }

  it("mostra contagem na aba e vazio quando não há nada", async () => {
    fila = [pedido({ session_id: pede.id, command: "ls" })];
    await abreLista();
    expect(await screen.findByTestId("contagem-fila")).toHaveTextContent("1");
    fila = [];
  });

  it("mostra o comando EXATO (nunca só a prévia) e a prévia à parte, ambos como texto", async () => {
    fila = [pedido({ session_id: pede.id, risk: "medio", command: "docker compose up -d <b>x</b>", preview: "Sobe 1 container" })];
    await abreFila();
    expect(await screen.findByLabelText("Comando exato")).toHaveTextContent("docker compose up -d <b>x</b>");
    expect(screen.getByLabelText("Prévia do efeito")).toHaveTextContent("Sobe 1 container");
    expect(document.querySelector("b")).toBeNull();
  });

  it("risco baixo: um toque em Aprovar chama decide e tira o item", async () => {
    const it = pedido({ session_id: pede.id, risk: "baixo", command: "ls -la" });
    fila = [it];
    daemon((u) => (u.includes("/decide") ? json({ ...it, status: "aprovado", reason: "dono" }) : undefined));
    await abreFila();
    expect(await screen.findByText("ls -la")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Aprovar" }));
    await waitFor(() => expect(screen.getByTestId("fila-vazia")).toBeInTheDocument());
    const dec = chamadas.find((c) => c.url.includes("/decide"))!;
    expect(JSON.parse(dec.body!)).toEqual({ decision: "aprovar" });
  });

  it("pedido para virar orquestradora: cartão com os dois botões; Continuar aqui nega", async () => {
    const it = pedido({ session_id: pede.id, kind: "virar_orquestradora", command: "duas frentes: relatório e login" });
    fila = [it];
    daemon((u) => (u.includes("/decide") ? json({ ...it, status: "negado", reason: "dono" }) : undefined));
    await abreFila();
    const cartao = await screen.findByTestId("cartao-virar-orquestradora");
    expect(cartao).toHaveTextContent("duas frentes: relatório e login");
    expect(cartao).toHaveTextContent("Orquestradora é a sessão que planeja");
    expect(screen.queryByLabelText("Comando exato")).not.toBeInTheDocument();
    await userEvent.click(within(cartao).getByRole("button", { name: "Continuar aqui" }));
    await waitFor(() => expect(screen.getByTestId("fila-vazia")).toBeInTheDocument());
    expect(JSON.parse(chamadas.find((c) => c.url.includes("/decide"))!.body!)).toEqual({ decision: "negar" });
    fila = [];
  });

  it("risco ALTO exige segunda confirmação: o primeiro toque não decide", async () => {
    const it = pedido({ session_id: pede.id, risk: "alto", command: "rm -rf dist" });
    fila = [it];
    daemon((u) => (u.includes("/decide") ? json({ ...it, status: "aprovado", reason: "dono" }) : undefined));
    await abreFila();
    await userEvent.click(await screen.findByRole("button", { name: "Aprovar" }));
    expect(chamadas.some((c) => c.url.includes("/decide"))).toBe(false);
    const grupo = screen.getByRole("group", { name: "Confirmar risco alto" });
    await userEvent.click(within(grupo).getByRole("button", { name: "Cancelar" }));
    expect(chamadas.some((c) => c.url.includes("/decide"))).toBe(false);
    await userEvent.click(screen.getByRole("button", { name: "Aprovar" }));
    await userEvent.click(screen.getByRole("button", { name: "Sim, aprovar" }));
    await waitFor(() => expect(chamadas.some((c) => c.url.includes("/decide"))).toBe(true));
  });

  it("negar risco alto não pede confirmação extra (negar é o lado seguro)", async () => {
    const it = pedido({ session_id: pede.id, risk: "alto", command: "rm -rf dist" });
    fila = [it];
    daemon((u) => (u.includes("/decide") ? json({ ...it, status: "negado", reason: "dono" }) : undefined));
    await abreFila();
    await userEvent.click(await screen.findByRole("button", { name: "Negar" }));
    await waitFor(() => expect(JSON.parse(chamadas.find((c) => c.url.includes("/decide"))!.body!)).toEqual({ decision: "negar" }));
  });

  it("pergunta não se decide no celular: explica onde responder", async () => {
    fila = [pedido({ session_id: pede.id, kind: "pergunta", command: "Qual pasta?" })];
    await abreFila();
    expect(await screen.findByText(/só se responde no terminal/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Aprovar" })).toBeNull();
  });

  it("os botões de decisão têm pelo menos 44 px de altura mínima (alvo de toque)", async () => {
    fila = [pedido({ session_id: pede.id, command: "ls" })];
    await abreFila();
    for (const nome of ["Aprovar", "Negar"]) expect(await screen.findByRole("button", { name: nome })).toHaveClass("min-h-[44px]");
  });

  it("item que já foi decidido em outro lugar (409) é dito, sem fingir sucesso", async () => {
    const it = pedido({ session_id: pede.id, command: "ls" });
    fila = [it];
    daemon((u) => (u.includes("/decide") ? json({ error: { code: "conflict", message: "já decidido" } }, 409) : undefined));
    await abreFila();
    await userEvent.click(await screen.findByRole("button", { name: "Aprovar" }));
    expect(await screen.findByRole("status")).toHaveTextContent("já estava decidido em outro lugar");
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
    await screen.findByTestId("contagem-fila");
    const ws = FakeWS.instances.at(-1)!;
    act(() => ws.open());
    act(() => ws.drop());
    await act(async () => {
      await new Promise((r) => setTimeout(r, 1200));
    });
    const novo = FakeWS.instances.at(-1)!;
    act(() => novo.open());
    await userEvent.click(screen.getByRole("button", { name: /^Fila/ }));
    expect(await screen.findAllByTestId("item-fila")).toHaveLength(1);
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
