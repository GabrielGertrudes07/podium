import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it } from "vitest";
import { useState } from "react";
import type { Entrada } from "@/lib/chat/estado";
import { BotaoPainel, ColunaPainel, usePainelAberto, useProgresso } from "./PainelProgresso";

function todo(id: number, ...t: [string, string][]): Entrada {
  return { tipo: "tool", key: `t${id}`, seq: id, ts: "", turn: 1, id: `i${id}`, name: "TodoWrite", input: { todos: t.map(([content, status]) => ({ content, status, activeForm: content })) }, status: "ok", output: "", truncated: false } as Entrada;
}

function Harness({ inicial, sessao = "s1" }: { inicial: Entrada[]; sessao?: string }) {
  const [es, setEs] = useState(inicial);
  const p = useProgresso(es);
  const [aberto, set] = usePainelAberto(sessao, true);
  const tem = p.tarefas.length > 0;
  return (
    <div>
      <button onClick={() => setEs([...es, todo(9, ["nova", "pending"])])}>novo</button>
      {tem && <BotaoPainel aberto={aberto} onAlternar={() => set(!aberto)} />}
      {tem && aberto && <ColunaPainel progresso={p} />}
    </div>
  );
}

describe("painel de progresso", () => {
  beforeEach(() => localStorage.clear());

  it("vazio: nem botão nem painel", () => {
    render(<Harness inicial={[]} />);
    expect(screen.queryByTestId("painel-progresso")).toBeNull();
    expect(screen.queryByTestId("painel-progresso-botao")).toBeNull();
  });

  it("plano 262: só conector usado (sem tarefas) não mostra 'Usados nesta sessão' e o painel não renderiza", () => {
    const conector = { tipo: "tool", key: "c1", seq: 1, ts: "", turn: 1, id: "c1", name: "mcp__podium__ler", input: {}, status: "ok", output: "", truncated: false } as Entrada;
    render(<Harness inicial={[conector]} />);
    expect(screen.queryByTestId("painel-progresso")).toBeNull();
    expect(screen.queryByText(/Usados nesta sessão/)).toBeNull();
  });

  it("com tarefas, o painel não traz a seção 'Usados nesta sessão'", () => {
    const conector = { tipo: "tool", key: "c1", seq: 2, ts: "", turn: 1, id: "c1", name: "mcp__podium__ler", input: {}, status: "ok", output: "", truncated: false } as Entrada;
    render(<Harness inicial={[todo(1, ["a", "pending"]), conector]} />);
    expect(screen.getByTestId("painel-progresso")).toBeInTheDocument();
    expect(screen.queryByText(/Usados nesta sessão/)).toBeNull();
  });

  it("atualiza com um novo TodoWrite", async () => {
    render(<Harness inicial={[todo(1, ["a", "completed"], ["b", "in_progress"])]} />);
    expect(screen.getAllByTestId("painel-tarefa")).toHaveLength(2);
    await userEvent.click(screen.getByText("novo"));
    expect(screen.getAllByTestId("painel-tarefa")).toHaveLength(1);
    expect(screen.getByText("nova")).toBeInTheDocument();
  });

  it("recolher fica lembrado por sessão", async () => {
    const { unmount } = render(<Harness inicial={[todo(1, ["a", "pending"])]} />);
    await userEvent.click(screen.getByTestId("painel-progresso-botao"));
    expect(screen.queryByTestId("painel-progresso")).toBeNull();
    unmount();
    render(<Harness inicial={[todo(1, ["a", "pending"])]} />);
    expect(screen.queryByTestId("painel-progresso")).toBeNull();
    unmount();
    render(<Harness inicial={[todo(1, ["a", "pending"])]} sessao="s2" />);
    expect(screen.getByTestId("painel-progresso")).toBeInTheDocument();
  });
});
