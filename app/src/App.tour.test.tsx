// Plano 74: tour de primeiro uso no app real (casca desktop): abre uma vez, depois dos Primeiros passos, e cada passo acha o seu elemento.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { configure, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { FakeWS, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { passosNaTela, PASSOS_DESKTOP, tourAuto, TOUR_KEY } from "@/lib/tour";
import { App } from "./App";

vi.mock("@/lib/motion", async (orig) => ({ ...(await orig<typeof import("@/lib/motion")>()), fadeIn: () => {} }));
vi.mock("@/components/TerminalView", () => ({ TerminalView: ({ sessionId }: { sessionId: string }) => <div data-testid="terminal-mock">{sessionId}</div> }));

// Plano 84 (R2-6): a coluna Executoras só existe com orquestradora ou filha; para o passo "Executoras" ter alvo, a 1ª sessão é orquestradora.
const a = sess({ title: "Primeira sessão", status: "ativa", orchestrator: true });
const b = sess({ title: "Segunda sessão", status: "ativa" });
let setup: () => Response;

function daemon() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const u = String(url);
      if (u.includes("/v1/setup")) return setup();
      if (u.includes("/v1/cost/summary")) return json(summary());
      if (u.includes("/v1/sessions")) return json({ items: [a, b] });
      return json({ error: { code: "not_found", message: "?" } }, 404);
    }),
  );
}
const tour = () => screen.queryByTestId("tour");
async function montar() {
  daemon();
  const view = render(<App />);
  await screen.findByTestId("terminal-mock");
  await waitFor(() => expect(document.querySelector(`[data-session-id="${a.id}"]`)).toBeTruthy());
  return view;
}

describe("tour de primeiro uso (plano 74)", () => {
  beforeEach(() => {
    configure({ asyncUtilTimeout: 4000 });
    localStorage.clear();
    localStorage.setItem("podium.config", JSON.stringify({ addr: "http://127.0.0.1:7420", token: "tok" }));
    FakeWS.reset();
    vi.stubGlobal("WebSocket", FakeWS);
    vi.stubGlobal("matchMedia", undefined);
    setup = () => json({ error: { code: "not_found", message: "?" } }, 404); // daemon sem diagnóstico: não bloqueia
    tourAuto.ligado = true; // o setup global desliga; aqui o tour abre de verdade
  });
  afterEach(() => vi.unstubAllGlobals());

  it("abre no primeiro uso, aponta para o elemento real e grava que foi visto", async () => {
    await montar();
    const dialogo = await screen.findByRole("dialog", { name: "Nova sessão" });
    expect(dialogo).toHaveTextContent(`Passo 1 de ${PASSOS_DESKTOP.length}`);
    expect(JSON.parse(localStorage.getItem(TOUR_KEY)!)).toMatchObject({ visto: true });
  });

  it("não abre de novo: depois de visto, nem ao reabrir o app", async () => {
    const u = userEvent.setup();
    const { unmount } = await montar();
    await screen.findByRole("dialog", { name: "Nova sessão" });
    await u.click(screen.getByRole("button", { name: "Pular tour" }));
    expect(tour()).not.toBeInTheDocument();
    unmount();
    await montar();
    await new Promise((r) => setTimeout(r, 50));
    expect(tour()).not.toBeInTheDocument();
  });

  it("recarregar no meio do tour também não repete (o visto é gravado na abertura)", async () => {
    const { unmount } = await montar();
    await screen.findByRole("dialog", { name: "Nova sessão" });
    unmount();
    await montar();
    await new Promise((r) => setTimeout(r, 50));
    expect(tour()).not.toBeInTheDocument();
  });

  it("Esc pula e o app volta a responder aos atalhos", async () => {
    const u = userEvent.setup();
    await montar();
    await screen.findByRole("dialog", { name: "Nova sessão" });
    await u.keyboard("{Escape}");
    expect(tour()).not.toBeInTheDocument();
    fireEvent.keyDown(window, { key: "k", ctrlKey: true });
    expect(await screen.findByRole("dialog")).toBeInTheDocument(); // a paleta abriu
  });

  it("cada passo do roteiro tem o seu elemento na tela real (falha se um data-tour sumir de um componente)", async () => {
    localStorage.setItem(TOUR_KEY, JSON.stringify({ visto: true })); // sem o tour por cima, só medindo a tela
    await montar();
    const faltando = PASSOS_DESKTOP.filter((p) => !passosNaTela([p]).length).map((p) => p.alvo);
    expect(faltando).toEqual([]);
    expect(document.querySelectorAll('[data-tour="cartao-sessao"]')).toHaveLength(1); // só o primeiro cartão
  });

  it("refazer: o botão do cabeçalho reabre mesmo depois de visto e percorre todos os passos até Concluir", async () => {
    localStorage.setItem(TOUR_KEY, JSON.stringify({ visto: true }));
    const u = userEvent.setup();
    await montar();
    expect(tour()).not.toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Tour de primeiro uso" }));
    const vistos: string[] = [];
    for (let n = 0; n < PASSOS_DESKTOP.length; n++) {
      const d = await screen.findByRole("dialog", { name: PASSOS_DESKTOP[n]!.titulo });
      vistos.push(within(d).getByRole("heading").textContent ?? "");
      await u.click(within(d).getByRole("button", { name: n === PASSOS_DESKTOP.length - 1 ? "Concluir" : "Próximo" }));
    }
    expect(vistos).toEqual(PASSOS_DESKTOP.map((p) => p.titulo));
    expect(tour()).not.toBeInTheDocument();
  });

  it("a paleta de comandos tem 'Tour de primeiro uso' e abre o tour", async () => {
    localStorage.setItem(TOUR_KEY, JSON.stringify({ visto: true }));
    const u = userEvent.setup();
    await montar();
    fireEvent.keyDown(window, { key: "k", ctrlKey: true });
    await u.click(await screen.findByText(/Tour de primeiro uso: rever/));
    expect(await screen.findByRole("dialog", { name: "Nova sessão" })).toBeInTheDocument();
  });

  it("vem DEPOIS dos Primeiros passos: com o essencial faltando só a tela obrigatória aparece; resolvido, o tour abre", async () => {
    let falta = true;
    setup = () => json({ items: [{ id: "agente", titulo: "Um agente instalado", estado: falta ? "falta" : "ok", essencial: true, mensagem: "m" }], essencial_ok: !falta });
    const u = userEvent.setup();
    daemon();
    render(<App />);
    await screen.findByTestId("primeiros-passos");
    expect(tour()).not.toBeInTheDocument();
    expect(localStorage.getItem(TOUR_KEY)).toBeNull(); // nada foi gasto: o tour continua esperando a vez dele
    falta = false;
    await u.click(screen.getAllByRole("button", { name: "Verificar de novo" })[0]!);
    expect(await screen.findByTestId("shell")).toBeInTheDocument();
    expect(await screen.findByRole("dialog", { name: "Nova sessão" })).toBeInTheDocument();
    expect(localStorage.getItem(TOUR_KEY)).toContain('"visto":true');
  });
});
