// Plano 75: revisão de UX para iniciantes. Cada teste pega um defeito nomeado na auditoria (75-auditoria.md).
import { afterEach, describe, expect, it } from "vitest";
import { render, screen, within } from "@testing-library/react";
import { sess } from "@/test/fixtures";
import { indexSessions } from "@/lib/sessions";
import { registrarModelos } from "@/lib/modelos";
import { ExecutorList } from "./ExecutorList";
import { HistoryView } from "./HistoryView";
import { SessionList } from "./SessionList";

afterEach(() => registrarModelos([]));

describe("plano 75: textos e estados vazios para quem está começando", () => {
  it("sem nenhuma sessão, a lista explica o que é uma sessão e aponta o botão Nova sessão", () => {
    render(<SessionList map={indexSessions([])} selectedId={null} onSelect={() => {}} onNova={() => {}} />);
    expect(screen.getByText("Nenhuma sessão aberta.")).toBeInTheDocument();
    expect(screen.getByTestId("lista-vazia-dica")).toHaveTextContent(/conversa com o agente.*«Nova sessão»/);
  });

  it("o filtro de conta diz 'Todas as contas' (antes dizia só 'Contas', que parecia um título sem opção)", () => {
    render(<SessionList map={indexSessions([sess({ account: "pessoal" })])} selectedId={null} onSelect={() => {}} />);
    const filtro = screen.getByRole("combobox", { name: "Filtrar por conta" });
    expect(within(filtro).getByRole("option", { name: "Todas as contas" })).toBeInTheDocument();
  });

  it("filtro por conta sem resultado não mostra a dica de primeira sessão (só o 'Limpar filtros')", () => {
    render(<SessionList map={indexSessions([sess({ account: "pessoal" })])} selectedId={null} onSelect={() => {}} />);
    expect(screen.queryByTestId("lista-vazia-dica")).not.toBeInTheDocument();
  });

  it("o card da executora mostra o nome do modelo (Sonnet 5.5), não o id técnico; fora do catálogo vale o id", () => {
    registrarModelos([{ id: "claude-sonnet-5-5", agent: "claude", label: "Sonnet 5.5", context_window: 1_000_000, has_price: true }]);
    const mae = sess({ orchestrator: true });
    const conhecida = sess({ parent_id: mae.id, title: "Frente A", model: "claude-sonnet-5-5" });
    const desconhecida = sess({ parent_id: mae.id, title: "Frente B", model: "modelo-que-nao-esta-no-catalogo" });
    render(<ExecutorList parent={mae} executors={[conhecida, desconhecida]} selectedId={null} onSelect={() => {}} />);
    const a = screen.getByRole("button", { name: /Frente A/ });
    expect(within(a).getByTestId("modelo-executora")).toHaveTextContent(/^Sonnet 5\.5/); // plano 84: o esforço vem junto ("Sonnet 5.5 · Médio")
    expect(within(a).queryByText("claude-sonnet-5-5")).not.toBeInTheDocument();
    expect(within(screen.getByRole("button", { name: /Frente B/ })).getByTestId("modelo-executora")).toHaveTextContent(/^modelo-que-nao-esta-no-catalogo/);
  });

  it("o histórico explica a diferença entre 'Reabrir completo' e 'Renovar' antes da lista", () => {
    const api = { getHistory: async () => ({ items: [], next_cursor: null }), search: async () => ({ items: [], next_cursor: null }) };
    render(<HistoryView api={api as never} onRenovar={() => {}} onReaberto={() => {}} />);
    expect(screen.getByTestId("historico-dica")).toHaveTextContent(/Reabrir completo.*mesma conversa.*Renovar.*sessão nova/);
  });
});
