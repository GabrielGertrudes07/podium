import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, renderHook, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { CostSummary, HistoryList } from "@contrato/types";
import { CostStore } from "@/lib/costStore";
import { limparContas } from "@/lib/accountsCache";
import { daLista } from "@/lib/queue";
import { indexSessions } from "@/lib/sessions";
import { summary } from "@/test/costFixtures";
import { sess } from "@/test/fixtures";
import { Dashboard } from "./Dashboard";
import { QueueView } from "./QueueView";
import { HistoryView } from "./HistoryView";
import { ContasView } from "./ContasView";
import { SessionList } from "./SessionList";
import { useAtraso } from "./Skeleton";

/** Promessa que o teste resolve na hora que quiser (a "resposta lenta" do daemon). */
function adiada<T>() {
  let ok!: (v: T) => void;
  let falha!: (e: Error) => void;
  const p = new Promise<T>((res, rej) => {
    ok = res;
    falha = rej;
  });
  return { p, ok, falha };
}

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };
const esqueletos = () => screen.queryAllByTestId("skeleton");

describe("useAtraso: esqueleto só se demorar", () => {
  afterEach(() => vi.useRealTimers());
  it("false até 150 ms, true depois, e some na hora em que o carregamento acaba", () => {
    vi.useFakeTimers();
    const { result, rerender } = renderHook(({ a }) => useAtraso(a), { initialProps: { a: true } });
    expect(result.current).toBe(false);
    act(() => void vi.advanceTimersByTime(149));
    expect(result.current).toBe(false);
    act(() => void vi.advanceTimersByTime(1));
    expect(result.current).toBe(true);
    rerender({ a: false });
    expect(result.current).toBe(false);
  });
  it("carregamento que termina antes de 150 ms nunca mostra o esqueleto", () => {
    vi.useFakeTimers();
    const { result, rerender } = renderHook(({ a }) => useAtraso(a), { initialProps: { a: true } });
    act(() => void vi.advanceTimersByTime(100));
    rerender({ a: false });
    act(() => void vi.advanceTimersByTime(500));
    expect(result.current).toBe(false);
  });
});

describe("Dashboard: carregando, vazio, erro", () => {
  beforeEach(() => localStorage.clear());
  const monta = (get: () => Promise<CostSummary>) => {
    const api = { getCostSummary: vi.fn(get), getSessionCost: vi.fn() };
    const store = new CostStore(api as never, { debounceMs: 10 });
    render(<Dashboard store={store} map={{}} days={30} onDays={vi.fn()} cap={null} onCap={vi.fn()} onOpenSession={vi.fn()} />);
    return { api, store };
  };

  it("carregando: esqueleto com o formato final (3 cartões, gráfico, 2 listas) depois de ~150 ms, sem texto de vazio", async () => {
    const d = adiada<CostSummary>();
    monta(() => d.p);
    expect(screen.getByRole("status", { name: "Carregando custo…" })).toBeInTheDocument();
    expect(esqueletos()).toHaveLength(0); // antes do atraso: nada piscando
    await waitFor(() => expect(esqueletos().length).toBeGreaterThanOrEqual(10));
    expect(screen.queryByText(/Ainda não há gasto/)).toBeNull();
    d.ok(summary());
    await waitFor(() => expect(screen.queryByTestId("carregando")).toBeNull());
    expect(esqueletos()).toHaveLength(0);
  });

  it("resposta rápida não pisca o esqueleto", async () => {
    monta(async () => summary());
    await screen.findByRole("group", { name: "Hoje" });
    await new Promise((r) => setTimeout(r, 250));
    expect(esqueletos()).toHaveLength(0);
  });

  it("vazio de verdade: texto 'nenhum gasto ainda', sem esqueleto", async () => {
    monta(async () => summary({ by_session: [], by_model: [], by_day: [], totals: { today_usd: 0, last_7d_usd: 0, month_projection_usd: 0, tokens_today: 0 } } as never));
    expect(await screen.findByText(/Ainda não há gasto registrado/)).toBeInTheDocument();
    expect(esqueletos()).toHaveLength(0);
  });

  it("erro sem dados: mensagem com 'Tentar de novo' que chama de novo; sem esqueleto", async () => {
    let n = 0;
    const { api } = monta(async () => {
      if (++n === 1) throw new Error("daemon fora");
      return summary();
    });
    expect(await screen.findByRole("alert")).toHaveTextContent("daemon fora");
    expect(esqueletos()).toHaveLength(0);
    await userEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    await screen.findByRole("group", { name: "Hoje" });
    expect(api.getCostSummary).toHaveBeenCalledTimes(2);
  });

  it("recarga em segundo plano mantém os dados antigos e não volta ao esqueleto", async () => {
    const { store } = monta(async () => summary());
    await screen.findByRole("group", { name: "Hoje" });
    const d = adiada<CostSummary>();
    (store as never as { api: { getCostSummary: unknown } }).api.getCostSummary = () => d.p;
    void store.loadSummary(30, true);
    await new Promise((r) => setTimeout(r, 250));
    expect(screen.getByRole("group", { name: "Hoje" })).toBeInTheDocument();
    expect(esqueletos()).toHaveLength(0);
    d.ok(summary());
  });
});

describe("Fila: carregando, vazio, erro", () => {
  const props = (carga: "carregando" | "ok" | "erro", extra = {}) => ({
    fila: daLista([]),
    carga,
    message: "",
    sessions: {},
    api: { decideQueue: vi.fn() },
    onDecided: vi.fn(),
    onReload: vi.fn(),
    onOpenSession: vi.fn(),
    ...extra,
  });

  it("carregando: esqueleto depois de ~150 ms e nada de 'Nada esperando você'", async () => {
    render(<QueueView {...props("carregando")} />);
    expect(esqueletos()).toHaveLength(0);
    await waitFor(() => expect(esqueletos().length).toBeGreaterThan(0));
    expect(screen.queryByTestId("fila-vazia")).toBeNull();
  });
  it("vazio: mensagem própria, sem esqueleto", () => {
    render(<QueueView {...props("ok")} />);
    expect(screen.getByTestId("fila-vazia")).toBeInTheDocument();
    expect(esqueletos()).toHaveLength(0);
  });
  it("erro: mensagem e 'Tentar de novo' chama o reload", async () => {
    const p = props("erro", { message: "sem rede" });
    render(<QueueView {...p} />);
    expect(screen.getByRole("alert")).toHaveTextContent("sem rede");
    await userEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    expect(p.onReload).toHaveBeenCalledTimes(1);
    expect(esqueletos()).toHaveLength(0);
  });
});

describe("Histórico: carregando, vazio, erro", () => {
  const vazio: HistoryList = { items: [], next_cursor: null };
  const monta = (listHistory: () => Promise<HistoryList>) =>
    render(<HistoryView api={{ listHistory: vi.fn(listHistory), resumeSession: vi.fn() } as never} onRenovar={vi.fn()} onReaberto={vi.fn()} debounceMs={0} />);

  it("carregando: esqueleto depois de ~150 ms e sem 'Nenhuma sessão encerrada'", async () => {
    const d = adiada<HistoryList>();
    monta(() => d.p);
    expect(esqueletos()).toHaveLength(0);
    await waitFor(() => expect(esqueletos().length).toBeGreaterThan(0));
    expect(screen.queryByText(/Nenhuma sessão encerrada/)).toBeNull();
    d.ok(vazio);
    expect(await screen.findByText(/Nenhuma sessão encerrada ainda/)).toBeInTheDocument();
    expect(esqueletos()).toHaveLength(0);
  });
  it("erro: 'Tentar de novo' busca de novo", async () => {
    let n = 0;
    monta(async () => {
      if (++n === 1) throw new Error("caiu");
      return vazio;
    });
    expect(await screen.findByRole("alert")).toHaveTextContent("caiu");
    await userEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    expect(await screen.findByText(/Nenhuma sessão encerrada ainda/)).toBeInTheDocument();
  });
});

describe("Contas: carregando, vazio, erro", () => {
  beforeEach(() => limparContas());
  afterEach(() => vi.unstubAllGlobals());

  it("carregando: esqueleto; vazio: convite para adicionar", async () => {
    const d = adiada<Response>();
    vi.stubGlobal("fetch", vi.fn(() => d.p));
    render(<ContasView cfg={cfg} />);
    await waitFor(() => expect(esqueletos().length).toBeGreaterThan(0));
    expect(screen.queryByText(/Nenhuma conta cadastrada/)).toBeNull();
    d.ok(new Response(JSON.stringify({ items: [] }), { status: 200 }));
    expect(await screen.findByText(/Nenhuma conta cadastrada/)).toBeInTheDocument();
    expect(esqueletos()).toHaveLength(0);
  });
  it("erro: 'Tentar de novo' refaz o pedido", async () => {
    const f = vi
      .fn()
      .mockRejectedValueOnce(new Error("sem rede"))
      .mockResolvedValue(new Response(JSON.stringify({ items: [] }), { status: 200 }));
    vi.stubGlobal("fetch", f);
    render(<ContasView cfg={cfg} />);
    expect(await screen.findByRole("alert")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    expect(await screen.findByText(/Nenhuma conta cadastrada/)).toBeInTheDocument();
  });
});

describe("Sessões: carregando e vazio", () => {
  it("carregando: esqueleto depois de ~150 ms, sem 'Nenhuma sessão aberta'; carregado e vazio: texto", async () => {
    const { rerender } = render(<SessionList map={{}} selectedId={null} onSelect={vi.fn()} carregando />);
    expect(esqueletos()).toHaveLength(0);
    await waitFor(() => expect(esqueletos().length).toBeGreaterThan(0));
    expect(screen.queryByText("Nenhuma sessão aberta.")).toBeNull();
    rerender(<SessionList map={{}} selectedId={null} onSelect={vi.fn()} />);
    expect(screen.getByText("Nenhuma sessão aberta.")).toBeInTheDocument();
    expect(esqueletos()).toHaveLength(0);
  });
  it("recarga com sessões na tela não troca por esqueleto", async () => {
    render(<SessionList map={indexSessions([sess({ title: "Projeto exemplo" })])} selectedId={null} onSelect={vi.fn()} carregando />);
    await new Promise((r) => setTimeout(r, 250));
    expect(screen.getByText("Projeto exemplo")).toBeInTheDocument();
    expect(esqueletos()).toHaveLength(0);
  });
});
