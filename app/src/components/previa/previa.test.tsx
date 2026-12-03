// Plano 180: botão Rodar, cartão "Ver rodando" e painel do app (Api mockada pelo fetch). Defeitos nomeados: o app subir e o painel
// não abrir; o painel carregar a URL antes de o Electron liberar a origem; "Parar" deixar o painel apontando para um app morto.
import { act, cleanup, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { PreviaApp } from "@contrato/types";
import { ArtifactsProvider, useArtifacts } from "@/components/artifacts/ArtifactsProvider";
import { PainelArtifact } from "@/components/artifacts/PainelArtifact";
import { usePreviaApp } from "@/hooks/usePreviaApp";
import { BotaoRodar } from "./BotaoRodar";
import { CartaoVerRodando } from "./CartaoVerRodando";

const CFG = { addr: "http://127.0.0.1:7420", token: "t0ken" };
const SID = "sess-1";
const PARADA: PreviaApp = { estado: "parada", comando: "pnpm dev", url: "", porta: 0, desde: "", log: "", erro: "" };
const RODANDO: PreviaApp = { ...PARADA, estado: "rodando", url: "http://127.0.0.1:5199", porta: 5199, desde: "2026-12-02T10:00:00Z" };
const SEM_RUN: PreviaApp = { ...PARADA, estado: "indisponivel", comando: "" };

let atual: PreviaApp;
let chamadas: string[];
beforeEach(() => {
  chamadas = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_u: string, init?: RequestInit) => {
      const m = init?.method ?? "GET";
      chamadas.push(m);
      if (m === "POST") atual = RODANDO;
      if (m === "DELETE") atual = PARADA;
      return new Response(JSON.stringify(atual), { status: 200, headers: { "Content-Type": "application/json" } });
    }),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  delete (window as { podium?: unknown }).podium;
});

function Cena({ cartao = false }: { cartao?: boolean }) {
  const uso = usePreviaApp(CFG, SID);
  const arts = useArtifacts();
  return (
    <>
      {cartao ? <CartaoVerRodando sessionId={SID} uso={uso} /> : <BotaoRodar sessionId={SID} uso={uso} />}
      <PainelArtifact cfg={CFG} sessionId={SID} />
      <span data-testid="aberta">{arts.painelDe(SID).previaApp ?? "nenhuma"}</span>
    </>
  );
}
const monta = (cartao = false) => render(<ArtifactsProvider><Cena cartao={cartao} /></ArtifactsProvider>);

describe("Rodar (plano 180)", () => {
  it("sem [run] no repositório, nem botão nem cartão aparecem", async () => {
    atual = SEM_RUN;
    monta();
    await waitFor(() => expect(chamadas).toContain("GET"));
    expect(screen.queryByTestId("botao-rodar")).toBeNull();
    cleanup();
    monta(true);
    await waitFor(() => expect(chamadas.length).toBeGreaterThan(1));
    expect(screen.queryByTestId("cartao-ver-rodando")).toBeNull();
  });

  it("Rodar sobe o app e abre a URL no painel, com a origem registrada antes de o iframe carregar", async () => {
    atual = PARADA;
    const ordem: string[] = [];
    (window as { podium?: unknown }).podium = { registrarPreviaApp: vi.fn(async (u: string) => (ordem.push(`registrou ${u}`), { ok: true })) };
    monta();
    fireEvent.click(await screen.findByRole("button", { name: "Rodar" }));
    const iframe = (await screen.findByTitle("App do worktree")) as HTMLIFrameElement;
    expect(iframe.getAttribute("src")).toBe("http://127.0.0.1:5199");
    expect(iframe.getAttribute("sandbox")).toBe("allow-scripts allow-same-origin allow-forms");
    expect(ordem).toEqual(["registrou http://127.0.0.1:5199"]);
    expect(screen.getByTestId("aberta").textContent).toBe("http://127.0.0.1:5199");
    expect(screen.getByRole("button", { name: "Ver rodando" })).toBeTruthy();
  });

  it("origem recusada pelo Electron: o painel avisa e não monta o iframe", async () => {
    atual = RODANDO;
    (window as { podium?: unknown }).podium = { registrarPreviaApp: vi.fn(async () => ({ ok: false, erro: "Endereço não permitido." })) };
    monta();
    fireEvent.click(await screen.findByRole("button", { name: "Ver rodando" }));
    expect(await screen.findByText("Endereço não permitido.")).toBeTruthy();
    expect(screen.queryByTitle("App do worktree")).toBeNull();
  });

  it("Parar derruba o app e fecha o painel que apontava para ele", async () => {
    atual = RODANDO;
    monta();
    fireEvent.click(await screen.findByRole("button", { name: "Ver rodando" }));
    await screen.findByTitle("App do worktree");
    fireEvent.click(screen.getByRole("button", { name: "Parar" }));
    await waitFor(() => expect(screen.queryByTitle("App do worktree")).toBeNull());
    expect(chamadas).toContain("DELETE");
    expect(await screen.findByRole("button", { name: "Rodar" })).toBeTruthy();
  });

  it("Fechar o painel só esconde: o app segue rodando (sem DELETE)", async () => {
    atual = RODANDO;
    monta();
    fireEvent.click(await screen.findByRole("button", { name: "Ver rodando" }));
    await screen.findByTitle("App do worktree");
    fireEvent.click(screen.getByRole("button", { name: "Fechar prévia do app" }));
    expect(screen.queryByTitle("App do worktree")).toBeNull();
    expect(chamadas).not.toContain("DELETE");
    expect(screen.getByRole("button", { name: "Ver rodando" })).toBeTruthy();
  });

  it("falha na subida mostra o fim do log no cartão final", async () => {
    atual = PARADA;
    (fetch as ReturnType<typeof vi.fn>).mockImplementation(async (_u: string, init?: RequestInit) =>
      (init?.method ?? "GET") === "POST"
        ? new Response(JSON.stringify({ error: { code: "preview_failed", message: "O app caiu ao subir.\nError: EADDRINUSE" } }), { status: 424, headers: { "Content-Type": "application/json" } })
        : new Response(JSON.stringify(PARADA), { status: 200, headers: { "Content-Type": "application/json" } }),
    );
    monta(true);
    fireEvent.click(await screen.findByRole("button", { name: "Rodar" }));
    const erro = await screen.findByTestId("cartao-rodar-erro");
    expect(erro.textContent).toContain("EADDRINUSE");
    expect(screen.queryByTitle("App do worktree")).toBeNull();
  });

  it("daemon antigo sem a rota (404): nada aparece e nada quebra", async () => {
    (fetch as ReturnType<typeof vi.fn>).mockResolvedValue(new Response("not found", { status: 404 }));
    const { result } = renderHook(() => usePreviaApp(CFG, SID));
    await act(async () => {});
    expect(result.current.disponivel).toBe(false);
  });
});
