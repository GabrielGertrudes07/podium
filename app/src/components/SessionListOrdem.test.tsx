import { beforeEach, describe, expect, it, vi } from "vitest";
import { createEvent, fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { sess } from "@/test/fixtures";
import { indexSessions } from "@/lib/sessions";
import { CHAVE_ORDEM } from "@/lib/ordem";
import { SessionList } from "./SessionList";

// Padrão (updated_at desc): C, B, A (lista única, plano 70).
const A = sess({ title: "Alfa", area: "trabalho", account: "trabalho", updated_at: "2026-11-28T10:00:01Z" });
const B = sess({ title: "Beta", area: "trabalho", account: "principal", updated_at: "2026-11-28T10:00:02Z" });
const C = sess({ title: "Gama", area: "trabalho", account: "trabalho", updated_at: "2026-11-28T10:00:03Z" });
const map = indexSessions([A, B, C]);

const titulos = (regiao: string) =>
  within(screen.getByRole("region", { name: regiao }))
    .getAllByRole("button")
    .map((b) => b.querySelector(".truncate")?.textContent);
const cartao = (t: string) => screen.getByText(t).closest("button")!;
const salvo = () => JSON.parse(localStorage.getItem(CHAVE_ORDEM) ?? "null");

/** O jsdom não tem DragEvent: o clientY precisa ser posto no evento à mão. */
function disparar(el: HTMLElement, tipo: "dragOver" | "drop", dt: object, y: number) {
  const ev = createEvent[tipo](el, { dataTransfer: dt });
  Object.defineProperty(ev, "clientY", { value: y });
  fireEvent(el, ev);
}

/** jsdom não faz layout: o cartão ocupa y 0..100, então clientY 25 é a metade de cima e 75 a de baixo. */
function arrastar(origem: HTMLElement, destino: HTMLElement, y: number) {
  const dt = { effectAllowed: "", dropEffect: "", setData: vi.fn(), types: ["application/x-podium-sessao"] };
  destino.getBoundingClientRect = () => ({ top: 0, height: 100, bottom: 100, left: 0, right: 100, width: 100, x: 0, y: 0, toJSON() {} });
  fireEvent.dragStart(origem, { dataTransfer: dt });
  disparar(destino, "dragOver", dt, y);
  return {
    soltar: () => disparar(destino, "drop", dt, y),
    fim: () => fireEvent.dragEnd(origem, { dataTransfer: dt }),
  };
}

describe("SessionList: ordem manual (plano 17)", () => {
  beforeEach(() => localStorage.clear());

  it("sem nunca arrastar, vale a ordem padrão e não há 'Restaurar ordem'", () => {
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    expect(titulos("Sessões")).toEqual(["Gama", "Beta", "Alfa"]);
    expect(screen.queryByRole("button", { name: "Restaurar ordem" })).not.toBeInTheDocument();
    expect(cartao("Alfa")).toHaveAttribute("draggable", "true");
  });

  it("arrastar muda a posição, mostra a linha de inserção, grava e 'Restaurar ordem' volta ao padrão", async () => {
    const u = userEvent.setup();
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    const gesto = arrastar(cartao("Alfa"), cartao("Gama"), 25); // Alfa antes de Gama
    expect(cartao("Alfa").className).toMatch(/opacity-50/); // arrastado fica semitransparente
    expect(screen.getByTestId("linha-insercao")).toBeInTheDocument();
    gesto.soltar();
    expect(titulos("Sessões")).toEqual(["Alfa", "Gama", "Beta"]);
    expect(screen.queryByTestId("linha-insercao")).not.toBeInTheDocument();
    expect(salvo()).toEqual([A.id, C.id, B.id]);

    await u.click(screen.getByRole("button", { name: "Restaurar ordem" }));
    expect(titulos("Sessões")).toEqual(["Gama", "Beta", "Alfa"]);
    expect(localStorage.getItem(CHAVE_ORDEM)).toBeNull();
    expect(screen.queryByRole("button", { name: "Restaurar ordem" })).not.toBeInTheDocument();
  });

  it("reabrir o app mantém a ordem", () => {
    const { unmount } = render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    arrastar(cartao("Gama"), cartao("Alfa"), 75).soltar(); // Gama para o fim
    unmount();
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    expect(titulos("Sessões")).toEqual(["Beta", "Alfa", "Gama"]);
  });

  it("soltar no mesmo lugar não grava nada", () => {
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    arrastar(cartao("Gama"), cartao("Beta"), 25).soltar(); // Gama já está antes de Beta
    expect(localStorage.getItem(CHAVE_ORDEM)).toBeNull();
  });

  it("Esc / soltar fora (dragend sem drop) cancela: nada muda e a linha some", () => {
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    const gesto = arrastar(cartao("Alfa"), cartao("Gama"), 25);
    expect(screen.getByTestId("linha-insercao")).toBeInTheDocument();
    gesto.fim();
    expect(titulos("Sessões")).toEqual(["Gama", "Beta", "Alfa"]);
    expect(screen.queryByTestId("linha-insercao")).not.toBeInTheDocument();
    expect(cartao("Alfa").className).not.toMatch(/opacity-50/);
    expect(localStorage.getItem(CHAVE_ORDEM)).toBeNull();
  });

  it("o clique continua abrindo a sessão", async () => {
    const onSelect = vi.fn();
    render(<SessionList map={map} selectedId={null} onSelect={onSelect} />);
    await userEvent.setup().click(screen.getByText("Beta"));
    expect(onSelect).toHaveBeenCalledWith(B.id);
  });

  it("sessão nova aparece no topo do grupo; sessão encerrada some e o resto mantém a ordem salva", () => {
    localStorage.setItem(CHAVE_ORDEM, JSON.stringify([A.id, B.id, C.id]));
    const nova = sess({ title: "Recém-chegada", area: "trabalho", updated_at: "2026-11-28T10:00:00Z" });
    const { rerender } = render(<SessionList map={indexSessions([A, B, C, nova])} selectedId={null} onSelect={() => {}} />);
    expect(titulos("Sessões")).toEqual(["Recém-chegada", "Alfa", "Beta", "Gama"]);
    rerender(<SessionList map={indexSessions([A, { ...B, status: "encerrada" }, C, nova])} selectedId={null} onSelect={() => {}} />);
    expect(titulos("Sessões")).toEqual(["Recém-chegada", "Alfa", "Gama"]);
  });

  it("id desconhecido guardado é ignorado", () => {
    localStorage.setItem(CHAVE_ORDEM, JSON.stringify(["id-que-nao-existe", C.id, A.id]));
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    expect(titulos("Sessões")).toEqual(["Beta", "Gama", "Alfa"]); // Beta (sem posição) no topo
  });

  it("com filtro de conta ativo respeita a ordem dos visíveis e não perde a dos ocultos", async () => {
    const u = userEvent.setup();
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    await u.selectOptions(screen.getByRole("combobox", { name: "Filtrar por conta" }), "trabalho"); // oculta Beta
    expect(titulos("Sessões")).toEqual(["Gama", "Alfa"]);
    arrastar(cartao("Alfa"), cartao("Gama"), 25).soltar();
    expect(titulos("Sessões")).toEqual(["Alfa", "Gama"]);
    expect(salvo().filter((id: string) => [A.id, B.id, C.id].includes(id))).toEqual([A.id, B.id, C.id]); // Beta manteve o lugar do meio
    await u.selectOptions(screen.getByRole("combobox", { name: "Filtrar por conta" }), "");
    expect(titulos("Sessões")).toEqual(["Alfa", "Beta", "Gama"]);
  });

  it("teclado: Alt+↓ / Alt+↑ movem uma posição, anunciam e mantêm o foco no cartão", async () => {
    const u = userEvent.setup();
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    cartao("Gama").focus();
    await u.keyboard("{Alt>}{ArrowDown}{/Alt}");
    expect(titulos("Sessões")).toEqual(["Beta", "Gama", "Alfa"]);
    expect(screen.getByTestId("anuncio-ordem")).toHaveTextContent("Posição 2 de 3");
    expect(cartao("Gama")).toHaveFocus();
    await u.keyboard("{Alt>}{ArrowUp}{/Alt}{Alt>}{ArrowUp}{/Alt}");
    expect(titulos("Sessões")).toEqual(["Gama", "Beta", "Alfa"]);
    expect(screen.getByTestId("anuncio-ordem")).toHaveTextContent("Já é a primeira da lista");
    expect(salvo()).toEqual([C.id, B.id, A.id]);
  });

  it("seta sem Alt não reordena", async () => {
    const u = userEvent.setup();
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    cartao("Gama").focus();
    await u.keyboard("{ArrowDown}");
    expect(titulos("Sessões")).toEqual(["Gama", "Beta", "Alfa"]);
    expect(localStorage.getItem(CHAVE_ORDEM)).toBeNull();
  });

  it("orquestradora ativa mantém o selo e o ícone ao ser reordenada, e Enter ainda foca o terminal", async () => {
    const orq = sess({ title: "Orquestra", area: "trabalho", orchestrator: true, status: "parada", children_active: 2, updated_at: "2026-11-28T10:00:09Z" });
    const m = indexSessions([A, orq]);
    const onFocarTerminal = vi.fn();
    render(<SessionList map={m} selectedId={null} onSelect={() => {}} onFocarTerminal={onFocarTerminal} />);
    expect(titulos("Sessões")).toEqual(["Orquestra", "Alfa"]);
    arrastar(cartao("Orquestra"), cartao("Alfa"), 75).soltar();
    expect(titulos("Sessões")).toEqual(["Alfa", "Orquestra"]);
    expect(within(cartao("Orquestra")).getByText("ativa · 2 rodando")).toBeInTheDocument();
    cartao("Orquestra").focus();
    await userEvent.setup().keyboard("{Enter}");
    expect(onFocarTerminal).toHaveBeenCalledWith(orq.id);
  });
});
