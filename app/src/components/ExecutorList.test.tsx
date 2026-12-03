import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Session } from "@contrato/types";
import { sess } from "@/test/fixtures";
import { ExecutorList, temExecutoras } from "./ExecutorList";

const agora = new Date("2026-11-28T12:30:00Z");

describe("ExecutorList (plano 21)", () => {
  it("cartão de filha parada mostra há quanto tempo e por quê", () => {
    const mae = sess({ orchestrator: true });
    const f = sess({ parent_id: mae.id, status: "parada", stopped_at: "2026-11-28T12:18:00Z", stopped_reason: "fim_do_turno" });
    render(<ExecutorList parent={mae} executors={[f]} selectedId={null} onSelect={() => {}} agora={agora} />);
    const cartao = screen.getByRole("button", { name: new RegExp(f.title) });
    expect(within(cartao).getByText(/parada há 12 min/)).toBeInTheDocument();
    expect(within(cartao).getByText(/fim do turno/)).toBeInTheDocument();
  });

  it("plano 62: 'parada há agora há pouco' não existe mais; filha esperando segundo plano é trabalho, com alvo e tempo", () => {
    const mae = sess({ orchestrator: true });
    const recente = sess({ parent_id: mae.id, title: "Recente", status: "parada", stopped_at: "2026-11-28T12:29:50Z", stopped_reason: "fim_do_turno" });
    const fundo = sess({ parent_id: mae.id, title: "NoFundo", status: "parada", stopped_at: "2026-11-28T12:18:00Z", stopped_reason: "background", stopped_detail: "preflight" });
    render(<ExecutorList parent={mae} executors={[recente, fundo]} selectedId={null} onSelect={() => {}} agora={agora} />);
    expect(screen.queryByText(/há agora há pouco/)).not.toBeInTheDocument();
    expect(within(screen.getByRole("button", { name: /Recente/ })).getByText(/parada agora há pouco/)).toBeInTheDocument();
    const c = screen.getByRole("button", { name: /NoFundo/ });
    expect(within(c).getByText("esperando segundo plano")).toBeInTheDocument();
    expect(within(c).getByText(/preflight · há 12 min/)).toBeInTheDocument();
    expect(within(c).queryByText(/fim do turno|parada há/)).not.toBeInTheDocument();
  });

  it("plano 29: filha que concluiu e se encerrou sozinha mostra o motivo 'concluída', não 'parada há'", () => {
    const mae = sess({ orchestrator: true });
    const f = sess({ parent_id: mae.id, status: "encerrada", stopped_reason: "concluido", stopped_at: "" });
    render(<ExecutorList parent={mae} executors={[f]} selectedId={null} onSelect={() => {}} agora={agora} />);
    const cartao = screen.getByRole("button", { name: new RegExp(f.title) });
    expect(within(cartao).getByText(/concluída: encerrou sozinha/)).toBeInTheDocument();
    expect(within(cartao).queryByText(/parada há/)).not.toBeInTheDocument();
  });

  it("plano 29: encerrada por outro motivo não mostra o texto de concluída", () => {
    const mae = sess({ orchestrator: true });
    const f = sess({ parent_id: mae.id, status: "encerrada", stopped_reason: "" });
    render(<ExecutorList parent={mae} executors={[f]} selectedId={null} onSelect={() => {}} agora={agora} />);
    expect(screen.queryByText(/concluída: encerrou sozinha/)).not.toBeInTheDocument();
  });

  it("filha ativa não mostra tempo parado", () => {
    const mae = sess({ orchestrator: true });
    const f = sess({ parent_id: mae.id, status: "ativa", stopped_at: "" });
    render(<ExecutorList parent={mae} executors={[f]} selectedId={null} onSelect={() => {}} agora={agora} />);
    expect(screen.queryByText(/parada há/)).not.toBeInTheDocument();
  });

  it("cabeçalho da orquestradora mostra o selo N filhas paradas, e some com zero", () => {
    const mae = sess({ orchestrator: true, children_stopped: 2 });
    const { rerender } = render(<ExecutorList parent={mae} executors={[]} selectedId={null} onSelect={() => {}} agora={agora} />);
    expect(screen.getByText("2 filhas paradas")).toBeInTheDocument();
    rerender(<ExecutorList parent={{ ...mae, children_stopped: 0 }} executors={[]} selectedId={null} onSelect={() => {}} agora={agora} />);
    expect(screen.queryByText(/filhas? parada/)).not.toBeInTheDocument();
  });

  describe("coluna estreita (plano 23, item C)", () => {
    const mae = sess({ orchestrator: true });
    const monta = (execs: ReturnType<typeof sess>[], parent = mae) =>
      render(<ExecutorList parent={parent} executors={execs} selectedId={null} onSelect={() => {}} agora={agora} />);

    it("contador por extenso, sem zeros e sem abreviar: '2 rodando, 1 parada'", () => {
      monta([sess({ parent_id: mae.id, status: "ativa" }), sess({ parent_id: mae.id, status: "ativa" }), sess({ parent_id: mae.id, status: "parada" })]);
      expect(screen.getByTestId("contador-executoras")).toHaveTextContent(/^2 rodando, 1 parada$/);
    });

    it("plurais e 'esperando você' quando há pedido pendente; zero executoras não mostra contador", () => {
      monta([sess({ parent_id: mae.id, status: "precisa_voce" }), sess({ parent_id: mae.id, status: "parada" }), sess({ parent_id: mae.id, status: "parada" })]);
      expect(screen.getByTestId("contador-executoras")).toHaveTextContent(/^1 esperando você, 2 paradas$/);
    });

    it("sem executoras: sem contador", () => {
      monta([]);
      expect(screen.queryByTestId("contador-executoras")).not.toBeInTheDocument();
    });

    it("o contador e o selo ficam na linha de baixo do título da coluna e podem quebrar entre si (não cortam)", () => {
      monta([sess({ parent_id: mae.id, status: "ativa" })], { ...mae, children_stopped: 3 });
      const linha = screen.getByTestId("executoras-resumo");
      expect(linha.className).toMatch(/flex-wrap/);
      for (const id of ["contador-executoras", "selo-executoras-paradas"]) {
        const el = within(linha).getByTestId(id);
        expect(el.className).not.toMatch(/truncate/);
        expect(el.className).toMatch(/whitespace-nowrap/);
      }
      expect(within(linha).getByTestId("selo-executoras-paradas")).toHaveTextContent("3 filhas paradas");
    });

    it("título do cartão ganha até 2 linhas (não 1 com …) e tem tooltip", () => {
      const longo = "04a · migrations do Core com um título bem comprido que não cabe";
      monta([sess({ parent_id: mae.id, title: longo, cost_usd: 1.5 })]);
      const t = screen.getByText(longo);
      expect(t.className).toMatch(/line-clamp-2/);
      expect(t.className).not.toMatch(/truncate/);
      expect(t).toHaveAttribute("title", longo);
    });

    it("status do cartão não é cortado (plano 84: branch e chips de git saíram da vista, ficam nos Detalhes)", () => {
      const git = { branch: "podium/podium-23-cabecalho-da-sessao", ahead: 0, behind: 0, dirty: 0, worktree: { path: "/x/wt", branch: "b", removable: false, blockers: [] }, pr: null, degradado: null };
      monta([sess({ parent_id: mae.id, status: "precisa_voce", git })]);
      const st = screen.getByText("precisa de você");
      expect(st.closest("[data-testid=status-executora]")!.className).toMatch(/flex-none/);
    });
  });
});

// Plano 64 (item A): cada card de executora tem o mesmo menu de sessão (⋯, botão direito, tecla de menu) e age só nela.
describe("ExecutorList: menu de cada executora (plano 64)", () => {
  const mae = sess({ orchestrator: true, title: "Mãe" });
  const f1 = sess({ parent_id: mae.id, title: "Executora Um", status: "ativa" });
  const f2 = sess({ parent_id: mae.id, title: "Executora Dois", status: "parada" });
  const monta = (over: Partial<React.ComponentProps<typeof ExecutorList>> = {}, execs = [f1, f2]) => {
    const acoes = {
      onSelect: vi.fn(),
      onRename: vi.fn(),
      onMover: vi.fn(),
      onEnd: vi.fn(),
      onCopyId: vi.fn(),
      onResume: vi.fn(),
      onAbrirEditor: vi.fn(),
    };
    render(<ExecutorList parent={mae} executors={execs} selectedId={null} {...acoes} {...over} agora={agora} />);
    return acoes;
  };
  const gatilho = (titulo: string) => screen.getByRole("button", { name: `Ações de ${titulo}` });

  it("cada card tem o botão ⋯ e o menu traz Renomear, Mover para outra conta, Abrir no editor, Copiar id e Encerrar", async () => {
    const u = userEvent.setup();
    monta();
    await u.click(gatilho("Executora Um"));
    const menu = screen.getByRole("menu", { name: "Ações de Executora Um" });
    for (const nome of [/Renomear/, /Mover para outra conta/, /Abrir no editor/, /Copiar id/, /Encerrar/]) expect(within(menu).getByRole("menuitem", { name: nome })).toBeInTheDocument();
  });

  it("Mover age só na executora do card: a irmã e a mãe não são tocadas, e o clique do ⋯ não seleciona o card", async () => {
    const u = userEvent.setup();
    const a = monta();
    await u.click(gatilho("Executora Dois"));
    await u.click(screen.getByRole("menuitem", { name: /Mover para outra conta/ }));
    expect(a.onMover).toHaveBeenCalledTimes(1);
    expect(a.onMover.mock.calls[0][0].id).toBe(f2.id);
    expect(a.onSelect).not.toHaveBeenCalled();
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  });

  it("botão direito no card abre o menu daquela executora, na posição do clique", () => {
    const a = monta();
    fireEvent.contextMenu(screen.getByRole("button", { name: /^Executora Um/ }), { clientX: 40, clientY: 50 });
    expect(screen.getByRole("menu", { name: "Ações de Executora Um" })).toBeInTheDocument();
    expect(a.onSelect).not.toHaveBeenCalled();
  });

  it("tecla de menu (Shift+F10) no card focado abre o menu, e Esc devolve o foco ao card", async () => {
    const u = userEvent.setup();
    monta();
    const card = screen.getByRole("button", { name: /^Executora Dois/ });
    card.focus();
    await u.keyboard("{Shift>}{F10}{/Shift}");
    expect(screen.getByRole("menu", { name: "Ações de Executora Dois" })).toBeInTheDocument();
    await u.keyboard("{Escape}");
    await vi.waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());
    expect(card).toHaveFocus();
  });

  it("Renomear troca o título do card por um campo; Enter salva naquela executora", async () => {
    const u = userEvent.setup();
    const a = monta();
    await u.click(gatilho("Executora Um"));
    await u.click(screen.getByRole("menuitem", { name: /Renomear/ }));
    const campo = await screen.findByRole("textbox", { name: "Novo título" });
    await u.clear(campo);
    await u.type(campo, "Nome novo{Enter}");
    expect(a.onRename).toHaveBeenCalledWith(expect.objectContaining({ id: f1.id }), "Nome novo");
    expect(screen.queryByRole("textbox", { name: "Novo título" })).not.toBeInTheDocument();
  });

  it("executora encerrada oferece Retomar e não oferece Encerrar", async () => {
    const u = userEvent.setup();
    const enc = sess({ parent_id: mae.id, title: "Já encerrada", status: "encerrada" });
    const a = monta({}, [enc]);
    await u.click(gatilho("Já encerrada"));
    expect(screen.queryByRole("menuitem", { name: /Encerrar/ })).not.toBeInTheDocument();
    await u.click(screen.getByRole("menuitem", { name: /Retomar/ }));
    expect(a.onResume).toHaveBeenCalledWith(expect.objectContaining({ id: enc.id }));
  });

  it("sem nenhuma ação passada (daemon/tela sem menu) não aparece ⋯ nem menu de contexto", () => {
    render(<ExecutorList parent={mae} executors={[f1]} selectedId={null} onSelect={() => {}} agora={agora} />);
    expect(screen.queryByRole("button", { name: /Ações de/ })).not.toBeInTheDocument();
    fireEvent.contextMenu(screen.getByRole("button", { name: /^Executora Um/ }));
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  });

  it("o ⋯ é alvo de toque grande no celular (h-11 w-11) e o card reserva espaço para ele", () => {
    monta();
    expect(gatilho("Executora Um").className).toMatch(/h-11 w-11/);
    expect(screen.getByRole("button", { name: /^Executora Um/ }).className).toMatch(/pr-12/);
  });
});

// Plano 84 (item A): o card da executora mostra só o essencial; o resto fica atrás de "Detalhes".
describe("ExecutorList: card enxuto (plano 84, item A)", () => {
  const mae = sess({ orchestrator: true, title: "Mãe" });
  const git = { branch: "podium/plano-84", ahead: 1, behind: 0, dirty: 3, worktree: { path: "/wt/plano-84", branch: "podium/plano-84", removable: false, blockers: [] }, pr: { number: 95, url: "https://x/pr/95", state: "aberto" as const, checks: { state: "ok" as const, total: 3, failing: 0, pending: 0 } }, degradado: null };
  const f = sess({ parent_id: mae.id, title: "Executora 84", status: "ativa", model: "claude-sonnet-5-5", effort: "high", cost_usd: 2.34, git, account: "conta-x", folder: "/proj/x" });
  const monta = (etapas?: Record<string, string>) =>
    render(<ExecutorList parent={mae} executors={[f]} selectedId={null} onSelect={() => {}} agora={agora} etapas={etapas} />);
  const card = () => screen.getByTestId("card-executora");
  const detalhes = () => within(card()).getByTestId("detalhes-executora") as HTMLDetailsElement;

  it("à vista: nome, status em texto, modelo + esforço e a etapa; nada de branch, worktree, PR nem id (o custo, plano 07, fica no canto inferior direito)", () => {
    monta({ [f.id]: "Testes focados rodando (12 de 40)" });
    const c = card();
    const botao = within(c).getByRole("button", { name: /^Executora 84/ });
    expect(within(botao).getByText("Executora 84")).toBeInTheDocument();
    expect(within(botao).getByTestId("status-executora")).toHaveTextContent(/^ativa$/);
    expect(within(botao).getByTestId("modelo-executora")).toHaveTextContent(/^.*· Alto$/);
    expect(within(botao).getByTestId("etapa-executora")).toHaveTextContent("Testes focados rodando (12 de 40)");
    for (const texto of [/podium\/plano-84/, /worktree/, /sem commit/, /^PR/, f.id]) expect(botao.textContent).not.toMatch(texto);
  });

  describe("custo no canto inferior direito (plano 07)", () => {
    const um = (over: Partial<Session>, etapas?: Record<string, string>) => {
      const g = sess({ parent_id: mae.id, title: "Exec custo", status: "ativa", cost_usd: 2.34, ...over });
      render(<ExecutorList parent={mae} executors={[g]} selectedId={null} onSelect={() => {}} agora={agora} etapas={etapas?.[""] ? { [g.id]: etapas[""] } : undefined} />);
      return within(screen.getByTestId("card-executora"));
    };
    const custo = (c: ReturnType<typeof um>) => c.getByTestId("custo-executora");

    it("fica fora da linha do título, discreto e com aria-label", () => {
      const c = um({});
      const v = custo(c);
      expect(v).toHaveAttribute("aria-label", "Custo: US$ 2,34");
      expect(v.className).toMatch(/ml-auto/);
      expect(v.className).toMatch(/text-muted-foreground/);
      expect(v.className).not.toMatch(/text-run|font-medium|absolute/);
      expect(v.parentElement).not.toBe(c.getByText("Exec custo").parentElement);
    });
    it("na linha de status quando não há detalhe", () => {
      const c = um({});
      expect(custo(c).parentElement).toBe(c.getByTestId("status-executora").parentElement);
    });
    it("na linha de detalhe quando parada com motivo", () => {
      const c = um({ status: "parada", stopped_reason: "fim_do_turno" });
      const linha = custo(c).parentElement!;
      expect(linha).not.toBe(c.getByTestId("status-executora").parentElement);
      expect(linha.textContent).toMatch(/fim do turno/);
    });
    it("numa linha própria depois da etapa quando há etapa", () => {
      const c = um({}, { "": "Rodando testes" });
      expect(custo(c).parentElement!.previousElementSibling).toBe(c.getByTestId("etapa-executora"));
    });
    it("abaixo de US$ 0,005 não aparece", () => {
      const c = um({ cost_usd: 0.004 });
      expect(c.queryByTestId("custo-executora")).toBeNull();
    });
    it("no modo editando continua no cartão", async () => {
      const g = sess({ parent_id: mae.id, title: "Exec custo", status: "ativa", cost_usd: 2.34 });
      render(<ExecutorList parent={mae} executors={[g]} selectedId={null} onSelect={() => {}} agora={agora} onRename={() => {}} />);
      expect(screen.getByTestId("custo-executora")).toBeInTheDocument();
    });
  });

  it("branch, worktree, custo, conta, pasta, PR e id estão nos Detalhes, fechados", () => {
    monta();
    const d = detalhes();
    expect(d.open).toBe(false);
    expect(within(d).getByText("Detalhes")).toBeInTheDocument();
    expect(d).toHaveTextContent("podium/plano-84 · 3 sem commit");
    expect(d).toHaveTextContent("/wt/plano-84");
    expect(d).toHaveTextContent("US$ 2,34");
    expect(d).toHaveTextContent("conta-x");
    expect(d).toHaveTextContent("/proj/x");
    expect(d).toHaveTextContent(f.id);
    expect(within(d).getByText(/#95|95/)).toBeInTheDocument();
  });

  it("sem etapa reportada não aparece a linha; com etapa longa a linha tem no máximo 2 linhas e o texto inteiro no hover e nos Detalhes", () => {
    const longa = "Reescrevendo o ExecutorList para esconder branch, worktree, custo e PR atrás de um disclosure e provando com teste";
    const { unmount } = monta();
    expect(screen.queryByTestId("etapa-executora")).not.toBeInTheDocument();
    unmount();
    monta({ [f.id]: longa });
    const e = screen.getByTestId("etapa-executora");
    expect(e.className).toMatch(/line-clamp-2/);
    expect(e).toHaveAttribute("title", longa);
    expect(within(detalhes()).getByText(longa)).toBeInTheDocument();
  });

  it("o Detalhes abre pelo teclado sem selecionar o card, e o ⋯ continua acessível", async () => {
    const u = userEvent.setup();
    const onSelect = vi.fn();
    render(<ExecutorList parent={mae} executors={[f]} selectedId={null} onSelect={onSelect} onRename={() => {}} agora={agora} />);
    const resumo = screen.getByText("Detalhes");
    resumo.focus();
    await u.click(resumo);
    expect(detalhes().open).toBe(true);
    expect(onSelect).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Ações de Executora 84" })).toBeInTheDocument();
  });

  it("o resumo do Detalhes é alvo de toque grande no celular", () => {
    monta();
    expect(within(detalhes()).getByText("Detalhes").closest("summary")!.className).toMatch(/min-h-\[44px\]/);
  });

  it("o PR nos Detalhes abre pelo mesmo gancho de abrir PR da executora", async () => {
    const u = userEvent.setup();
    const onAbrirPR = vi.fn();
    render(<ExecutorList parent={mae} executors={[f]} selectedId={null} onSelect={() => {}} onAbrirPR={onAbrirPR} agora={agora} />);
    await u.click(screen.getByText("Detalhes"));
    await u.click(within(detalhes()).getByRole("button", { name: /Abrir no navegador/ }));
    expect(onAbrirPR).toHaveBeenCalledWith(expect.objectContaining({ id: f.id }));
  });
});

// Plano 84 (R2-6): sem orquestradora nem filha, não há coluna.
describe("ExecutorList: coluna recolhida (plano 84, item F)", () => {
  it("sessão normal sem executoras não renderiza a coluna; nenhuma sessão também não", () => {
    const normal = sess({ orchestrator: false });
    const { container, rerender } = render(<ExecutorList parent={normal} executors={[]} selectedId={null} onSelect={() => {}} agora={agora} />);
    expect(container).toBeEmptyDOMElement();
    rerender(<ExecutorList parent={null} executors={[]} selectedId={null} onSelect={() => {}} agora={agora} />);
    expect(container).toBeEmptyDOMElement();
    expect(temExecutoras(normal, [])).toBe(false);
  });

  it("volta quando a sessão vira orquestradora (mesmo sem filhas) ou ganha uma filha", () => {
    const normal = sess({ orchestrator: false });
    const { rerender } = render(<ExecutorList parent={normal} executors={[]} selectedId={null} onSelect={() => {}} agora={agora} />);
    rerender(<ExecutorList parent={{ ...normal, orchestrator: true }} executors={[]} selectedId={null} onSelect={() => {}} agora={agora} />);
    expect(screen.getByRole("complementary", { name: "Executoras" })).toHaveTextContent("Nenhuma executora ainda.");
    rerender(<ExecutorList parent={normal} executors={[sess({ parent_id: normal.id })]} selectedId={null} onSelect={() => {}} agora={agora} />);
    expect(screen.getByRole("complementary", { name: "Executoras" })).toBeInTheDocument();
    expect(temExecutoras(normal, [sess({ parent_id: normal.id })])).toBe(true);
  });

  it("plano 10: executora em conta diferente da mãe aparece sob ela sem selo e mantém a conta no cartão", () => {
    const mae = sess({ orchestrator: true, account: "nova" });
    const igual = sess({ parent_id: mae.id, title: "Mesma", account: "nova", status: "ativa" });
    const outra = sess({ parent_id: mae.id, title: "Ficou", account: "antiga", status: "parada", stopped_reason: "limite_conta" });
    render(<ExecutorList parent={mae} executors={[igual, outra]} selectedId={null} onSelect={() => {}} agora={agora} />);
    const cartaoOutra = screen.getByRole("button", { name: /Ficou/ });
    expect(within(cartaoOutra).getByTestId("conta-executora")).toBeInTheDocument();
    expect(cartaoOutra).not.toHaveTextContent("conta diferente da m");
    expect(screen.queryByTestId("selo-conta-diferente")).not.toBeInTheDocument();
  });
});

describe("plano 173: executoras sem rolagem horizontal", () => {
  it("N executoras com títulos longos ficam na vertical: a lista não rola na horizontal e os cartões quebram linha", () => {
    const mae = sess({ orchestrator: true, account: "conta-a" });
    const longo = "titulo-sem-espacos-".repeat(12);
    const fs = Array.from({ length: 12 }, (_, i) => sess({ parent_id: mae.id, title: `${i}-${longo}`, account: "conta-b" }));
    render(<ExecutorList parent={mae} executors={fs} selectedId={null} onSelect={() => {}} agora={agora} />);
    const lista = screen.getByTestId("lista-executoras");
    expect(lista.className).toContain("scroll-y"); // overflow-x escondido, só vertical
    expect(lista.className).not.toMatch(/overflow-x-(auto|scroll)/);
    const cartoes = screen.getAllByTestId("card-executora");
    expect(cartoes).toHaveLength(12);
    for (const c of cartoes) {
      expect(within(c).getAllByText(/titulo-sem-espacos/)[0].className).toMatch(/break-words|line-clamp/);
      expect(within(c).getByTestId("conta-executora")).toBeInTheDocument();
    }
  });
});
