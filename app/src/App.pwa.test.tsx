import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { FakeWS, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { App } from "./App";

const remoto = vi.hoisted(() => ({ valor: false }));
// jsdom não deixa trocar o host: o teste liga "aberto de fora do Mac" por aqui.
vi.mock("@/lib/ambiente", async (orig) => ({ ...(await orig<typeof import("@/lib/ambiente")>()), ehAcessoRemoto: () => remoto.valor }));
vi.mock("@/components/TerminalView", () => ({ TerminalView: () => <div data-testid="terminal-mock" /> }));

function larguraCelular(celular: boolean) {
  vi.stubGlobal("matchMedia", (q: string) => ({ matches: celular, media: q, addEventListener: () => {}, removeEventListener: () => {} }));
}
function daemon() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      if (String(url).includes("/v1/cost/summary")) return json(summary());
      if (String(url).includes("/v1/queue")) return json({ items: [] });
      if (String(url).includes("/v1/sessions")) return json({ items: [sess({ title: "Uma sessão" })] });
      return json({ error: { code: "not_found", message: "?" } }, 404);
    }),
  );
}
const pareada = () => localStorage.setItem("podium.config", JSON.stringify({ addr: "https://mac.tail1234.ts.net", token: "tok" }));

beforeEach(() => {
  FakeWS.reset();
  vi.stubGlobal("WebSocket", FakeWS);
  daemon();
});
afterEach(() => {
  remoto.valor = false;
  vi.unstubAllGlobals();
  delete (window as { podium?: unknown }).podium;
  history.replaceState(null, "", "/");
});

describe("App: PWA no celular", () => {
  it("cliente web pareado em tela de celular abre o MobileShell, não o Shell do Mac", async () => {
    larguraCelular(true);
    pareada();
    render(<App />);
    expect(await screen.findByTestId("mobile-shell")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Nova sessão" })).toBeNull();
  });

  it("cliente web pareado em tela grande abre o Shell completo, sem a entrada Dispositivos", async () => {
    larguraCelular(false);
    pareada();
    render(<App />);
    expect(await screen.findByRole("button", { name: "Nova sessão" })).toBeInTheDocument();
    expect(screen.queryByTestId("mobile-shell")).toBeNull();
    expect(screen.queryByRole("button", { name: "Dispositivos" })).toBeNull();
  });

  it("a rota /pair mostra a tela de pareamento mesmo sem config", async () => {
    larguraCelular(true);
    history.replaceState(null, "", "/pair#" + "a".repeat(32));
    render(<App />);
    expect(await screen.findByRole("button", { name: "Parear este dispositivo" })).toBeInTheDocument();
  });

  it("depois de parear, sai da rota /pair e abre o app (não volta para a tela de pareamento)", async () => {
    larguraCelular(true);
    history.replaceState(null, "", "/pair#" + "a".repeat(32));
    const f = vi.mocked(fetch);
    f.mockImplementationOnce(async () => json({ token: "tok-novo", device: { id: "d" } }));
    render(<App />);
    await userEvent.click(await screen.findByRole("button", { name: "Parear este dispositivo" }));
    await userEvent.click(await screen.findByRole("button", { name: "Abrir o Podium" }));
    expect(await screen.findByTestId("mobile-shell")).toBeInTheDocument();
    expect(location.pathname).toBe("/");
  });

  it("aberto de fora do Mac (host não-loopback) sem pareamento: orienta, sem pedir token", async () => {
    larguraCelular(true);
    remoto.valor = true;
    render(<App />);
    expect(await screen.findByText(/ainda não está pareado/)).toBeInTheDocument();
  });

  it("na casca Electron Dispositivos fica na paleta de comandos (não no cabeçalho de 900 px do plano 46) e o layout de celular nunca entra", async () => {
    larguraCelular(true);
    (window as { podium?: unknown }).podium = { getConfig: async () => ({ addr: "http://127.0.0.1:7420", token: "t" }), setConfig: async () => {} };
    render(<App />);
    await screen.findByRole("button", { name: "Nova sessão" });
    expect(screen.queryByRole("button", { name: "Dispositivos" })).toBeNull(); // sem ícone novo no cabeçalho
    await userEvent.keyboard("{Meta>}k{/Meta}");
    await userEvent.click(await screen.findByText(/Dispositivos: parear o celular/));
    expect(await screen.findByRole("dialog", { name: /Dispositivos/ })).toBeInTheDocument();
    expect(screen.queryByTestId("mobile-shell")).toBeNull();
  });
});
