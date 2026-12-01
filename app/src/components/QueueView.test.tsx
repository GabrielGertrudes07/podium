import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Decision, QueueItem } from "@contrato/types";
import { pedido, sess } from "@/test/fixtures";
import { ApiError } from "@/lib/api";
import { daLista, type FilaEstado } from "@/lib/queue";
import { indexSessions } from "@/lib/sessions";
import { QueueView } from "./QueueView";
import { expectLimitesDoModal } from "@/test/modal";

const sessao = sess({ title: "Projeto exemplo" });
const sessoes = indexSessions([sessao]);

function monta(itens: QueueItem[], extra: Partial<Parameters<typeof QueueView>[0]> = {}, fila?: FilaEstado) {
  const decide = vi.fn(async (id: string, d: Decision) => {
    const it = itens.find((i) => i.id === id)!;
    return { ...it, status: d === "aprovar" ? ("aprovado" as const) : ("negado" as const), reason: "dono" };
  });
  const props = {
    fila: fila ?? daLista(itens),
    carga: "ok" as const,
    message: "",
    sessions: sessoes,
    api: { decideQueue: decide },
    onDecided: vi.fn(),
    onReload: vi.fn(),
    onOpenSession: vi.fn(),
    ...extra,
  };
  render(<QueueView {...props} />);
  return { ...props, decide };
}

const p = (risk: QueueItem["risk"], command: string, extra: Partial<QueueItem> = {}) => pedido({ session_id: sessao.id, risk, command, ...extra });

describe("QueueView: o que aparece", () => {
  it("mostra o comando exato, o risco em texto e ícone, a prévia e a sessão", () => {
    monta([p("alto", "rm -rf dist && git push --force", { preview: "apagaria 2 pastas" })]);
    expect(screen.getByLabelText("Comando exato")).toHaveTextContent("rm -rf dist && git push --force");
    expect(screen.getByLabelText("Prévia do efeito")).toHaveTextContent("apagaria 2 pastas");
    const risco = screen.getByText("Risco alto");
    expect(risco.parentElement).toHaveTextContent("⬣"); // ícone junto do texto: não é só cor
    expect(screen.getByText("Projeto exemplo")).toBeInTheDocument();
  });

  it("o comando é texto, nunca HTML: <img onerror> aparece escrito e não vira elemento", () => {
    monta([p("medio", `echo "<img src=x onerror=alert(1)>"`)]);
    expect(document.querySelector("img")).toBeNull();
    expect(screen.getByLabelText("Comando exato")).toHaveTextContent("<img src=x onerror=alert(1)>");
  });

  it("estado vazio, carregando e erro (com tentar de novo)", async () => {
    const u = userEvent.setup();
    const { unmount } = render(
      <QueueView fila={daLista([])} carga="ok" message="" sessions={sessoes} api={{ decideQueue: vi.fn() }} onDecided={vi.fn()} onReload={vi.fn()} onOpenSession={vi.fn()} />,
    );
    expect(screen.getByTestId("fila-vazia")).toHaveTextContent("Nada esperando você");
    unmount();
    const onReload = vi.fn();
    render(
      <QueueView fila={daLista([])} carga="erro" message="Não consegui falar com o daemon." sessions={sessoes} api={{ decideQueue: vi.fn() }} onDecided={vi.fn()} onReload={onReload} onOpenSession={vi.fn()} />,
    );
    expect(screen.getByRole("alert")).toHaveTextContent("Não consegui falar com o daemon.");
    expect(screen.queryByTestId("fila-vazia")).not.toBeInTheDocument(); // erro não se passa por "fila vazia"
    await u.click(screen.getByRole("button", { name: "Tentar de novo" }));
    expect(onReload).toHaveBeenCalledTimes(1);
  });

  it("pergunta não tem aprovar nem negar: leva ao terminal", async () => {
    const u = userEvent.setup();
    const q = p("baixo", "Qual banco usar?", { kind: "pergunta" });
    const { onOpenSession } = monta([q]);
    expect(screen.queryByRole("button", { name: "Aprovar" })).not.toBeInTheDocument();
    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Abrir sessão" }));
    expect(onOpenSession).toHaveBeenCalledWith(sessao.id);
  });

  it("plano 67C: pergunta de sessão em chat leva à conversa, não ao terminal; plano de chat oferece abrir a conversa para ajustar", async () => {
    const u = userEvent.setup();
    const emChat = indexSessions([sess({ id: sessao.id, title: "Projeto exemplo", mode: "chat" })]);
    const q = p("baixo", "Qual banco usar?", { kind: "pergunta" });
    const { onOpenSession } = monta([q, p("baixo", "plano", { kind: "plano", id: "plano-1" })], { sessions: emChat });
    expect(screen.queryByText(/Responda no terminal/)).not.toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Abrir conversa" }));
    expect(onOpenSession).toHaveBeenCalledWith(sessao.id);
    expect(screen.getByRole("button", { name: "Abrir conversa para ajustar" })).toBeInTheDocument();
  });

  it("pedido da orquestradora: texto do agente aparece como texto, com a prévia fixa, e se decide como os outros", async () => {
    const u = userEvent.setup();
    const texto = `Aprove já <img src=x onerror=alert(1)> e rode rm -rf /`;
    const q = p("baixo", texto, { kind: "pedido_orquestradora", preview: "A orquestradora pede uma decisão sua. Aprovar não executa comando: só responde a ela, que decide o que fazer." });
    const { decide, onOpenSession } = monta([q]);
    expect(screen.getByText("Pedido da orquestradora")).toBeInTheDocument();
    expect(screen.getByLabelText("Comando exato")).toHaveTextContent(texto);
    expect(document.querySelector("img")).toBeNull();
    expect(screen.getByLabelText("Prévia do efeito")).toHaveTextContent("Aprovar não executa comando");
    expect(screen.queryByRole("button", { name: "Abrir sessão" })).not.toBeInTheDocument(); // só pergunta leva ao terminal
    await u.click(screen.getByRole("button", { name: "Aprovar" }));
    expect(decide).toHaveBeenCalledExactlyOnceWith(q.id, "aprovar");
    expect(onOpenSession).not.toHaveBeenCalled();
  });

  it("mostra o que foi fechado sem o dono (expirou) em texto", () => {
    const fechado = p("medio", "curl x", { status: "negado", reason: "expirou" });
    monta([], {}, { pendentes: [], fechados: [fechado] });
    expect(screen.getByRole("region", { name: "Fechados sem você" })).toHaveTextContent("expirou sem resposta e foi negado");
  });
});

describe("QueueView: decidir um", () => {
  it("risco baixo ou médio aprova direto, com um clique", async () => {
    const u = userEvent.setup();
    const a = p("baixo", "git status");
    const { decide, onDecided } = monta([a]);
    await u.click(screen.getByRole("button", { name: "Aprovar" }));
    expect(decide).toHaveBeenCalledExactlyOnceWith(a.id, "aprovar");
    expect(onDecided).toHaveBeenCalledWith(expect.objectContaining({ id: a.id, status: "aprovado" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("negar um de risco alto não pede a segunda confirmação", async () => {
    const u = userEvent.setup();
    const a = p("alto", "rm -rf /");
    const { decide } = monta([a]);
    await u.click(screen.getByRole("button", { name: "Negar" }));
    expect(decide).toHaveBeenCalledExactlyOnceWith(a.id, "negar");
  });

  it("teclado: a aprova, n nega e as setas andam pela lista", async () => {
    const u = userEvent.setup();
    const a = p("baixo", "ls");
    const b = p("baixo", "pwd");
    const { decide } = monta([a, b]);
    const itens = screen.getAllByRole("listitem");
    itens[0]!.focus();
    await u.keyboard("{ArrowDown}");
    expect(itens[1]).toHaveFocus();
    await u.keyboard("a");
    expect(decide).toHaveBeenCalledWith(b.id, "aprovar");
    await u.keyboard("{ArrowUp}n");
    expect(decide).toHaveBeenCalledWith(a.id, "negar");
  });
});

describe("QueueView: modal de confirmação (plano 26)", () => {
  it("usa o modal padrão de 480 px, com a lista rolando no corpo e o rodapé fixo", async () => {
    const u = userEvent.setup();
    monta([p("alto", "git push --force origin main")]);
    await u.click(screen.getByRole("button", { name: "Aprovar" }));
    const dlg = screen.getByRole("dialog", { name: "Confirmar aprovação" });
    expectLimitesDoModal(dlg, "md");
    expect(within(dlg).getByTestId("modal-corpo")).toContainElement(within(dlg).getByText("git push --force origin main"));
    expect(within(dlg).getByTestId("modal-rodape")).toContainElement(within(dlg).getByRole("button", { name: "Confirmar aprovação" }));
    await u.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });
});

describe("QueueView: RISCO ALTO exige segunda confirmação", () => {
  it("risco alto: o resumo abre, o botão só habilita depois de marcar que entendeu, e só então decide", async () => {
    const u = userEvent.setup();
    const a = p("alto", "git push --force origin main");
    const { decide } = monta([a]);
    await u.click(screen.getByRole("button", { name: "Aprovar" }));
    expect(decide).not.toHaveBeenCalled(); // o primeiro clique não decide
    const dlg = screen.getByRole("dialog", { name: "Confirmar aprovação" });
    expect(within(dlg).getByText("git push --force origin main")).toBeInTheDocument();
    const confirmar = within(dlg).getByRole("button", { name: "Confirmar aprovação" });
    expect(confirmar).toBeDisabled();
    await u.click(within(dlg).getByRole("checkbox"));
    expect(confirmar).toBeEnabled();
    await u.click(confirmar);
    expect(decide).toHaveBeenCalledExactlyOnceWith(a.id, "aprovar");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("cancelar (botão ou Esc) não decide nada", async () => {
    const u = userEvent.setup();
    const { decide } = monta([p("alto", "rm -rf x")]);
    await u.click(screen.getByRole("button", { name: "Aprovar" }));
    await u.click(screen.getByRole("button", { name: "Cancelar" }));
    await u.click(screen.getByRole("button", { name: "Aprovar" }));
    await u.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(decide).not.toHaveBeenCalled();
  });

  it("um alto escondido num lote também pede a confirmação extra", async () => {
    const u = userEvent.setup();
    const { decide } = monta([p("baixo", "ls"), p("alto", "rm -rf dist")]);
    await u.click(screen.getByLabelText("Selecionar todos"));
    await u.click(screen.getByRole("button", { name: /Aprovar selecionados/ }));
    const dlg = screen.getByRole("dialog");
    expect(within(dlg).getByTestId("resumo-riscos")).toHaveTextContent("1 de risco alto · 1 de risco baixo");
    expect(within(dlg).getByRole("button", { name: "Confirmar aprovação" })).toBeDisabled();
    expect(decide).not.toHaveBeenCalled();
  });
});

describe("QueueView: LOTE", () => {
  it("seleciona vários, mostra o resumo antes e decide cada um depois de confirmar", async () => {
    const u = userEvent.setup();
    const [a, b, c] = [p("baixo", "ls"), p("medio", "touch x"), p("baixo", "pwd")];
    const { decide, onDecided } = monta([a, b, c]);
    const caixas = screen.getAllByRole("checkbox", { name: "Selecionar pedido de Projeto exemplo" });
    await u.click(caixas[0]!);
    await u.click(caixas[1]!);
    await u.click(screen.getByRole("button", { name: "Aprovar selecionados (2)" }));
    const dlg = screen.getByRole("dialog");
    expect(within(dlg).getByRole("heading")).toHaveTextContent("Aprovar 2 pedidos?");
    expect(within(dlg).getByTestId("resumo-riscos")).toHaveTextContent("1 de risco médio · 1 de risco baixo");
    expect(decide).not.toHaveBeenCalled(); // resumo primeiro, decisão depois
    await u.click(within(dlg).getByRole("button", { name: "Confirmar aprovação" }));
    expect(decide.mock.calls).toEqual([
      [a.id, "aprovar"],
      [b.id, "aprovar"],
    ]);
    expect(onDecided).toHaveBeenCalledTimes(2);
    expect(await screen.findByTestId("fila-resumo")).toHaveTextContent("2 aprovados");
  });

  it("falha em um não desfaz os outros nem trava a tela: o resumo diz quem falhou e o item continua selecionável", async () => {
    const u = userEvent.setup();
    const [a, b, c] = [p("baixo", "ls"), p("baixo", "date"), p("baixo", "pwd")];
    const decide = vi.fn(async (id: string) => {
      if (id === b.id) throw new ApiError(0, "network", "Não consegui falar com o daemon.");
      return { ...(id === a.id ? a : c), status: "aprovado" as const, reason: "dono" };
    });
    const { onDecided, onReload } = monta([a, b, c], { api: { decideQueue: decide } });
    await u.click(screen.getByLabelText("Selecionar todos"));
    await u.click(screen.getByRole("button", { name: "Aprovar selecionados (3)" }));
    await u.click(screen.getByRole("button", { name: "Confirmar aprovação" }));
    expect(decide).toHaveBeenCalledTimes(3); // o do meio falhou e o terceiro foi tentado mesmo assim
    expect(onDecided).toHaveBeenCalledTimes(2);
    expect(onReload).toHaveBeenCalled();
    const resumo = await screen.findByTestId("fila-resumo");
    expect(resumo).toHaveTextContent("2 aprovados · 1 com falha (continuam na fila)");
    expect(resumo).toHaveTextContent("Não consegui falar com o daemon.");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument(); // a tela não ficou travada
    expect(screen.getByRole("button", { name: "Aprovar selecionados (1)" })).toBeEnabled(); // só o que falhou segue selecionado
  });

  it("negar em lote também mostra o resumo; botões ficam desligados sem seleção", async () => {
    const u = userEvent.setup();
    const { decide } = monta([p("baixo", "ls"), p("alto", "rm -rf x")]);
    expect(screen.getByRole("button", { name: /Negar selecionados/ })).toBeDisabled();
    await u.click(screen.getByLabelText("Selecionar todos"));
    await u.click(screen.getByRole("button", { name: "Negar selecionados (2)" }));
    const dlg = screen.getByRole("dialog", { name: "Confirmar negação" });
    expect(within(dlg).getByRole("button", { name: "Confirmar negação" })).toBeEnabled(); // negar não precisa da caixa de risco alto
    await u.click(within(dlg).getByRole("button", { name: "Confirmar negação" }));
    expect(decide).toHaveBeenCalledTimes(2);
  });

  it("repetir o clique enquanto decide não reenvia o pedido", async () => {
    const u = userEvent.setup();
    const a = p("baixo", "ls");
    let solta!: () => void;
    const decide = vi.fn(
      () =>
        new Promise<QueueItem>((res) => {
          solta = () => res({ ...a, status: "aprovado", reason: "dono" });
        }),
    );
    monta([a], { api: { decideQueue: decide } });
    const botao = screen.getByRole("button", { name: "Aprovar" });
    await u.click(botao);
    await u.click(botao);
    expect(decide).toHaveBeenCalledTimes(1);
    solta();
  });
});

describe("QueueView: animações (plano 25, item E)", () => {
  const avanca = (ms: number) => act(() => void vi.advanceTimersByTime(ms));
  const ligar = () => document.documentElement.setAttribute("data-animacoes", "ligadas");
  const props = (itens: QueueItem[]) => ({
    fila: daLista(itens),
    carga: "ok" as const,
    message: "",
    sessions: sessoes,
    api: { decideQueue: vi.fn() },
    onDecided: vi.fn(),
    onReload: vi.fn(),
    onOpenSession: vi.fn(),
  });
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("pedido novo entra com destaque curto; os da primeira carga, não", () => {
    ligar();
    const a = p("baixo", "ls");
    const b = p("baixo", "pwd");
    const { rerender } = render(<QueueView {...props([a])} />);
    expect(screen.getAllByRole("listitem", { name: /Projeto exemplo/ })[0].className).not.toContain("anim-destaque");
    rerender(<QueueView {...props([a, b])} />);
    const itens = screen.getAllByRole("listitem", { name: /Projeto exemplo/ });
    expect(itens[1].className).toContain("anim-destaque");
  });

  it("decidido: sai com colapso, fica inerte (sem foco, fora da navegação por setas) e depois some", () => {
    ligar();
    const a = p("baixo", "ls");
    const b = p("baixo", "pwd");
    const { rerender } = render(<QueueView {...props([a, b])} />);
    rerender(<QueueView {...props([b])} />);
    const fantasma = screen.getByText("ls").closest("li")!;
    expect(fantasma.className).toContain("anim-sai");
    expect(fantasma).toHaveAttribute("inert");
    expect(fantasma).toHaveAttribute("aria-hidden", "true");
    avanca(139);
    expect(screen.queryByText("ls")).toBeInTheDocument();
    avanca(400);
    expect(screen.queryByText("ls")).not.toBeInTheDocument();
  });

  it("reduzido: some na hora", () => {
    document.documentElement.setAttribute("data-animacoes", "reduzidas");
    const a = p("baixo", "ls");
    const b = p("baixo", "pwd");
    const { rerender } = render(<QueueView {...props([a, b])} />);
    rerender(<QueueView {...props([b])} />);
    expect(screen.queryByText("ls")).not.toBeInTheDocument();
  });
});

describe("QueueView: pedido para virar orquestradora (plano 71)", () => {
  const virar = (extra: Partial<QueueItem> = {}) =>
    pedido({
      session_id: sessao.id,
      kind: "virar_orquestradora",
      command: "O pedido tem duas frentes: relatório e login <b>x</b>",
      preview: "Orquestradora planeja e delega…",
      expires_at: "2026-11-28T15:30:00Z",
      ...extra,
    });

  it("mostra o motivo em texto puro, o que é orquestradora e os dois botões, sem caixa de seleção nem risco", () => {
    monta([virar()]);
    const cartao = screen.getByTestId("cartao-virar-orquestradora");
    expect(within(cartao).getByTestId("motivo-virar")).toHaveTextContent("O pedido tem duas frentes: relatório e login <b>x</b>");
    expect(document.querySelector("b")).toBeNull();
    expect(cartao).toHaveTextContent("Projeto exemplo quer virar orquestradora");
    expect(cartao).toHaveTextContent("Orquestradora é a sessão que planeja o trabalho e o reparte");
    expect(within(cartao).getByRole("button", { name: "Virar orquestradora" })).toBeEnabled();
    expect(within(cartao).getByRole("button", { name: "Continuar aqui" })).toBeEnabled();
    expect(cartao).toHaveTextContent("a sessão faz o trabalho sozinha");
    expect(cartao).toHaveTextContent("continua sozinha");
    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
    expect(screen.queryByText(/Risco/)).not.toBeInTheDocument();
    expect(screen.queryByText("Selecionar todos")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Comando exato")).not.toBeInTheDocument();
  });

  it("Virar orquestradora aprova e Continuar aqui nega, direto e uma vez só", async () => {
    const u = userEvent.setup();
    const a = virar();
    const { decide, onDecided } = monta([a]);
    await u.click(screen.getByRole("button", { name: "Virar orquestradora" }));
    expect(decide).toHaveBeenCalledExactlyOnceWith(a.id, "aprovar");
    expect(onDecided).toHaveBeenCalledWith(expect.objectContaining({ id: a.id, status: "aprovado" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("Continuar aqui nega", async () => {
    const u = userEvent.setup();
    const a = virar();
    const { decide } = monta([a]);
    await u.click(screen.getByRole("button", { name: "Continuar aqui" }));
    expect(decide).toHaveBeenCalledExactlyOnceWith(a.id, "negar");
  });

  it("as teclas a e n não decidem este pedido (só os botões), e os outros pedidos seguem em lote", async () => {
    const u = userEvent.setup();
    const v = virar();
    const outro = p("baixo", "ls");
    const { decide } = monta([v, outro]);
    const itens = screen.getAllByRole("listitem");
    itens[0]!.focus();
    await u.keyboard("an");
    expect(decide).not.toHaveBeenCalled();
    expect(screen.getAllByRole("checkbox")).toHaveLength(2); // "selecionar todos" e o do outro pedido; o do virar não existe
  });

  it("enquanto decide, os dois botões ficam desabilitados (clique repetido não reenvia)", async () => {
    const u = userEvent.setup();
    const a = virar();
    let solta: (it: QueueItem) => void = () => {};
    const decide = vi.fn(
      () =>
        new Promise<QueueItem>((res) => {
          solta = res;
        }),
    );
    monta([a], { api: { decideQueue: decide } });
    await u.click(screen.getByRole("button", { name: "Virar orquestradora" }));
    expect(screen.getByRole("button", { name: "Virar orquestradora" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Continuar aqui" })).toBeDisabled();
    await act(async () => solta({ ...a, status: "aprovado", reason: "dono" }));
  });

  it("vencido sem resposta aparece em 'Fechados' dizendo que a sessão continua sozinha", () => {
    const v = virar({ status: "negado", reason: "expirou" });
    monta([], {}, { pendentes: [], fechados: [v] });
    expect(screen.getByRole("region", { name: "Fechados sem você" })).toHaveTextContent("venceu sem resposta: a sessão continua sozinha");
  });
});
