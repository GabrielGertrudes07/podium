// Plano 88 (I): a conta em uso aparece em cada item de executora, de orquestradora e no cabeçalho; sem conta: "conta padrão".
import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import { indexSessions } from "@/lib/sessions";
import { sess } from "@/test/fixtures";
import { CabecalhoSessao } from "./CabecalhoSessao";
import { ContaDaSessao } from "./ContaDaSessao";
import { ExecutorList } from "./ExecutorList";
import { SessionList } from "./SessionList";

const perfis = (porConta: Record<string, { nome: string; cor: number }>) =>
  localStorage.setItem("podium.perfis.v1", JSON.stringify({ ativo: "", porConta: Object.fromEntries(Object.entries(porConta).map(([k, v]) => [k, { ...v, foto: "", bio: "" }])) }));
afterEach(() => localStorage.clear());

describe("ContaDaSessao", () => {
  it("com perfil: avatar com iniciais e o apelido; sem perfil: o id da conta", () => {
    perfis({ trabalho: { nome: "João Silva", cor: 1 } });
    const { rerender } = render(<ContaDaSessao account="trabalho" />);
    const c = screen.getByTestId("conta-sessao");
    expect(c).toHaveTextContent("JS");
    expect(c).toHaveTextContent("João Silva");
    rerender(<ContaDaSessao account="maria-pessoal" />);
    expect(screen.getByTestId("conta-sessao")).toHaveTextContent("maria-pessoal");
  });

  it("sem conta registrada: 'conta padrão' (sem avatar)", () => {
    render(<ContaDaSessao account="" />);
    const c = screen.getByTestId("conta-sessao");
    expect(c).toHaveTextContent("conta padrão");
    expect(c.getAttribute("data-conta")).toBe("padrao");
  });
});

describe("conta nas listas e no cabeçalho", () => {
  it("item de executora mostra a conta (apelido) e, sem conta, 'conta padrão'", () => {
    perfis({ trabalho: { nome: "João Silva", cor: 1 } });
    const mae = sess({ orchestrator: true });
    const a = sess({ parent_id: mae.id, title: "Com conta", account: "trabalho" });
    const b = sess({ parent_id: mae.id, title: "Sem conta", account: "" });
    render(<ExecutorList parent={mae} executors={[a, b]} selectedId={null} onSelect={() => {}} agora={new Date("2026-11-28T12:30:00Z")} />);
    expect(within(screen.getByRole("button", { name: /Com conta/ })).getByTestId("conta-executora")).toHaveTextContent("João Silva");
    expect(within(screen.getByRole("button", { name: /Sem conta/ })).getByTestId("conta-executora")).toHaveTextContent("conta padrão");
  });

  it("item de orquestradora na lista: avatar da conta; sem conta, 'conta padrão'", () => {
    perfis({ trabalho: { nome: "João Silva", cor: 1 } });
    const com = sess({ orchestrator: true, title: "Orq com conta", account: "trabalho" });
    const sem = sess({ orchestrator: true, title: "Orq sem conta", account: "" });
    render(<SessionList map={indexSessions([com, sem])} selectedId={null} onSelect={vi.fn()} />);
    expect(screen.getByTestId("avatar-cartao")).toHaveAttribute("title", "João Silva");
    expect(screen.getByTestId("conta-cartao")).toHaveTextContent("conta padrão");
  });

  it("cabeçalho da sessão aberta não mostra a conta (pedido do dono 30/11; ela fica no tooltip)", () => {
    perfis({ trabalho: { nome: "João Silva", cor: 1 } });
    const s = sess({ account: "trabalho" });
    render(
      <CabecalhoSessao session={s} abas={["terminal", "custo"]} abaAtual="terminal" onAba={vi.fn()} editando={false} onEditar={vi.fn()} onSalvar={vi.fn()} onCancelar={vi.fn()} acoes={null} />,
    );
    expect(screen.queryByTestId("cabecalho-conta")).toBeNull();
  });
});
