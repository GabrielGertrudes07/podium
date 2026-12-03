// Plano 67E: o chat no celular. Sessão em modo chat usa os componentes do chat (mensagens, cartões de decisão, compositor fixo, foto,
// folha de artifact em tela cheia) e o aviso do push abre direto no cartão pendente. Sessão em terminal segue com o texto do transcript
// (coberto em MobileShell.test.tsx).
import { act, configure, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ChatEvent, QueueItem } from "@contrato/types";
import { FakeWS, pedido, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { MobileShell } from "./MobileShell";

const cfg = { addr: "https://mac.tail1234.ts.net", token: "tok-disp" };
let chat = sess({ title: "Conversa do celular", status: "ativa", mode: "chat", updated_at: "2026-11-30T12:00:00Z" });
let terminal = sess({ title: "Terminal comum", status: "ativa", mode: "terminal", updated_at: "2026-11-30T11:00:00Z" });
let historico: ChatEvent[];
let fila: QueueItem[];
const chamadas: { url: string; method: string; body?: unknown; auth?: string }[] = [];
let seq = 0;
const ev = (p: Partial<ChatEvent> & Pick<ChatEvent, "kind">): ChatEvent => ({ seq: ++seq, ts: "2026-11-30T12:00:00Z", turn: 1, ...p });

const permissao = (queueId: string): ChatEvent => ev({ kind: "ask", ask: { queue_id: queueId, kind: "permission", tool: "Bash", input: { command: "go test ./..." }, description: "Roda os testes" } });
const artifactGrande: ChatEvent = ev({ kind: "artifact", artifact: { id: "art_aaaaaaaaaaaa", path: "/p/tela-login.html", title: "tela-login.html", type: "html", version: 1, size_class: "panel", bytes: 90_000 } });

function daemon() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      const method = init?.method ?? "GET";
      chamadas.push({ url: u, method, body: init?.body && typeof init.body === "string" ? JSON.parse(init.body) : undefined, auth: (init?.headers as Record<string, string> | undefined)?.Authorization });
      if (u.includes("/v1/cost/summary")) return json(summary());
      if (u.includes("/v1/queue") && method === "GET") return json({ items: fila });
      if (/\/v1\/queue\/[^/]+\/decide$/.test(u)) return json({ ...fila[0], status: "aprovado" });
      if (u.includes("/conversation")) return json({ events: historico });
      if (u.includes("/artifacts/")) return new Response("<!doctype html><html><head></head><body><p>login</p></body></html>", { status: 200, headers: { "X-Artifact-Type": "html", "Content-Type": "text/html; charset=utf-8" } });
      if (u.includes("/anexos")) return json({ path: "/anexos/nota.pdf", name: "nota.pdf", bytes: 8, type: "application/pdf" }, 201);
      if (u.endsWith("/connectors")) return json([{ id: "gmail", nome: "Gmail", origem: "claude.ai", ligado: false, estado: "precisa_login", aviso: "Entre para usar." }]);
      if (u.includes("/v1/skills")) return json([{ nome: "testar", descricao: "Escreve teste que pega defeito.", origem: "usuario" }]);
      if (u.endsWith("/messages")) return json({ client_id: "x", accepted: true }, 202);
      if (u.includes("/v1/efforts")) return json({ items: [] });
      if (/\/v1\/sessions$/.test(u)) return json({ items: [chat, terminal] });
      if (u.includes("/v1/sessions")) return json({ error: { code: "not_found", message: "?" } }, 404);
      return json({ error: { code: "not_found", message: "?" } }, 404);
    }),
  );
}

beforeEach(() => {
  configure({ asyncUtilTimeout: 4000 });
  chamadas.length = 0;
  seq = 0;
  historico = [];
  fila = [];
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

const wsChat = () => FakeWS.instances.find((w) => w.url.includes("/chat"));

async function abreChat(u = userEvent.setup()) {
  render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
  await u.click(await screen.findByRole("button", { name: /Conversa do celular/ }));
  await screen.findByTestId("compositor");
  return u;
}

describe("MobileShell: sessão em chat", () => {
  it("usa os componentes do chat: histórico em mensagens, compositor fixo do celular, sem a barra de seções e sem terminal", async () => {
    historico = [ev({ kind: "message", role: "user", blocks: [{ type: "text", text: "faz o login" }] }), ev({ kind: "message", role: "assistant", blocks: [{ type: "text", text: "Pronto, **feito**." }] })];
    await abreChat();
    expect(await screen.findByTestId("msg-usuario")).toHaveTextContent("faz o login");
    expect(await screen.findByTestId("msg-assistente")).toHaveTextContent("Pronto, feito.");
    expect(screen.getByTestId("compositor")).toHaveAttribute("data-celular", "true");
    expect(screen.queryByRole("navigation", { name: "Seções" })).not.toBeInTheDocument(); // o compositor ocupa o pé (com o safe-area)
    expect(screen.queryByTestId("conversa")).not.toBeInTheDocument(); // o texto do transcript é só da sessão terminal
    expect(screen.queryByRole("button", { name: "Abrir no terminal" })).not.toBeInTheDocument();
    expect(wsChat()?.protocols).toContain("podium.token.tok-disp"); // o token do aparelho, nunca na URL
    expect(wsChat()?.url).not.toContain("tok-disp");
  });

  it("← Sessões volta à lista e a barra de seções reaparece", async () => {
    const u = await abreChat();
    await u.click(screen.getByRole("button", { name: "Voltar para as sessões" }));
    expect(await screen.findByRole("list", { name: "Sessões" })).toBeInTheDocument();
    expect(screen.getByRole("navigation", { name: "Seções" })).toBeInTheDocument();
  });

  it("mandar mensagem: POST /messages com client_id e a conversa mostra a bolha; texto da fonte do compositor é 16 px (sem zoom do iOS)", async () => {
    const u = await abreChat();
    const caixa = screen.getByRole("textbox", { name: "Mensagem para a sessão" });
    expect(caixa.className).toContain("text-[16px]");
    await u.type(caixa, "oi do celular");
    await u.click(screen.getByRole("button", { name: "Enviar" }));
    await waitFor(() => expect(chamadas.some((c) => c.method === "POST" && c.url.endsWith("/messages"))).toBe(true));
    const post = chamadas.find((c) => c.url.endsWith("/messages"))!;
    expect(post.body).toMatchObject({ text: "oi do celular" });
    expect((post.body as { client_id: string }).client_id).toBeTruthy();
    expect(post.auth).toBe("Bearer tok-disp");
  });

  it("permissão pendente: o cartão tem botões de 44 px e Permitir decide pelo token do aparelho", async () => {
    const it = pedido({ session_id: chat.id, command: "go test ./..." });
    fila = [it];
    historico = [permissao(it.id)];
    const u = await abreChat();
    const botao = await screen.findByRole("button", { name: /^Permitir uma vez$/ });
    expect(botao.className).toMatch(/min-h-\[44px\]/);
    await u.click(botao);
    await waitFor(() => expect(chamadas.some((c) => c.url.includes(`/v1/queue/${it.id}/decide`) && c.method === "POST" && c.auth === "Bearer tok-disp")).toBe(true));
  });

  it("câmera: 'Tirar foto' abre a câmera traseira e a foto vira miniatura (bloco de imagem; nada vai para /anexos)", async () => {
    const u = await abreChat();
    const camera = screen.getByTestId("entrada-camera") as HTMLInputElement;
    expect(camera).toHaveAttribute("capture", "environment");
    expect(camera).toHaveAttribute("accept", "image/*");
    const clique = vi.spyOn(camera, "click");
    await u.click(screen.getByRole("button", { name: "Tirar foto" }));
    expect(clique).toHaveBeenCalled();
    const foto = new File([new Uint8Array([137, 80, 78, 71, 1, 2, 3])], "IMG_1.png", { type: "image/png" });
    fireEvent.change(camera, { target: { files: [foto] } });
    const area = await screen.findByTestId("anexos-chat");
    expect(within(area).getByAltText("IMG_1.png")).toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Enviar" }));
    await waitFor(() => expect(chamadas.some((c) => c.url.endsWith("/messages"))).toBe(true));
    const corpo = chamadas.find((c) => c.url.endsWith("/messages"))!.body as { anexos: { media_type: string; data: string }[] };
    expect(corpo.anexos[0]).toMatchObject({ media_type: "image/png" });
    expect(chamadas.some((c) => c.url.includes("/anexos"))).toBe(false);
  });

  it("PDF no celular vai para /anexos (plano 26: qualquer arquivo) e vira chip com nome e tamanho", async () => {
    const u = await abreChat();
    const entrada = screen.getByTestId("entrada-arquivo") as HTMLInputElement;
    expect(entrada).not.toHaveAttribute("accept"); // sem filtro de tipo
    await u.upload(entrada, new File(["%PDF-1.4"], "nota.pdf", { type: "application/pdf" }));
    const chip = await screen.findByTestId("anexo-chip");
    expect(chip.textContent).toContain("nota.pdf");
    expect(chip.textContent).toContain("8 B");
    expect(chamadas.some((c) => c.method === "POST" && c.url.includes("/anexos"))).toBe(true);
  });

  it("'+' no celular abre a folha com Upload, Skills e Conectores; a skill escolhida entra no campo e o conector pede login", async () => {
    const u = await abreChat();
    const mais = screen.getByTestId("botao-anexar");
    expect(mais.className).toContain("h-11");
    await u.click(mais);
    expect(screen.getByTestId("popover-compositor").getAttribute("data-folha")).toBe("true");
    expect(screen.getByText("Fazer upload ou adicionar arquivo…")).toBeInTheDocument();
    expect(screen.queryByText(/Colar print/)).toBeNull();
    await u.click(screen.getByTestId("menu-conectores"));
    expect(await screen.findByRole("switch", { name: "Gmail" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Entrar" }).className).toContain("min-h-[44px]");
    await u.click(screen.getByTestId("menu-voltar"));
    await u.click(screen.getByTestId("menu-skills"));
    await u.click(await screen.findByRole("menuitem", { name: /testar/ }));
    expect((screen.getByRole("textbox", { name: "Mensagem para a sessão" }) as HTMLTextAreaElement).value).toBe("/testar ");
  });
});

describe("MobileShell: artifact grande em tela cheia", () => {
  async function comChip() {
    historico = [artifactGrande];
    const u = await abreChat();
    const chip = await screen.findByTestId("artifact-cartao-miniatura");
    return { u, chip };
  }

  it("o chip abre a folha em tela cheia (sem Expandir), a prévia carrega e '← Conversa' fecha", async () => {
    const { u, chip } = await comChip();
    expect(screen.queryByTestId("folha-artifact")).not.toBeInTheDocument();
    await u.click(chip);
    const folha = await screen.findByTestId("folha-artifact");
    expect(folha.className).toContain("fixed inset-0");
    expect(folha).toHaveAttribute("aria-modal", "true");
    expect(within(folha).queryByRole("button", { name: /Expandir painel|Recolher painel/ })).not.toBeInTheDocument();
    expect(await within(folha).findByTestId("artifact-iframe")).toBeInTheDocument();
    expect(within(folha).getByTestId("artifact-estatica")).toBeInTheDocument(); // sem scripts fora do app do Mac
    await u.click(within(folha).getByRole("button", { name: "← Conversa" }));
    await waitFor(() => expect(screen.queryByTestId("folha-artifact")).not.toBeInTheDocument());
    expect(screen.getByTestId("compositor")).toBeInTheDocument(); // voltou à conversa, rascunho e conexão intactos
  });

  it("o botão voltar do aparelho fecha a folha (e não sai do app)", async () => {
    const { u, chip } = await comChip();
    await u.click(chip);
    await screen.findByTestId("folha-artifact");
    expect(history.state).toMatchObject({ podiumFolha: true });
    act(() => window.dispatchEvent(new PopStateEvent("popstate")));
    await waitFor(() => expect(screen.queryByTestId("folha-artifact")).not.toBeInTheDocument());
  });

  it("artifact grande que chega ao vivo NÃO abre a folha sozinho no celular (padrão desligado)", async () => {
    await abreChat();
    const ws = wsChat()!;
    act(() => ws.open());
    act(() => ws.recv(JSON.stringify(artifactGrande)));
    expect(await screen.findByTestId("artifact-cartao-miniatura")).toBeInTheDocument();
    expect(screen.queryByTestId("folha-artifact")).not.toBeInTheDocument();
  });
});

describe("MobileShell: o aviso do push abre no cartão pendente", () => {
  it("#fila com pedido de sessão em chat: abre a conversa e rola até o cartão; o hash é limpo", async () => {
    const it = pedido({ session_id: chat.id, command: "go test ./..." });
    fila = [it];
    historico = [permissao(it.id)];
    history.replaceState(null, "", "/#fila");
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    expect(await screen.findByTestId("chat-movel")).toBeInTheDocument();
    const cartao = await screen.findByRole("button", { name: /^Permitir uma vez$/ });
    expect(cartao).toBeInTheDocument();
    await waitFor(() => expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({ block: "center" }));
    expect(location.hash).toBe("");
  });

  it("#fila (aviso antigo) com pedido de sessão em terminal: abre a sessão e mostra o pedido na faixa", async () => {
    const it = pedido({ session_id: terminal.id, command: "docker compose up -d" });
    fila = [it];
    history.replaceState(null, "", "/#fila");
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    expect(await screen.findByTestId("faixa-pedidos")).toHaveTextContent("docker compose up -d");
    expect(screen.queryByTestId("chat-movel")).not.toBeInTheDocument();
    expect(location.hash).toBe("");
  });

  it("#sessao=<id> (aviso novo) abre a sessão do link, não uma fila", async () => {
    const it = pedido({ session_id: terminal.id, command: "docker compose up -d" });
    fila = [it];
    history.replaceState(null, "", `/#sessao=${terminal.id}`);
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    expect(await screen.findByTestId("faixa-pedidos")).toHaveTextContent("docker compose up -d");
    expect(location.hash).toBe("");
  });

  it("#sessao= com id que não existe: fica na lista de sessões", async () => {
    history.replaceState(null, "", "/#sessao=0192f000-0000-7000-8000-00000000ffff");
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    expect(await screen.findByRole("list", { name: "Sessões" })).toBeInTheDocument();
    await waitFor(() => expect(location.hash).toBe(""));
  });

  it("#fila com vários pedidos: vai ao mais recente que está numa sessão em chat", async () => {
    const velho = pedido({ session_id: chat.id, command: "ls", created_at: "2026-11-30T10:00:00Z" });
    const novo = pedido({ session_id: chat.id, command: "go vet ./...", created_at: "2026-11-30T11:00:00Z" });
    fila = [velho, novo];
    historico = [permissao(velho.id), permissao(novo.id)];
    history.replaceState(null, "", "/#fila");
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    await screen.findByTestId("chat-movel");
    await waitFor(() => expect(Element.prototype.scrollIntoView).toHaveBeenCalled());
    // a conversa tem os dois cartões pendentes: o foco vai ao último pendente (o mais embaixo) e o outro continua visível na lista
    expect(await screen.findAllByRole("button", { name: /^Permitir uma vez$/ })).toHaveLength(2);
  });

  it("push com o app já aberto (hashchange): navega sem recarregar", async () => {
    const it = pedido({ session_id: chat.id });
    fila = [];
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    await screen.findByRole("button", { name: /Conversa do celular/ });
    fila = [it];
    historico = [permissao(it.id)];
    history.replaceState(null, "", "/#fila");
    act(() => window.dispatchEvent(new HashChangeEvent("hashchange")));
    expect(await screen.findByTestId("chat-movel")).toBeInTheDocument();
  });

  it("#esforcos (aviso antigo): sem aba Esforços, cai na lista de sessões", async () => {
    history.replaceState(null, "", "/#esforcos");
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    expect(await screen.findByRole("list", { name: "Sessões" })).toBeInTheDocument();
    await waitFor(() => expect(location.hash).toBe(""));
  });

  it("sem hash do push o app abre na lista de sessões, como antes", async () => {
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    expect(await screen.findByRole("list", { name: "Sessões" })).toBeInTheDocument();
    expect(screen.queryByTestId("chat-movel")).not.toBeInTheDocument();
  });
});
