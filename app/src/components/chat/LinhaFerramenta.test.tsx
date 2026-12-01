import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ChatEvent, QueueItem } from "@contrato/types";
import { aplicarVarios, ESTADO_VAZIO, agrupar } from "@/lib/chat/estado";
import { GrupoDeFerramentas } from "./LinhaFerramenta";

let seq = 0;
const tool = (id: string, name: string, input: unknown, extra: Partial<NonNullable<ChatEvent["tool"]>> = {}): ChatEvent => ({ seq: ++seq, ts: "2026-11-29T12:00:00Z", turn: 1, kind: "tool", tool: { id, name, input, status: "ok", ...extra } });

function grupo(evs: ChatEvent[]) {
  const bloco = agrupar(aplicarVarios(ESTADO_VAZIO, evs).entradas)[0];
  if (bloco.tipo !== "ferramentas") throw new Error("esperava bloco de ferramentas");
  return render(<GrupoDeFerramentas bloco={bloco} />);
}

describe("linhas de ferramenta", () => {
  it("começa recolhida (uma linha) e expande o diff do Edit ao clicar", async () => {
    seq = 0;
    const u = userEvent.setup();
    grupo([tool("e1", "Edit", { file_path: "/p/main.go", old_string: "a := 1\nb := 2", new_string: "a := 1\nb := 3" })]);
    expect(screen.queryByTestId("diff")).toBeNull();
    const botao = screen.getByRole("button", { name: /Editou/ });
    expect(botao.getAttribute("aria-expanded")).toBe("false");
    await u.click(botao);
    const diff = screen.getByTestId("diff");
    expect(diff.textContent).toContain("b := 2");
    expect(diff.textContent).toContain("b := 3");
    expect(botao.getAttribute("aria-expanded")).toBe("true");
  });

  it("leituras seguidas viram 'Leu 3 arquivos' com a lista ao expandir", async () => {
    seq = 0;
    const u = userEvent.setup();
    grupo([tool("1", "Read", { file_path: "/a.go" }), tool("2", "Read", { file_path: "/b.go" }), tool("3", "Read", { file_path: "/c.go" })]);
    const botao = screen.getByRole("button", { name: /Leu 3 arquivos/ });
    expect(screen.queryByText("/b.go")).toBeNull();
    await u.click(botao);
    expect(screen.getByText("/b.go")).toBeTruthy();
  });

  it("Bash corta a saída em 200 linhas e avisa o total; o conteúdo é texto, nunca HTML", async () => {
    seq = 0;
    const u = userEvent.setup();
    const saida = Array.from({ length: 260 }, (_, i) => `linha ${i}`).join("\n") + "\n<img src=x onerror=alert(1)>";
    const { container } = grupo([tool("b1", "Bash", { command: "make" }, { output: saida })]);
    await u.click(screen.getByRole("button", { name: /Rodou/ }));
    expect(container.textContent).toContain("linha 199");
    expect(container.textContent).not.toContain("linha 200\n");
    expect(container.textContent).toMatch(/261 linhas/);
    expect(container.querySelector("img")).toBeNull();
  });

  it("mostra o estado: rodando, falhou e concluído", () => {
    seq = 0;
    grupo([tool("r", "Bash", { command: "a" }, { status: "running" }), tool("f", "Bash", { command: "b" }, { status: "error" }), tool("o", "Bash", { command: "c" })]);
    expect(screen.getByRole("status", { name: "Em andamento" })).toBeTruthy();
    expect(screen.getByLabelText("Falhou")).toBeTruthy();
    expect(screen.getByLabelText("Concluído")).toBeTruthy();
    // plano 79 (F): rodando e falhou também dizem a palavra, não só o ícone
    expect(screen.getByRole("status", { name: "Em andamento" }).textContent).toBe("rodando");
    expect(screen.getByLabelText("Falhou").textContent).toBe("✗ falhou");
  });
});

// Plano 41: a linha do criar_sessao aparecia "Criou a sessão ✓" enquanto o pedido pasta_externa esperava o dono.
describe("linha da ferramenta com pedido ao dono ligado (plano 41)", () => {
  const ITEM = "01a22f06-6b22-7314-81a3-4dc845527b13";
  const saida = `aguardando o dono: o repositório /Users/x/podium fica fora da sua pasta e precisa da aprovação dele (item ${ITEM} na fila Precisa de você). Nenhuma executora foi aberta.`;
  const item = (status: "pendente" | "aprovado" | "negado", reason = "") =>
    ({ id: ITEM, session_id: "s1", kind: "pasta_externa", command: "/Users/x/podium", risk: "medio", preview: "", status, reason, created_at: "2026-12-01T00:34:39Z", expires_at: null, decided_at: null }) as const;
  function linha(pedidos: unknown[]) {
    seq = 0;
    const bloco = agrupar(aplicarVarios(ESTADO_VAZIO, [tool("c1", "mcp__podium__criar_sessao", { titulo: "PLANO 41" }, { output: saida })]).entradas)[0];
    if (bloco.tipo !== "ferramentas") throw new Error("esperava bloco de ferramentas");
    return render(<GrupoDeFerramentas bloco={bloco} pedidos={pedidos as QueueItem[]} />);
  }

  it("pendente: 'aguardando você', nunca ✓", () => {
    linha([item("pendente")]);
    expect(screen.getByTestId("pedido-da-ferramenta").textContent).toBe("aguardando você");
    expect(screen.queryByLabelText("Concluído")).toBeNull();
  });

  it("aprovado pelo dono: mostra o resultado", () => {
    linha([item("aprovado", "dono")]);
    expect(screen.getByTestId("pedido-da-ferramenta").textContent).toBe("aprovado por você");
  });

  it("recusado pelo dono: mostra o resultado", () => {
    linha([item("negado", "dono")]);
    expect(screen.getByTestId("pedido-da-ferramenta").textContent).toBe("recusado por você");
  });

  it("venceu sem resposta: diz isso", () => {
    linha([item("negado", "expirou")]);
    expect(screen.getByTestId("pedido-da-ferramenta").textContent).toBe("venceu sem resposta");
  });

  it("sem pedido ligado continua o ✓ de sempre", () => {
    linha([]);
    expect(screen.queryByTestId("pedido-da-ferramenta")).toBeNull();
    expect(screen.getByLabelText("Concluído")).toBeTruthy();
  });
});
