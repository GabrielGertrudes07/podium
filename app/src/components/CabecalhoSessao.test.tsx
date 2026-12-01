// Plano 23 → 65 → 79: cabeçalho enxuto (status, título, modelo e esforço; abas + contexto). Conta, pasta, branch e gasto só no hover e nos Detalhes.
// O jsdom não mede largura: aqui vale a ESTRUTURA (quem pode ou não truncar); a medida real está no e2e (janela.spec.ts).
import { describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { sess } from "@/test/fixtures";
import { CabecalhoSessao } from "./CabecalhoSessao";

const base = sess({
  title: "Revisão pós-Core",
  model: "claude-sonnet-5-5",
  account: "joao-silva",
  folder: "/Users/voce/projetos/podium",
  status: "ativa",
  cost_usd: 2.76,
  context_tokens: 90_400,
  git: { branch: "podium/podium-23-cabecalho-da-sessao", ahead: 0, behind: 0, dirty: 0, worktree: null, pr: null, degradado: null },
});

function montar(s = base, extra: Partial<React.ComponentProps<typeof CabecalhoSessao>> = {}) {
  const props = {
    session: s,
    abas: ["terminal", "custo", "linha"] as const,
    abaAtual: "terminal" as const,
    onAba: vi.fn(),
    editando: false,
    onEditar: vi.fn(),
    onSalvar: vi.fn(),
    onCancelar: vi.fn(),
    acoes: <button type="button">⋯</button>,
    ...extra,
  };
  render(<CabecalhoSessao {...props} />);
  return props;
}

/** Algum ancestral (até o cabeçalho) ou o próprio elemento corta o texto com reticências? */
function cortaTexto(el: HTMLElement): boolean {
  for (let e: HTMLElement | null = el; e && e.dataset.testid !== "cabecalho-sessao"; e = e.parentElement) {
    if (/\btruncate\b|\bline-clamp-|\btext-ellipsis\b/.test(e.className)) return true;
  }
  return false;
}

describe("CabecalhoSessao (plano 23)", () => {
  it("linha 1: status em texto, título, modelo e esforço (plano 79); o gasto sai do cabeçalho", () => {
    montar(sess({ ...base, effort: "high" }));
    const l1 = screen.getByTestId("cabecalho-linha-1");
    expect(within(l1).getByText("Revisão pós-Core")).toBeInTheDocument();
    const status = screen.getByTestId("cabecalho-status");
    expect(status).toHaveAttribute("title", "ativa");
    expect(within(status).getByText("ativa")).not.toHaveClass("sr-only"); // o estado aparece escrito, não só na cor nem só para leitor de tela
    expect(cortaTexto(within(status).getByText("ativa"))).toBe(false);
    expect(screen.queryByTestId("cabecalho-modelo")).toBeNull(); // pedido do dono 30/11: modelo e esforço saem da vista
    expect(within(l1).queryByText(/Sonnet 5\.5/)).toBeNull();
    expect(within(l1).queryByText("US$ 2,76")).toBeNull();
    expect(screen.queryByTestId("cabecalho-custo")).toBeNull();
    expect(screen.getByTestId("cabecalho-titulo").getAttribute("title")).toContain("Gasto: US$ 2,76"); // continua à mão: tooltip e Detalhes
  });

  it("status que precisa de você: aparece escrito e no tooltip", () => {
    montar(sess({ title: "x", status: "precisa_voce" }));
    expect(screen.getByTestId("cabecalho-status")).toHaveAttribute("title", "precisa de você");
    expect(screen.getByText("precisa de você")).not.toHaveClass("sr-only");
  });

  it("pasta e branch não aparecem na tela e vão no tooltip; a conta também não (pedido do dono 30/11)", () => {
    montar();
    expect(screen.queryByTestId("modelo-conta")).toBeNull();
    expect(screen.queryByTestId("pasta-branch")).toBeNull();
    expect(screen.queryByTestId("cabecalho-conta")).toBeNull(); // pedido do dono 30/11: a conta sai da vista (continua no tooltip)
    expect(screen.queryByText(/claude-sonnet-5-5/)).toBeNull(); // o id técnico fica no tooltip; à vista só o nome amigável
    expect(screen.queryByText(/cabecalho-da-sessao/)).toBeNull();
    const dica = screen.getByTestId("cabecalho-titulo").getAttribute("title")!;
    expect(dica).toContain("Modelo: claude-sonnet-5-5");
    expect(dica).toContain("Conta: joao-silva");
    expect(dica).toContain("Pasta: /Users/voce/projetos/podium");
    expect(dica).toContain("Branch: podium/podium-23-cabecalho-da-sessao");
  });

  it("sem git, o tooltip não tem branch; 'sem commit' entra discreto na linha da branch, não como selo", () => {
    montar(sess({ folder: "/Users/x/Projetos/api", git: null }));
    expect(screen.getByTestId("cabecalho-titulo").getAttribute("title")).not.toContain("Branch");
    cleanup();
    montar(sess({ git: { ...base.git!, dirty: 3 } }));
    expect(screen.getByTestId("cabecalho-titulo").getAttribute("title")).toContain("Branch: podium/podium-23-cabecalho-da-sessao · 3 sem commit");
    expect(screen.queryByText("3 sem commit")).toBeNull();
  });

  it("contexto na linha das abas, à direita: barra fina + 'Contexto 64%' (plano 84: com rótulo); sem 'atenção' escrito", () => {
    montar(sess({ ...base, context_tokens: 128_000 }));
    const linha = screen.getByTestId("cabecalho-abas");
    const meter = within(linha).getByTestId("context-meter");
    expect(within(linha).getByRole("tablist")).toBeInTheDocument();
    expect(within(meter).getByTestId("contexto-valor")).toHaveTextContent(/^64%$/);
    expect(meter.textContent).toBe("Contexto 64%"); // rótulo escrito à mão (plano 84, R2-1)
    expect(meter.textContent).not.toMatch(/atenção|mil/);
    expect(meter).toHaveAttribute("title", expect.stringContaining("Quanto da memória da conversa já foi usada"));
    expect(meter).toHaveAttribute("title", expect.stringContaining("128 mil"));
    expect(screen.getByRole("meter")).toHaveAttribute("aria-label", expect.stringMatching(/Contexto 128 mil de 200 mil, 64%, atenção/));
  });

  it("modelo sem limite conhecido: sem barra e só o total", () => {
    montar(sess({ model: "gpt-6.2-astra", context_tokens: 96_000 }));
    expect(screen.queryByText(/sem referência/i)).not.toBeInTheDocument();
    expect(screen.queryByRole("meter")).not.toBeInTheDocument();
    expect(screen.getByTestId("contexto-valor")).toHaveTextContent("96 mil");
  });

  it("abas em linha própria, sem quebra de rótulo, rolando na horizontal se faltar largura; alvo de 44 px no toque", async () => {
    const p = montar();
    const lista = screen.getByRole("tablist", { name: "Painel da sessão" });
    expect(lista.className).toMatch(/overflow-x-auto/);
    expect(screen.getByTestId("cabecalho-abas")).not.toContainElement(screen.getByText("Revisão pós-Core"));
    const abas = within(lista).getAllByRole("tab");
    expect(abas.map((a) => a.textContent)).toEqual(["Terminal", "Custo", "Linha do tempo"]);
    for (const a of abas) {
      expect(a.className).toMatch(/whitespace-nowrap/);
      expect(a.className).toMatch(/flex-none/);
      expect(a.className).toMatch(/min-h-\[44px\]/);
    }
    await userEvent.click(within(lista).getByRole("tab", { name: "Custo" }));
    expect(p.onAba).toHaveBeenCalledWith("custo");
  });

  it("não mostra estimativa de % do plano (plano 34), nem se um daemon antigo ainda mandar plan_pct", () => {
    const antigo = sess({ ...({ plan_pct: { w5h: { pct: 8, confidence: "estimada", degraded: false }, w7d: { pct: null, confidence: "calibrando", degraded: false } } } as object) });
    montar(antigo);
    expect(screen.queryByTestId("plan-pct")).toBeNull();
    expect(document.body.textContent).not.toMatch(/calibrando|da semana|das 5 h|sem estimativa/i);
  });

  it("orquestradora e sessão comum: nenhum selo de filhas paradas, main ou sem commit no cabeçalho (plano 65)", () => {
    montar(sess({ orchestrator: true, children_stopped: 2, git: { ...base.git!, branch: "main", dirty: 1 } }));
    expect(screen.queryByTestId("selo-filhas-paradas")).toBeNull();
    expect(document.body.textContent).not.toMatch(/filhas? parada|sem commit|\bmain\b/);
  });

  it("motivo da parada vai no tooltip do status (plano 18)", () => {
    montar(sess({ status: "parada", stopped_reason: "fim_do_turno" }));
    expect(screen.getByTestId("cabecalho-status")).toHaveAttribute("title", "parada (parou: fim do turno)");
  });

  it("duplo clique no título pede a edição (plano 19)", async () => {
    const p = montar();
    await userEvent.dblClick(screen.getByText("Revisão pós-Core"));
    expect(p.onEditar).toHaveBeenCalled();
  });
});

describe("CabecalhoSessao: retomada automática (plano 42)", () => {
  it("mostra o selo com n/3 e o erro quando há retomada recente", () => {
    montar(base, { retomada: "Retomada automática 1/3 após erro de API (server_error)." });
    expect(screen.getByTestId("selo-retomada-auto")).toHaveTextContent("Retomada automática 1/3 após erro de API (server_error).");
  });
  it("sem retomada, sem selo", () => {
    montar(base, { retomada: "" });
    expect(screen.queryByTestId("selo-retomada-auto")).toBeNull();
  });

  it("pedido do dono 30/11: o selo \"Orquestrando: motivo\" não aparece no cabeçalho", () => {
    montar(sess({ ...base, orchestrator: true, orchestrator_reason: "duas frentes independentes" }));
    expect(screen.queryByTestId("selo-orquestrando")).toBeNull();
    expect(screen.queryByText(/Orquestrando/)).toBeNull();
  });
});

