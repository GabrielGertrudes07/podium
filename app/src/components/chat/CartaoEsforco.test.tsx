import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import type { Esforco } from "@contrato/types";
import { esforco, plano } from "@/test/esforcoFixtures";
import { EsforcosNoChat } from "./CartaoEsforco";

const cfg = { baseUrl: "http://127.0.0.1:1", token: "t" } as never;
const aguardando = (p: Partial<Esforco> = {}) =>
  esforco({ state: "aguardando_aprovacao", pending: "plano", proposal: { version: 1, kind: "plano", plans: [plano(1)], total_usd: 5 }, ...p });

describe("esforço no chat da orquestradora (59B + 67C)", () => {
  it("plano para aprovar aparece como cartão da conversa, com o cartão de aprovação do 59B", () => {
    render(<EsforcosNoChat cfg={cfg} esforcos={[aguardando({ title: "Migrar o checkout" })]} onAtualizado={vi.fn()} onReload={vi.fn()} />);
    expect(screen.getByTestId("esforco-pendente")).toBeTruthy();
    expect(screen.getByText("Migrar o checkout")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Aprovar" })).toBeTruthy();
  });

  it("esforço já decidido vira uma linha, sem botões", () => {
    const e = esforco({ title: "Migrar o checkout", state: "executando", approvals: [{ version: 1, decision: "aprovar", by: "dono", at: "2026-11-29T12:00:00Z" }] });
    render(<EsforcosNoChat cfg={cfg} esforcos={[e]} onAtualizado={vi.fn()} onReload={vi.fn()} />);
    expect(screen.getByTestId("esforco-decidido").textContent).toContain("Plano aprovado por você");
    expect(screen.queryByRole("button", { name: "Aprovar" })).toBeNull();
  });

  it("sem esforço da orquestradora não renderiza nada", () => {
    const { container } = render(<EsforcosNoChat cfg={cfg} esforcos={[]} onAtualizado={vi.fn()} onReload={vi.fn()} />);
    expect(container.innerHTML).toBe("");
  });

  // Plano 15 (substitui o do plano 09): o bloco não tem rolagem nem teto próprios; vive dentro da rolagem única do chat.
  it("a região de esforços não tem rolagem própria (a rolagem é a do log de mensagens)", () => {
    render(<EsforcosNoChat cfg={cfg} esforcos={[aguardando()]} onAtualizado={vi.fn()} onReload={vi.fn()} />);
    expect(screen.getByTestId("esforcos-no-chat").className).not.toMatch(/overflow|max-h|overscroll/);
  });

  it("os botões de decisão do cartão pendente ficam num rodapé sticky", () => {
    render(<EsforcosNoChat cfg={cfg} esforcos={[aguardando()]} onAtualizado={vi.fn()} onReload={vi.fn()} />);
    const rodape = screen.getByRole("button", { name: "Aprovar" }).parentElement!;
    expect(rodape.className).toContain("sticky");
    expect(rodape.className).toContain("bottom-0");
    expect(rodape.contains(screen.getByRole("button", { name: "Recusar" }))).toBe(true);
  });

  it("só as 3 últimas linhas de esforços decididos aparecem (as demais ficam na aba Esforços)", () => {
    const decidido = (n: number) =>
      esforco({ id: `e${n}`, title: `Esforço ${n}`, state: "executando", approvals: [{ version: 1, decision: "aprovar", by: "dono", at: "2026-11-29T12:00:00Z" }] });
    render(<EsforcosNoChat cfg={cfg} esforcos={[1, 2, 3, 4, 5, 6].map(decidido)} onAtualizado={vi.fn()} onReload={vi.fn()} />);
    const linhas = screen.getAllByTestId("esforco-decidido").map((l) => l.textContent);
    expect(linhas).toHaveLength(3);
    expect(linhas.join("|")).toContain("Esforço 4");
    expect(linhas.join("|")).toContain("Esforço 6");
    expect(linhas.join("|")).not.toContain("Esforço 3");
  });
});
