import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { sess } from "@/test/fixtures";
import { indexSessions } from "@/lib/sessions";
import { SessionList } from "./SessionList";

// cost_total_usd e children_active vêm prontos do daemon (plano 16): o cliente não soma por conta própria.
const orq = sess({ title: "Revisão pós-Core", subtitle: "Plano 04", area: "trabalho", orchestrator: true, status: "ativa", cost_usd: 1.5, cost_total_usd: 2.65, children_active: 2 });
const exec1 = sess({ title: "04a migrations", parent_id: orq.id, cost_usd: 0.84, status: "ativa" });
const exec2 = sess({ title: "04c deploy", parent_id: orq.id, cost_usd: 0.31, status: "precisa_voce" });
const pessoal = sess({ title: "Podium", subtitle: "fase 2", area: "pessoal", agent: "codex", status: "parada", cost_usd: 0.05 });
const map = indexSessions([orq, exec1, exec2, pessoal]);

describe("SessionList", () => {
  it("plano 47: 'Nova sessão' fica no painel Sessões, acima dos filtros, e dispara onNova", async () => {
    const onNova = vi.fn();
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} onNova={onNova} />);
    const painel = screen.getByRole("complementary", { name: "Sessões" });
    const botao = within(painel).getByRole("button", { name: "Nova sessão" });
    expect(botao.compareDocumentPosition(screen.getByTestId("filtros")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    await userEvent.click(botao);
    expect(onNova).toHaveBeenCalledTimes(1);
  });

  it("mostra só sessões raiz, numa lista só (sem Pessoal/Trabalho), com status em texto; o custo somado fica no tooltip, não no cartão (plano 79)", () => {
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    const trabalho = screen.getByRole("region", { name: "Sessões" });
    expect(within(trabalho).getByText("Revisão pós-Core")).toBeInTheDocument();
    expect(within(trabalho).getByText("ativa · 2 rodando")).toBeInTheDocument(); // texto, não só a cor
    expect(within(trabalho).getAllByTestId("custo-cartao").map((e) => e.textContent)).toContain("US$ 2,65"); // total no canto do cartão, divisão no title
    expect(within(trabalho).getByText("Revisão pós-Core").closest("button")).toHaveAttribute("title", "própria US$ 1,50 + executoras US$ 1,15"); // total 2,65 somado pelo daemon
    expect(within(trabalho).queryByText(/Orquestradora ·/)).not.toBeInTheDocument(); // sem chip (item E)
    const pess = trabalho;
    expect(within(pess).getByText("parada")).toBeInTheDocument();
    expect(within(pess).queryByRole("img", { name: "Codex (OpenAI)" })).not.toBeInTheDocument(); // o modelo já diz quem é
    expect(screen.queryByText("04a migrations")).not.toBeInTheDocument(); // executora fica à direita
  });

  it("não mostra estimativa de % do plano (plano 34), nem com plan_pct vindo de um daemon antigo", () => {
    const antigo = { ...pessoal, plan_pct: { w5h: { pct: null, confidence: "calibrando", degraded: false }, w7d: { pct: 3.2, confidence: "estimada", degraded: false } } } as typeof pessoal;
    render(<SessionList map={indexSessions([antigo])} selectedId={null} onSelect={() => {}} />);
    expect(screen.getByText("Podium")).toBeInTheDocument();
    expect(screen.getByText("Podium").closest("button")).toHaveAttribute("title", "Gasto US$ 0,05"); // o custo da sessão continua no title
    expect(document.body.textContent).not.toMatch(/calibrando|da semana|das 5 h|sem estimativa/i);
  });

  it("filha viva de orquestradora encerrada aparece como raiz com o selo Órfã", () => {
    const morta = sess({ title: "Mãe que saiu", orchestrator: true, status: "encerrada" });
    const orfa = sess({ title: "Filha viva", parent_id: morta.id, orphan: true, status: "parada" });
    render(<SessionList map={indexSessions([morta, orfa])} selectedId={null} onSelect={() => {}} />);
    expect(screen.getByText("Filha viva")).toBeInTheDocument();
    expect(screen.getByText("Órfã")).toBeInTheDocument();
    expect(screen.queryByText("Mãe que saiu")).not.toBeInTheDocument();
  });

  it("plano 10: executora em conta diferente da mãe fica sob a mãe (nunca como raiz nem órfã); o filtro da conta dela acha a mãe", async () => {
    const mae = sess({ title: "Mãe na conta nova", orchestrator: true, account: "nova", status: "ativa" });
    const filha = sess({ title: "Filha na conta antiga", parent_id: mae.id, account: "antiga", status: "parada", stopped_reason: "limite_conta" });
    const m = indexSessions([mae, filha]);
    render(<SessionList map={m} selectedId={null} onSelect={() => {}} />);
    expect(screen.getByText("Mãe na conta nova")).toBeInTheDocument();
    expect(screen.queryByText("Filha na conta antiga")).not.toBeInTheDocument(); // sem filtro: só a raiz
    expect(screen.queryByText("Órfã")).not.toBeInTheDocument();
    await userEvent.selectOptions(screen.getByRole("combobox", { name: /conta/i }), "antiga"); // filtro pela conta da filha
    expect(screen.getByText("Mãe na conta nova")).toBeInTheDocument(); // a mãe segue aparecendo, com a filha embaixo dela
    expect(screen.queryByText("Filha na conta antiga")).not.toBeInTheDocument(); // a filha nunca vira raiz
  });

  it("o cartão não mostra branch nem 'sem commit' (plano 79, C): isso fica no painel de Git da sessão", () => {
    const git = { branch: "podium/faxina", ahead: 0, behind: 0, dirty: 2, worktree: null, pr: null, degradado: null };
    const m = indexSessions([{ ...pessoal, git }]);
    render(<SessionList map={m} selectedId={null} onSelect={() => {}} />);
    const linha = screen.getByRole("region", { name: "Sessões" });
    expect(within(linha).queryByText("podium/faxina")).not.toBeInTheDocument();
    expect(within(linha).queryByText(/sem commit/)).not.toBeInTheDocument();
  });

  it("sem filtro de área nem campo de busca (plano 70, item F do 16)", () => {
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    expect(screen.queryByRole("combobox", { name: "Filtrar por área" })).not.toBeInTheDocument();
    expect(screen.queryByText(/^(Pessoal|Trabalho)$/)).not.toBeInTheDocument();
    expect(screen.queryByRole("searchbox")).not.toBeInTheDocument();
    expect(screen.queryByPlaceholderText("Buscar")).not.toBeInTheDocument();
  });

  it("plano 70 (D): o cartão mostra modelo e esforço, na orquestradora e na executora/comum; sem modelo não mostra", () => {
    const comum = sess({ title: "Comum", model: "claude-sonnet-5-5", effort: "medium" });
    const codex = sess({ title: "Codex", agent: "codex", model: "gpt-6.2-astra", effort: "low" });
    const fora = sess({ title: "Fora do catálogo", model: "gpt-9-x", effort: "xhigh" });
    const vazio = sess({ title: "Sem modelo", model: "", effort: "high" });
    const orqM = sess({ title: "Orq", orchestrator: true, model: "claude-opus-5-5", effort: "high" });
    render(<SessionList map={indexSessions([comum, codex, fora, vazio, orqM])} selectedId={null} onSelect={() => {}} />);
    const txt = (t: string) => within(screen.getByText(t).closest("button")!).queryByTestId("modelo-cartao")?.textContent ?? null;
    expect(txt("Comum")).toBe("Sonnet 5.5 · Médio");
    expect(txt("Codex")).toBe("GPT 6.2 Astra · Baixo");
    expect(txt("Fora do catálogo")).toBe("gpt-9-x · Extra");
    expect(txt("Sem modelo")).toBeNull();
    expect(txt("Orq")).toBe("Opus 5.5 · Alto");
  });

  it("clicar seleciona a sessão e marca a atual", async () => {
    const onSelect = vi.fn();
    const u = userEvent.setup();
    render(<SessionList map={map} selectedId={pessoal.id} onSelect={onSelect} />);
    expect(screen.getByText("Podium").closest("button")).toHaveAttribute("aria-current", "true");
    await u.click(screen.getByText("Revisão pós-Core"));
    expect(onSelect).toHaveBeenCalledWith(orq.id);
  });

  it("cartão só traz nome, modelo · esforço e status: sem conta, sem pasta e sem ícone do agente (plano 79, C)", () => {
    const m = indexSessions([{ ...pessoal, account: "joao-silva@example.com", model: "claude-opus-5-5", effort: "high", subtitle: "fase 2" }]);
    render(<SessionList map={m} selectedId={null} onSelect={() => {}} />);
    const cartao = screen.getByText("Podium").closest("button")!;
    expect(within(cartao).queryByTestId("conta-cartao")).not.toBeInTheDocument();
    expect(within(cartao).queryByText(/joao-silva/)).not.toBeInTheDocument();
    expect(within(cartao).queryByText("fase 2")).not.toBeInTheDocument();
    expect(within(cartao).queryByRole("img")).not.toBeInTheDocument();
    expect(within(cartao).getByTestId("modelo-cartao")).toHaveTextContent("Opus 5.5 · Alto");
    expect(within(cartao).getByText("parada")).toBeInTheDocument();
  });

  it("status longo não é cortado com reticências: o texto não trunca e a linha quebra (plano 79, C)", () => {
    const o = sess({ title: "Orquestradora longa", orchestrator: true, status: "ativa", children_active: 12, cost_total_usd: 0 });
    render(<SessionList map={indexSessions([o])} selectedId={null} onSelect={() => {}} />);
    const status = screen.getByText("ativa · 12 rodando");
    // plano 172: o cartão é uma linha só; o rótulo longo fica no texto do leitor de tela (o ponto é o que aparece)
    expect(status.className).toMatch(/sr-only/);
  });

  it("plano 262: modelo · esforço e custo aparecem em TODAS as linhas, selecionada ou não (visíveis, sem sr-only)", () => {
    const s1 = sess({ title: "Podium", status: "ativa", model: "claude-opus-5-5", effort: "medium", cost_usd: 22.28 });
    const s2 = sess({ title: "Outra", status: "ativa", model: "claude-sonnet-5-5", effort: "high", cost_usd: 1.5 });
    const { rerender } = render(<SessionList map={indexSessions([s1, s2])} selectedId={null} onSelect={() => {}} />);
    for (const [id, modelo, custo] of [[s1.id, "Opus 5.5 · Médio", "US$ 22,28"], [s2.id, "Sonnet 5.5 · Alto", "US$ 1,50"]]) {
      const cartao = document.querySelector(`[data-session-id="${id}"]`) as HTMLElement;
      expect(within(cartao).getByTestId("linha-modelo-estado").className).not.toMatch(/sr-only/);
      expect(within(cartao).getByTestId("modelo-cartao")).toHaveTextContent(modelo);
      expect(within(cartao).getByTestId("custo-cartao")).toHaveTextContent(custo);
    }
    rerender(<SessionList map={indexSessions([s1, s2])} selectedId={s1.id} onSelect={() => {}} />);
    expect(screen.getAllByTestId("modelo-cartao")).toHaveLength(2);
    expect(screen.getAllByTestId("custo-cartao")).toHaveLength(2);
  });

  it("plano 86: o avatar da conta (perfil local) aparece no cartão com a cor e as iniciais do perfil, sem texto de conta", () => {
    localStorage.setItem("podium.perfis.v1", JSON.stringify({ ativo: "", porConta: { trabalho: { nome: "João Silva", foto: "", cor: 1, bio: "" } } }));
    try {
      render(<SessionList map={indexSessions([sess({ title: "Podium", status: "ativa" })])} selectedId={null} onSelect={() => {}} />);
      const av = screen.getByTestId("avatar-cartao");
      expect(av).toHaveAttribute("title", "João Silva");
      expect(av).toHaveTextContent("JS");
    } finally {
      localStorage.clear();
    }
  });

  it("Enter no cartão seleciona e pede o foco do terminal; o clique não pede (modo foco só com Enter)", async () => {
    const onSelect = vi.fn();
    const onFocar = vi.fn();
    const u = userEvent.setup();
    render(<SessionList map={map} selectedId={null} onSelect={onSelect} onFocarTerminal={onFocar} />);
    await u.click(screen.getByText("Podium"));
    expect(onSelect).toHaveBeenCalledWith(pessoal.id);
    expect(onFocar).not.toHaveBeenCalled();
    onSelect.mockClear();
    screen.getByText("Podium").closest("button")!.focus();
    await u.keyboard("{Enter}");
    expect(onSelect).toHaveBeenCalledTimes(1); // só uma vez: o Enter não vira clique também
    expect(onFocar).toHaveBeenCalledWith(pessoal.id);
  });

  it("duplo clique no cartão pede o terminal (tela inteira), exceto no título (lá renomeia, plano 19)", async () => {
    const onSelect = vi.fn();
    const onFocar = vi.fn();
    const u = userEvent.setup();
    render(<SessionList map={map} selectedId={null} onSelect={onSelect} onFocarTerminal={onFocar} onRename={() => {}} />);
    await u.dblClick(screen.getByText("Podium")); // título
    expect(onFocar).not.toHaveBeenCalled();
    fireEvent.keyDown(screen.getByRole("textbox"), { key: "Escape" });
    await u.dblClick(screen.getByText("Podium").closest("button")!);
    expect(onFocar).toHaveBeenCalledWith(pessoal.id);
  });

  describe("selos da orquestradora (plano 63, item F)", () => {
    const git = { branch: "main", ahead: 0, behind: 0, dirty: 2, worktree: null, pr: null, degradado: null };
    it("card da orquestradora não mostra 'N filhas paradas', 'N sem commit' nem a branch: isso é assunto dela, não do dono", () => {
      const o = sess({ title: "Mãe", orchestrator: true, status: "ativa", children_active: 1, children_stopped: 2, git });
      render(<SessionList map={indexSessions([o])} selectedId={null} onSelect={() => {}} />);
      expect(screen.getByText("Mãe")).toBeInTheDocument();
      expect(screen.queryByText(/filhas? parada/)).not.toBeInTheDocument();
      expect(screen.queryByText(/sem commit/)).not.toBeInTheDocument();
      expect(screen.queryByText("main")).not.toBeInTheDocument();
      expect(screen.queryByTestId("git-selos")).not.toBeInTheDocument();
    });

    it("sessão comum também não mostra branch nem 'sem commit' no cartão (plano 79); nunca tem selo de filhas", () => {
      render(<SessionList map={indexSessions([sess({ title: "Comum", orchestrator: false, children_stopped: 3, git })])} selectedId={null} onSelect={() => {}} />);
      expect(screen.getByText("Comum")).toBeInTheDocument();
      expect(screen.queryByText(/sem commit/)).not.toBeInTheDocument();
      expect(screen.queryByText("main")).not.toBeInTheDocument();
      expect(screen.queryByText(/filhas? parada/)).not.toBeInTheDocument();
    });
  });

  describe("orquestradora com executoras rodando (plano 16)", () => {
    const orqParada = (p: Partial<typeof orq> = {}) =>
      sess({ title: "Identidade: fecha", orchestrator: true, status: "parada", cost_usd: 0.446, cost_total_usd: 1.143, children_active: 2, ...p });

    it("parada de verdade com filhas vivas aparece ativa, com a contagem", () => {
      const o = orqParada();
      render(<SessionList map={indexSessions([o])} selectedId={null} onSelect={() => {}} />);
      expect(screen.getByText("ativa · 2 rodando")).toBeInTheDocument();
      expect(screen.queryByText("parada")).not.toBeInTheDocument();
    });

    it("sem filhas vivas continua parada", () => {
      render(<SessionList map={indexSessions([orqParada({ children_active: 0 })])} selectedId={null} onSelect={() => {}} />);
      expect(screen.getByText("parada")).toBeInTheDocument();
      expect(screen.queryByText(/rodando/)).not.toBeInTheDocument();
    });

    it("daemon antigo (sem children_active) não quebra: parada", () => {
      const o = orqParada();
      delete (o as { children_active?: number }).children_active;
      render(<SessionList map={indexSessions([o])} selectedId={null} onSelect={() => {}} />);
      expect(screen.getByText("parada")).toBeInTheDocument();
    });

    it("quando a própria orquestradora precisa do dono, 'precisa de você' tem prioridade", () => {
      render(<SessionList map={indexSessions([orqParada({ status: "precisa_voce" })])} selectedId={null} onSelect={() => {}} />);
      expect(screen.getByText("precisa de você")).toBeInTheDocument();
      expect(screen.queryByText(/rodando/)).not.toBeInTheDocument();
    });

    it("a mudança das filhas chega pelo session.updated e o cartão acompanha sem recarregar", () => {
      const o = orqParada({ children_active: 0, cost_total_usd: 0.446 });
      const { rerender } = render(<SessionList map={indexSessions([o])} selectedId={null} onSelect={() => {}} />);
      expect(screen.getByText("parada")).toBeInTheDocument();
      expect(screen.getByText("Identidade: fecha").closest("button")).toHaveAttribute("title", "Gasto US$ 0,45");
      rerender(<SessionList map={indexSessions([{ ...o, children_active: 2, cost_total_usd: 1.143 }])} selectedId={null} onSelect={() => {}} />);
      expect(screen.getByText("ativa · 2 rodando")).toBeInTheDocument();
      expect(screen.getByText("Identidade: fecha").closest("button")).toHaveAttribute("title", "própria US$ 0,45 + executoras US$ 0,70");
    });
  });

  describe("custo somado pelo daemon (plano 16, item G)", () => {
    it("o cartão mostra o total (própria + executoras); o title explica a divisão a partir do cost_total_usd", () => {
      const o = sess({ title: "Orq", orchestrator: true, cost_usd: 0.446, cost_total_usd: 1.143, children_active: 2 });
      render(<SessionList map={indexSessions([o])} selectedId={null} onSelect={() => {}} />);
      expect(screen.getByTestId("custo-cartao")).toHaveTextContent("US$ 1,14");
      expect(screen.getByText("Orq").closest("button")).toHaveAttribute("title", "própria US$ 0,45 + executoras US$ 0,70");
    });

    it("sem selos o valor fica na linha de status; com selos, na linha dos selos", () => {
      const s = sess({ title: "Solta", status: "ativa", cost_usd: 1.234, cost_total_usd: 1.234 });
      const o = sess({ title: "Orq", orchestrator: true, status: "ativa", cost_usd: 1, cost_total_usd: 2 });
      render(<SessionList map={indexSessions([s, o])} selectedId={null} onSelect={() => {}} />);
      const valores = screen.getAllByTestId("custo-cartao");
      expect(valores).toHaveLength(2);
      const vSolta = valores.find((v) => v.textContent === "US$ 1,23")!;
      const vOrq = valores.find((v) => v.textContent === "US$ 2,00")!;
      expect(vSolta.parentElement).not.toContainElement(screen.getAllByTestId("selo-papel")[0]!);
      expect(vOrq.parentElement).toContainElement(screen.getByTestId("selo-papel"));
      expect(vSolta).toHaveAttribute("aria-label", "Custo: US$ 1,23");
    });

    it("custo abaixo de US$ 0,005 não mostra nada", () => {
      const s = sess({ title: "Zerada", cost_usd: 0.004, cost_total_usd: 0.004 });
      render(<SessionList map={indexSessions([s])} selectedId={null} onSelect={() => {}} />);
      expect(screen.queryByTestId("custo-cartao")).not.toBeInTheDocument();
    });

    it("o cliente não soma filhas por conta própria", () => {
      const o = sess({ title: "Orq", orchestrator: true, cost_usd: 1, cost_total_usd: 1.5 });
      const morta = sess({ parent_id: o.id, status: "encerrada", cost_usd: 0.5, cost_total_usd: 0.5 });
      const viva = sess({ parent_id: o.id, cost_usd: 0, cost_total_usd: 0 });
      render(<SessionList map={indexSessions([o, morta, viva])} selectedId={null} onSelect={() => {}} />);
      expect(screen.getByText("Orq").closest("button")).toHaveAttribute("title", "própria US$ 1,00 + executoras US$ 0,50");
    });

    it("sessão sem filhas: title simples com o gasto próprio", () => {
      const s = sess({ title: "Solta", cost_usd: 0.05, cost_total_usd: 0.05 });
      render(<SessionList map={indexSessions([s])} selectedId={null} onSelect={() => {}} />);
      expect(screen.getByText("Solta").closest("button")).toHaveAttribute("title", "Gasto US$ 0,05");
    });

    it("daemon antigo (sem cost_total_usd): mostra o custo próprio, sem inventar soma", () => {
      const s = sess({ title: "Velha", cost_usd: 0.77 });
      render(<SessionList map={indexSessions([s])} selectedId={null} onSelect={() => {}} />);
      expect(screen.getByText("Velha").closest("button")).toHaveAttribute("title", "Gasto US$ 0,77");
    });
  });

  describe("papel de orquestradora em texto (plano 79, C; antes só ícone)", () => {
    it("'Orquestradora' escrito só nas orquestradoras, em qualquer estado, com a explicação no tooltip", () => {
      const o1 = sess({ title: "Orq A", orchestrator: true, status: "parada", cost_total_usd: 0 });
      const o2 = sess({ title: "Orq B", orchestrator: true, status: "precisa_voce", children_active: 3, cost_total_usd: 0 });
      const n = sess({ title: "Comum", status: "ativa" });
      render(<SessionList map={indexSessions([o1, o2, n])} selectedId={null} onSelect={() => {}} />);
      const selos = screen.getAllByTestId("selo-papel");
      expect(selos).toHaveLength(2);
      for (const i of selos) {
        expect(i).toHaveTextContent(/^Orquestradora$/);
        expect(i.closest("button")).not.toBeNull();
        expect(i).toHaveAttribute("title", expect.stringContaining("abre outras sessões"));
        expect(i.querySelector("svg")).toHaveAttribute("aria-hidden", "true"); // o ícone é enfeite: o nome é o texto
      }
      const comum = screen.getByText("Comum").closest("button")!;
      expect(within(comum).queryByTestId("selo-papel")).not.toBeInTheDocument();
    });

    it("sem ícone com nome próprio: o leitor de tela lê 'Orquestradora' uma vez só", () => {
      const o = sess({ title: "Orq", orchestrator: true, agent: "claude" });
      render(<SessionList map={indexSessions([o])} selectedId={null} onSelect={() => {}} />);
      const cartao = screen.getByText("Orq").closest("button")!;
      expect(within(cartao).queryAllByRole("img")).toHaveLength(0);
      expect(within(cartao).getAllByText("Orquestradora")).toHaveLength(1);
    });

    it("selos Auto e Órfã explicam o que são (tooltip e texto para leitor de tela)", () => {
      const auto = sess({ title: "Mãe auto", orchestrator: true, orchestrator_reason: "pedido com várias frentes" });
      const morta = sess({ title: "Mãe que saiu", orchestrator: true, status: "encerrada" });
      const orfa = sess({ title: "Filha órfã", parent_id: morta.id, orphan: true, status: "parada" });
      render(<SessionList map={indexSessions([auto, morta, orfa])} selectedId={null} onSelect={() => {}} />);
      const a = screen.getByTestId("selo-orquestrando");
      expect(a).toHaveTextContent(/^Auto: virou orquestradora sozinha\. Orquestrando: pedido com várias frentes$/);
      expect(a).toHaveAttribute("title", expect.stringContaining("sem você marcar"));
      const o = screen.getByTestId("selo-orfa");
      expect(o).toHaveAttribute("title", expect.stringContaining("foi encerrada"));
      expect(o.querySelector(".sr-only")).toHaveTextContent(/orquestradora que a abriu foi encerrada/);
    });
  });
});

describe("lista sem worktrees encerrados (plano 63, item E)", () => {
  it("a lista de sessões não mostra mais a seção de worktrees de sessões encerradas", () => {
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    expect(screen.queryByText(/Worktrees de sessões encerradas/)).not.toBeInTheDocument();
    expect(screen.queryByText(/Worktrees pendentes/)).not.toBeInTheDocument();
  });
});
