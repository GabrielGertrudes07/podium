import { describe, expect, it } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { FaixaSegundoPlano } from "./ChatView";

const t = (n: number) => Array.from({ length: n }, (_, i) => ({ description: `tarefa ${i + 1}` }));

describe("FaixaSegundoPlano", () => {
  it("1 tarefa: título sem contador, descrição em fonte normal com title, ajuda e spinner", () => {
    render(<FaixaSegundoPlano tarefas={[{ description: "suíte completa na main" }]} />);
    expect(screen.getByTestId("segundo-plano-titulo").textContent).toBe("Rodando em segundo plano");
    const item = screen.getByTestId("segundo-plano-tarefa");
    expect(item.getAttribute("title")).toBe("suíte completa na main");
    expect(item.className).not.toContain("font-mono");
    expect(item.querySelector(".truncate")?.textContent).toBe("suíte completa na main");
    expect(screen.getByTestId("spinner").getAttribute("class")).toContain("motion-reduce:animate-none");
    expect(screen.getByText("O agente continua sozinho quando terminarem.")).toBeTruthy();
    expect(screen.queryByTestId("segundo-plano-mais")).toBeNull();
  });

  it("2 tarefas: contador no cabeçalho e uma linha por tarefa", () => {
    render(<FaixaSegundoPlano tarefas={t(2)} />);
    expect(screen.getByTestId("segundo-plano-titulo").textContent).toBe("Rodando em segundo plano · 2");
    expect(screen.getAllByTestId("segundo-plano-tarefa")).toHaveLength(2);
  });

  it("mais de 3: mostra 3 e '+N' expande e recolhe", async () => {
    const u = userEvent.setup();
    render(<FaixaSegundoPlano tarefas={t(5)} />);
    const faixa = screen.getByTestId("chat-segundo-plano");
    expect(screen.getByTestId("segundo-plano-titulo").textContent).toBe("Rodando em segundo plano · 5");
    expect(within(faixa).getAllByTestId("segundo-plano-tarefa")).toHaveLength(3);
    await u.click(screen.getByRole("button", { name: "+2" }));
    expect(within(faixa).getAllByTestId("segundo-plano-tarefa")).toHaveLength(5);
    await u.click(screen.getByRole("button", { name: "mostrar menos" }));
    expect(within(faixa).getAllByTestId("segundo-plano-tarefa")).toHaveLength(3);
  });

  it("exatamente 3: sem '+N'", () => {
    render(<FaixaSegundoPlano tarefas={t(3)} />);
    expect(screen.queryByTestId("segundo-plano-mais")).toBeNull();
  });

  it("fica dentro da coluna centralizada do chat, como o compositor", () => {
    render(<FaixaSegundoPlano tarefas={t(1)} />);
    const coluna = screen.getByTestId("chat-segundo-plano").closest('[data-testid="coluna-chat"]');
    expect(coluna).not.toBeNull();
    expect(coluna!.firstElementChild!.className).toContain("max-w-[800px]");
  });
});
