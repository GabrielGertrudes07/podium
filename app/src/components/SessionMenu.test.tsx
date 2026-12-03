import { describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { sess } from "@/test/fixtures";
import { indexSessions } from "@/lib/sessions";
import { SessionList } from "./SessionList";
import { SessionMenu } from "./SessionMenu";

const normal = sess({ title: "Sessão normal", area: "pessoal", status: "parada" });
const orqSem = sess({ title: "Orq sem filhas", orchestrator: true, status: "parada" });
const orqCom = sess({ title: "Orq com filhas", orchestrator: true, status: "ativa" });
const f1 = sess({ title: "f1", parent_id: orqCom.id });
const f2 = sess({ title: "f2", parent_id: orqCom.id });
const encerrada = sess({ title: "f3", parent_id: orqSem.id, status: "encerrada" });
const map = indexSessions([normal, orqSem, orqCom, f1, f2, encerrada]);

function abrir(onSet = vi.fn()) {
  render(<SessionList map={map} selectedId={null} onSelect={() => {}} onSetOrchestrator={onSet} />);
  return onSet;
}
const botao = (titulo: string) => screen.getByText(titulo).closest("button")!;

describe("menu de contexto da sessão", () => {
  it("botão direito numa sessão normal oferece 'Tornar orquestradora' e dispara a ação", async () => {
    const onSet = abrir();
    fireEvent.contextMenu(botao("Sessão normal"), { clientX: 40, clientY: 40 });
    const item = screen.getByRole("menuitem", { name: "Tornar orquestradora" });
    expect(item).toHaveFocus(); // acessível por teclado: o foco vai direto ao item
    await userEvent.click(item);
    expect(onSet).toHaveBeenCalledWith(expect.objectContaining({ id: normal.id }), true);
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  });

  it("orquestradora sem executoras vivas oferece 'Voltar a normal' (executora encerrada não conta)", async () => {
    const onSet = abrir();
    fireEvent.contextMenu(botao("Orq sem filhas"));
    await userEvent.click(screen.getByRole("menuitem", { name: "Voltar a normal" }));
    expect(onSet).toHaveBeenCalledWith(expect.objectContaining({ id: orqSem.id }), false);
  });

  it("plano 71: com executoras vivas, 'Voltar a normal' fica desabilitado (aria-disabled), com o motivo visível e sem ação", async () => {
    const onSet = abrir();
    fireEvent.contextMenu(botao("Orq com filhas"));
    const item = screen.getByRole("menuitem", { name: /Voltar a normal/ });
    expect(item).toHaveAttribute("aria-disabled", "true");
    const motivo = screen.getByText("Encerre ou conclua as 2 executoras vivas antes de voltar a normal.");
    expect(motivo).toBeVisible();
    expect(item).toHaveAccessibleDescription(motivo.textContent!);
    await userEvent.click(item);
    await userEvent.keyboard("{Enter}");
    expect(onSet).not.toHaveBeenCalled();
    expect(screen.getByRole("menu")).toBeInTheDocument();
  });

  it("plano 71: com 1 executora viva o motivo fica no singular", () => {
    const so = sess({ title: "Orq uma filha", orchestrator: true, status: "parada" });
    const filha = sess({ title: "unica", parent_id: so.id });
    render(<SessionList map={indexSessions([so, filha])} selectedId={null} onSelect={() => {}} onSetOrchestrator={vi.fn()} />);
    fireEvent.contextMenu(botao("Orq uma filha"));
    expect(screen.getByText("Encerre ou conclua a 1 executora viva antes de voltar a normal.")).toBeVisible();
  });

  it("pelo teclado: Shift+F10 abre, Esc fecha e o foco volta à sessão", async () => {
    const u = userEvent.setup();
    abrir();
    botao("Sessão normal").focus();
    await u.keyboard("{Shift>}{F10}{/Shift}");
    expect(screen.getByRole("menuitem", { name: "Tornar orquestradora" })).toHaveFocus();
    await u.keyboard("{Escape}");
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(botao("Sessão normal")).toHaveFocus();
  });

  it("pelo teclado: tecla de menu e Enter ativam", async () => {
    const u = userEvent.setup();
    const onSet = abrir();
    botao("Sessão normal").focus();
    await u.keyboard("{ContextMenu}");
    await u.keyboard("{Enter}");
    expect(onSet).toHaveBeenCalledWith(expect.objectContaining({ id: normal.id }), true);
  });

  it("clicar fora fecha o menu sem agir", async () => {
    const onSet = abrir();
    fireEvent.contextMenu(botao("Sessão normal"));
    await userEvent.click(document.body);
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(onSet).not.toHaveBeenCalled();
  });

  it("sem a ação configurada (modo antigo) não abre menu e deixa o menu do navegador", () => {
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    expect(fireEvent.contextMenu(botao("Sessão normal"))).toBe(true); // não houve preventDefault
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  });
});

describe("menu compacto (plano 52, item 1)", () => {
  const completo = () =>
    render(
      <SessionList
        map={map}
        selectedId={null}
        onSelect={() => {}}
        onRename={() => {}}
        onEnd={() => {}}
        onSetOrchestrator={() => {}}
        onFork={() => {}}
        onAbrirEditor={() => {}}
        onMover={() => {}}
        onCopyId={() => {}}
      />,
    );

  it("tem ~240 px de largura, itens de 32 px com texto de 13 px e um ícone SVG à esquerda de cada item", () => {
    completo();
    fireEvent.contextMenu(botao("Sessão normal"), { clientX: 40, clientY: 40 });
    const menu = screen.getByRole("menu");
    expect(menu.className).toMatch(/\bw-\[240px\]/);
    expect(menu.className).toMatch(/text-\[13px\]/);
    const itens = screen.getAllByRole("menuitem");
    for (const it of itens) {
      expect(it.className).toMatch(/\bmin-h-8\b/);
      const icone = it.querySelector("svg[data-icone]");
      expect(icone).not.toBeNull();
      expect(icone).toHaveAttribute("aria-hidden", "true");
      expect(it.firstElementChild).toBe(icone); // à esquerda do texto
    }
  });

  it("agrupa por separadores (editar | conversa e fork | conta e editor | copiar | perigo) com Encerrar em vermelho por último", () => {
    completo();
    fireEvent.contextMenu(botao("Sessão normal"), { clientX: 40, clientY: 40 });
    const menu = screen.getByRole("menu");
    // lê a ordem real: itens e separadores, na sequência
    const seq = [...menu.querySelectorAll('[role="menuitem"], [role="separator"]')].map((n) => (n.getAttribute("role") === "separator" ? "|" : (n.querySelector("span")?.textContent ?? "")));
    expect(seq).toEqual([
      "Renomear",
      "|",
      "Tornar orquestradora",
      "Fork (duplicar a conversa)",
      "Fork em worktree",
      "|",
      "Abrir no editor",
      "Mover para outra conta…",
      "|",
      "Copiar id",
      "|",
      "Encerrar",
    ]);
    const encerrar = screen.getByRole("menuitem", { name: /^Encerrar/ });
    expect(encerrar.className).toMatch(/\btext-err\b/);
    expect(menu.querySelectorAll('[role="menuitem"]')).toHaveLength(8);
    expect([...menu.querySelectorAll('[role="menuitem"]')].at(-1)).toBe(encerrar);
  });

  it("o atalho aparece à direita num kbd discreto, escondido do leitor de tela", () => {
    completo();
    fireEvent.contextMenu(botao("Sessão normal"), { clientX: 40, clientY: 40 });
    const mover = screen.getByRole("menuitem", { name: "Mover para outra conta…" });
    const kbd = mover.querySelector("kbd")!;
    expect(kbd).toHaveTextContent("@");
    expect(kbd).toHaveAttribute("aria-hidden", "true");
    expect(mover.lastElementChild).toBe(kbd);
  });

  it("o item da orquestradora não tem borda grossa no foco", () => {
    completo();
    fireEvent.contextMenu(botao("Orq com filhas"));
    const item = screen.getByRole("menuitem", { name: /Voltar a normal/ });
    expect(item.className).toMatch(/focus-visible:bg-muted/);
    expect(item.className).not.toMatch(/focus-visible:ring-2/);
    expect(item.className).not.toMatch(/\bborder-2\b/);
  });
});


describe("SessionMenu: Detalhes (plano 65)", () => {
  it("mostra modelo, conta, pasta e branch (com 'sem commit' em texto) e copia a pasta", async () => {
    const onCopyPasta = vi.fn();
    const s = sess({ model: "claude-opus-5-5", account: "principal", folder: "/Users/x/podium", git: { branch: "podium/x", ahead: 0, behind: 0, dirty: 2, worktree: null, pr: null, degradado: null } });
    render(<SessionMenu session={s} x={10} y={10} onClose={() => {}} onCopyPasta={onCopyPasta} />);
    const d = screen.getByRole("region", { name: "Detalhes" });
    expect(d).toHaveTextContent("claude-opus-5-5");
    expect(d).toHaveTextContent("principal");
    expect(d).toHaveTextContent("/Users/x/podium");
    expect(d).toHaveTextContent("podium/x · 2 sem commit");
    await userEvent.click(screen.getByRole("menuitem", { name: /Copiar pasta/ }));
    expect(onCopyPasta).toHaveBeenCalled();
  });
});

describe("SessionMenu — nova sessão nesta pasta (plano 13)", () => {
  it("mostra o item só quando o pai sabe fazer e o aciona", async () => {
    const onNova = vi.fn();
    const { unmount } = render(<SessionMenu session={sess({ folder: "/home/g/x" })} x={0} y={0} onClose={() => {}} />);
    expect(screen.queryByRole("menuitem", { name: "Nova sessão nesta pasta" })).toBeNull();
    unmount();
    render(<SessionMenu session={sess({ folder: "/home/g/x" })} x={0} y={0} onNovaNestaPasta={onNova} onClose={() => {}} />);
    await userEvent.setup().click(screen.getByRole("menuitem", { name: "Nova sessão nesta pasta" }));
    expect(onNova).toHaveBeenCalledTimes(1);
  });
});

describe("SessionMenu — nova sessão com resumo (plano 281)", () => {
  it("aparece só com o callback, em sessão viva, e o aciona", async () => {
    const onNova = vi.fn();
    const { unmount } = render(<SessionMenu session={sess()} x={0} y={0} onClose={() => {}} />);
    expect(screen.queryByRole("menuitem", { name: "Nova sessão com resumo" })).toBeNull();
    unmount();
    render(<SessionMenu session={sess()} x={0} y={0} onNovaComResumo={onNova} onClose={() => {}} />);
    await userEvent.setup().click(screen.getByRole("menuitem", { name: "Nova sessão com resumo" }));
    expect(onNova).toHaveBeenCalledTimes(1);
  });
});

describe("título vazio (plano 13)", () => {
  it("o aria-label do menu usa Novo chat quando a sessão não tem título", () => {
    render(<SessionMenu session={sess({ title: "  " })} x={0} y={0} onClose={() => {}} />);
    expect(screen.getByRole("menu", { name: "Ações de Novo chat" })).toBeInTheDocument();
  });

  it("plano 268: 'Abrir terminal' e 'Meus pedidos' aparecem com as props e disparam a ação; sem as props não existem", async () => {
    const onTerm = vi.fn();
    const onPed = vi.fn();
    render(<SessionMenu session={orqSem} x={0} y={0} onClose={() => {}} onAbrirTerminal={onTerm} onPedidos={onPed} />);
    await userEvent.click(screen.getByRole("menuitem", { name: /Abrir terminal/ }));
    expect(onTerm).toHaveBeenCalledTimes(1);
    cleanup();
    render(<SessionMenu session={orqSem} x={0} y={0} onClose={() => {}} onAbrirTerminal={onTerm} onPedidos={onPed} />);
    await userEvent.click(screen.getByRole("menuitem", { name: /Meus pedidos/ }));
    expect(onPed).toHaveBeenCalledTimes(1);
    cleanup();
    render(<SessionMenu session={orqSem} x={0} y={0} onClose={() => {}} />);
    expect(screen.queryByRole("menuitem", { name: /Abrir terminal|Meus pedidos/ })).toBeNull();
  });
});

describe("plano 269: Ver diff no menu ⋯", () => {
  it("com onVerDiff o menu oferece 'Ver diff' e dispara a ação; sem ele, o item não existe", async () => {
    const onVerDiff = vi.fn();
    const s = sess({ folder: "/tmp/x", status: "parada" });
    const { unmount } = render(<SessionMenu session={s} x={10} y={10} onClose={() => {}} onVerDiff={onVerDiff} />);
    await userEvent.click(screen.getByRole("menuitem", { name: "Ver diff" }));
    expect(onVerDiff).toHaveBeenCalledTimes(1);
    unmount();
    render(<SessionMenu session={s} x={10} y={10} onClose={() => {}} onRename={() => {}} />);
    expect(screen.queryByRole("menuitem", { name: "Ver diff" })).not.toBeInTheDocument();
  });
});
