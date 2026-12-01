import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { sess } from "@/test/fixtures";
import { indexSessions } from "@/lib/sessions";
import { SessionList } from "./SessionList";
import { SessionMenu } from "./SessionMenu";

const normal = sess({ title: "Sessão normal", area: "pessoal", status: "parada" });
const orq = sess({ title: "Orquestradora X", orchestrator: true, status: "parada" });
const map = indexSessions([normal, orq]);

function abrir() {
  const acoes = { onRename: vi.fn(), onEnd: vi.fn(), onCopyId: vi.fn(), onSetOrchestrator: vi.fn() };
  render(<SessionList map={map} selectedId={null} onSelect={() => {}} {...acoes} />);
  return acoes;
}
const cartao = (t: string) => screen.getByText(t).closest("[data-session-id]") as HTMLElement;
const maisDe = (t: string) => within(cartao(t).parentElement!).getByRole("button", { name: `Ações de ${t}` });

describe("menu de ações da sessão (plano 19, item B)", () => {
  it("cada cartão tem um botão ⋯ que abre o menu com Renomear, orquestradora, Copiar id e, por último, Encerrar", async () => {
    abrir();
    await userEvent.click(maisDe("Sessão normal"));
    const menu = screen.getByRole("menu", { name: "Ações de Sessão normal" });
    const nomes = within(menu).getAllByRole("menuitem").map((i) => i.textContent);
    expect(nomes).toEqual(["Renomear", "Tornar orquestradora", "Copiar id", "Encerrar"]);
    expect(screen.getByRole("menuitem", { name: "Renomear" })).toHaveFocus();
  });

  it("o ⋯ tem alvo de 44 px no celular e nome acessível; o clique nele não seleciona a sessão", async () => {
    const onSelect = vi.fn();
    render(<SessionList map={map} selectedId={null} onSelect={onSelect} onRename={() => {}} onEnd={() => {}} />);
    const mais = maisDe("Sessão normal");
    expect(mais.className).toMatch(/\bh-11\b/);
    expect(mais.className).toMatch(/\bw-11\b/);
    await userEvent.click(mais);
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("setas, Home e End andam pelos itens; Esc fecha e o foco volta ao ⋯", async () => {
    const u = userEvent.setup();
    abrir();
    await u.click(maisDe("Sessão normal"));
    await u.keyboard("{ArrowDown}");
    expect(screen.getByRole("menuitem", { name: "Tornar orquestradora" })).toHaveFocus();
    await u.keyboard("{End}");
    expect(screen.getByRole("menuitem", { name: "Encerrar" })).toHaveFocus();
    await u.keyboard("{ArrowDown}"); // dá a volta
    expect(screen.getByRole("menuitem", { name: "Renomear" })).toHaveFocus();
    await u.keyboard("{ArrowUp}");
    expect(screen.getByRole("menuitem", { name: "Encerrar" })).toHaveFocus();
    await u.keyboard("{Home}");
    expect(screen.getByRole("menuitem", { name: "Renomear" })).toHaveFocus();
    await u.keyboard("{Escape}");
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(maisDe("Sessão normal")).toHaveFocus();
  });

  it("o botão direito no cartão abre o mesmo menu completo", () => {
    abrir();
    fireEvent.contextMenu(cartao("Sessão normal"), { clientX: 30, clientY: 30 });
    expect(screen.getAllByRole("menuitem").map((i) => i.textContent)).toEqual(["Renomear", "Tornar orquestradora", "Copiar id", "Encerrar"]);
  });

  it("Renomear pelo menu abre o campo no título; Enter chama onRename com a sessão e o texto novo", async () => {
    const { onRename } = abrir();
    await userEvent.click(maisDe("Sessão normal"));
    await userEvent.click(screen.getByRole("menuitem", { name: "Renomear" }));
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    const campo = screen.getByRole("textbox", { name: "Novo título" });
    expect(campo).toHaveFocus();
    await userEvent.keyboard("Nome novo{Enter}");
    expect(onRename).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: normal.id }), "Nome novo");
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  });

  it("duplo clique no título do cartão renomeia; Esc cancela sem chamar", async () => {
    const { onRename } = abrir();
    await userEvent.dblClick(screen.getByText("Sessão normal"));
    await userEvent.keyboard("xyz{Escape}");
    expect(onRename).not.toHaveBeenCalled();
    await userEvent.dblClick(screen.getByText("Sessão normal"));
    await userEvent.keyboard("{Control>}a{/Control}Outro{Enter}");
    expect(onRename).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: normal.id }), "Outro");
  });

  it("Encerrar e Copiar id chamam as ações com a sessão certa e fecham o menu", async () => {
    const { onEnd, onCopyId } = abrir();
    await userEvent.click(maisDe("Orquestradora X"));
    await userEvent.click(screen.getByRole("menuitem", { name: "Encerrar" }));
    expect(onEnd).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: orq.id }));
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    await userEvent.click(maisDe("Orquestradora X"));
    await userEvent.click(screen.getByRole("menuitem", { name: "Copiar id" }));
    expect(onCopyId).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: orq.id }));
  });

  it("'Retomar' só aparece para sessão encerrada, e some 'Encerrar' e 'orquestradora' nela", async () => {
    const encerrada = sess({ title: "Antiga", status: "encerrada", ended_at: "2026-11-28T12:00:00Z" });
    const onResume = vi.fn();
    const props = { x: 0, y: 0, onChoose: () => {}, onClose: () => {}, onResume, onEnd: () => {}, onRename: () => {}, onCopyId: () => {} };
    const { rerender } = render(<SessionMenu session={encerrada} {...props} />);
    expect(screen.getAllByRole("menuitem").map((i) => i.textContent)).toEqual(["Renomear", "Retomar", "Copiar id"]);
    await userEvent.click(screen.getByRole("menuitem", { name: "Retomar" }));
    expect(onResume).toHaveBeenCalledExactlyOnceWith();
    rerender(<SessionMenu session={normal} {...props} />);
    expect(screen.queryByRole("menuitem", { name: "Retomar" })).not.toBeInTheDocument();
  });
});
