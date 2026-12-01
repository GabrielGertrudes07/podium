import { describe, expect, it, vi, beforeEach } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ChatAskEvent } from "@contrato/types";
import { ApiError } from "@/lib/api";
import { CartaoDoPedido, type AcoesAsk } from "./CartaoDecisao";

const decidir = vi.fn();
const acoes: AcoesAsk = { decidir, abrirFila: vi.fn() };
beforeEach(() => decidir.mockReset());

const permissao: ChatAskEvent = {
  queue_id: "q-1",
  kind: "permission",
  tool: "Bash",
  input: { command: "pnpm test" },
  suggestions: [
    { label: "Nesta sessão", raw: { destination: "session" } },
    { label: "Em todos os projetos", raw: { destination: "userSettings" } },
  ],
};

// Plano 84 (R2-4): título em frase para iniciante; o nome técnico da ferramenta só no hover; aprovar/negar não mudam.
describe("cartão de permissão em linguagem simples (plano 84)", () => {
  it("Bash: 'Quer rodar um comando no seu computador' + o comando exato; o nome técnico no hover; sem 'Bash' na tela", () => {
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    const titulo = screen.getByRole("heading", { name: "Quer rodar um comando no seu computador" });
    expect(titulo).toHaveAttribute("title", "Ferramenta: Bash");
    expect(screen.getByLabelText("Comando exato").textContent).toBe("pnpm test");
    expect(screen.getByTestId("ask-aberto").textContent).not.toMatch(/Bash|Pede permissão/);
    expect(screen.getByRole("region", { name: "Pedido de permissão" })).toBeInTheDocument(); // o nome acessível do cartão não mudou
  });

  it.each([
    ["Write", { file_path: "/p/src/novo.ts", content: "x" }, "Quer criar um arquivo", "/p/src/novo.ts"],
    ["Edit", { file_path: "/p/src/velho.ts", old_string: "a", new_string: "b" }, "Quer alterar um arquivo", "/p/src/velho.ts"],
  ])("%s: frase de arquivo + o caminho do arquivo", (tool, input, frase, caminho) => {
    render(<CartaoDoPedido ask={{ queue_id: "q-2", kind: "permission", tool, input }} acoes={acoes} />);
    expect(screen.getByRole("heading", { name: frase })).toHaveAttribute("title", `Ferramenta: ${tool}`);
    expect(screen.getByTestId("permissao-arquivo")).toHaveTextContent(caminho);
  });

  it("ferramenta desconhecida ou ausente cai numa frase genérica, nunca no id cru", () => {
    const { unmount } = render(<CartaoDoPedido ask={{ queue_id: "q-3", kind: "permission", tool: "mcp__loja__listar_pedidos" }} acoes={acoes} />);
    expect(screen.getByRole("heading", { name: "Quer usar um serviço conectado" })).toHaveAttribute("title", "Ferramenta: mcp__loja__listar_pedidos");
    unmount();
    render(<CartaoDoPedido ask={{ queue_id: "q-4", kind: "permission" }} acoes={acoes} />);
    expect(screen.getByRole("heading", { name: "Quer usar uma ferramenta" })).not.toHaveAttribute("title");
  });

  it("Permitir e Negar seguem chamando a decisão com o id do pedido", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    await u.click(screen.getByRole("button", { name: "Negar" }));
    expect(decidir).toHaveBeenCalledWith("q-1", "negar");
  });
});

describe("cartão de permissão", () => {
  it("mostra o comando exato e Permitir simples chama a decisão sem extras", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    expect(screen.getByLabelText("Comando exato").textContent).toBe("pnpm test");
    await u.click(screen.getByRole("button", { name: "Permitir" }));
    expect(decidir).toHaveBeenCalledWith("q-1", "aprovar");
  });

  it("Permitir sempre grava SÓ o destino escolhido", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    await u.click(screen.getByLabelText("Em todos os projetos"));
    await u.click(screen.getByRole("button", { name: "Permitir sempre" }));
    expect(decidir).toHaveBeenCalledWith("q-1", "aprovar", { updated_permissions: [{ destination: "userSettings" }] });
  });

  it("Negar com motivo leva o texto como note e exige o texto", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    await u.click(screen.getByRole("button", { name: /negar com motivo/i }));
    const enviar = screen.getByRole("button", { name: "Negar com este motivo" }) as HTMLButtonElement;
    expect(enviar.disabled).toBe(true);
    await u.type(screen.getByRole("textbox"), "use pnpm vitest");
    await u.click(enviar);
    expect(decidir).toHaveBeenCalledWith("q-1", "negar", { note: "use pnpm vitest" });
  });

  it("clique repetido não reenvia e o erro 409 aparece no próprio cartão, reabilitando os botões", async () => {
    const u = userEvent.setup();
    decidir.mockRejectedValueOnce(new ApiError(409, "already_decided", "decidido"));
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    await u.click(screen.getByRole("button", { name: "Permitir" }));
    expect((await screen.findByTestId("ask-erro")).textContent).toMatch(/já foi decidido/);
    expect((screen.getByRole("button", { name: "Permitir" }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("depois de enviar com sucesso os botões ficam parados até o ask_resolved", async () => {
    const u = userEvent.setup();
    decidir.mockResolvedValue(undefined);
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    await u.click(screen.getByRole("button", { name: "Permitir" }));
    await u.click(screen.getByRole("button", { name: "Permitir" }));
    expect(decidir).toHaveBeenCalledTimes(1);
  });
});

describe("cartão de pergunta", () => {
  const pergunta: ChatAskEvent = {
    queue_id: "q-2",
    kind: "question",
    questions: [
      { question: "Qual banco?", options: [{ label: "SQLite", preview: "CREATE TABLE x;" }, { label: "Postgres" }] },
      { question: "Quais checagens?", multi_select: true, options: [{ label: "lint" }, { label: "tipos" }] },
    ],
  };

  it("Enviar respostas só habilita com todas respondidas e envia chave = texto da pergunta", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={pergunta} acoes={acoes} />);
    const enviar = screen.getByRole("button", { name: "Enviar respostas" }) as HTMLButtonElement;
    expect(enviar.disabled).toBe(true);
    await u.click(screen.getByLabelText("Postgres"));
    expect(enviar.disabled).toBe(true);
    expect(screen.getByText("Falta 1 pergunta")).toBeTruthy();
    await u.click(screen.getByLabelText("lint"));
    await u.click(screen.getByLabelText("tipos"));
    expect(enviar.disabled).toBe(false);
    await u.click(enviar);
    expect(decidir).toHaveBeenCalledWith("q-2", "aprovar", { answers: { "Qual banco?": "Postgres", "Quais checagens?": "lint, tipos" } });
  });

  it("'Outro' com texto livre vira a resposta; a prévia da opção em foco aparece", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={{ ...pergunta, questions: [pergunta.questions![0]] }} acoes={acoes} />);
    await u.click(screen.getByLabelText("SQLite"));
    expect(screen.getByTestId("pergunta-previa").textContent).toBe("CREATE TABLE x;");
    await u.type(screen.getByLabelText(/Outra resposta para/), "MariaDB");
    await u.click(screen.getByRole("button", { name: "Enviar respostas" }));
    expect(decidir).toHaveBeenCalledWith("q-2", "aprovar", { answers: { "Qual banco?": "MariaDB" } });
  });

  it("Não responder nega com um motivo para o agente", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={pergunta} acoes={acoes} />);
    await u.click(screen.getByRole("button", { name: "Não responder" }));
    expect(decidir).toHaveBeenCalledWith("q-2", "negar", { note: expect.stringMatching(/não responder/i) });
  });
});

describe("cartão de plano", () => {
  const plano: ChatAskEvent = { queue_id: "q-3", kind: "plan", plan: "## Passo 1\n\nFazer **isto**." };

  it("mostra o plano em Markdown; Aprovar vai sem extras", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={plano} acoes={acoes} />);
    expect(screen.getByTestId("plano-texto").textContent).toContain("Passo 1");
    await u.click(screen.getByRole("button", { name: "Aprovar" }));
    expect(decidir).toHaveBeenCalledWith("q-3", "aprovar");
  });

  it("Ajustar exige texto e o envia como note da negação", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={plano} acoes={acoes} />);
    await u.click(screen.getByRole("button", { name: "Ajustar" }));
    const enviar = screen.getByRole("button", { name: "Enviar ajuste" }) as HTMLButtonElement;
    expect(enviar.disabled).toBe(true);
    await u.type(screen.getByRole("textbox"), "corte o passo 2");
    await u.click(enviar);
    expect(decidir).toHaveBeenCalledWith("q-3", "negar", { note: "corte o passo 2" });
  });
});
