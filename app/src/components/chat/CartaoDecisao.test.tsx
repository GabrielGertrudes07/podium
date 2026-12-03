import { describe, expect, it, vi, beforeEach } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ChatAskEvent } from "@contrato/types";
import { ApiError } from "@/lib/api";
import { CartaoDoPedido, type AcoesAsk } from "./CartaoDecisao";

const decidir = vi.fn();
const acoes: AcoesAsk = { decidir };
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

  it("MCP: título com ferramenta e conector, parâmetros em tabela com ver tudo; ausente cai na frase genérica", async () => {
    const { unmount } = render(<CartaoDoPedido ask={{ queue_id: "q-3", kind: "permission", tool: "mcp__loja__listar_pedidos", input: { dataInicial: "2026-01-01", filtro: { a: 1 }, texto: "x".repeat(300) } }} acoes={acoes} />);
    expect(screen.getByRole("heading", { name: "O agente quer usar Listar pedidos de LOJA" })).toHaveAttribute("title", "Ferramenta: mcp__loja__listar_pedidos");
    const tabela = screen.getByTestId("permissao-parametros");
    expect(tabela.textContent).toMatch(/Data inicial2026-01-01/);
    expect(tabela.textContent).toContain('{"a":1}');
    expect(tabela.textContent).not.toContain("x".repeat(300));
    await userEvent.click(screen.getByRole("button", { name: "ver tudo" }));
    expect(tabela.textContent).toContain("x".repeat(300));
    unmount();
    render(<CartaoDoPedido ask={{ queue_id: "q-4", kind: "permission" }} acoes={acoes} />);
    expect(screen.getByRole("heading", { name: "Quer usar uma ferramenta" })).not.toHaveAttribute("title");
  });

  it("Permitir e Negar seguem chamando a decisão com o id do pedido", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    await u.click(screen.getByRole("button", { name: "Recusar" }));
    expect(decidir).toHaveBeenCalledWith("q-1", "negar");
  });
});

describe("cartão de permissão", () => {
  it("mostra o comando exato e Permitir simples chama a decisão sem extras", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    expect(screen.getByLabelText("Comando exato").textContent).toBe("pnpm test");
    await u.click(screen.getByRole("button", { name: "Permitir uma vez" }));
    expect(decidir).toHaveBeenCalledWith("q-1", "aprovar");
  });

  it("Permitir sempre grava SÓ o destino escolhido", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    await u.click(screen.getByLabelText("Em todos os projetos"));
    await u.click(screen.getByRole("button", { name: "Sempre permitir" }));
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
    await u.click(screen.getByRole("button", { name: "Permitir uma vez" }));
    expect((await screen.findByTestId("ask-erro")).textContent).toMatch(/já foi decidido/);
    expect((screen.getByRole("button", { name: "Permitir uma vez" }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("depois de enviar com sucesso os botões ficam parados até o ask_resolved", async () => {
    const u = userEvent.setup();
    decidir.mockResolvedValue(undefined);
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    await u.click(screen.getByRole("button", { name: "Permitir uma vez" }));
    await u.click(screen.getByRole("button", { name: "Permitir uma vez" }));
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

  it("uma pergunta por vez: 1 de 2, avança ao escolher, volta e envia tudo num decide só", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={pergunta} acoes={acoes} />);
    expect(screen.getByTestId("pergunta-indicador").textContent).toBe("1 de 2");
    expect(screen.queryByText("Quais checagens?")).toBeNull();
    await u.click(screen.getByLabelText("Postgres")); // escolha única já avança
    expect(screen.getByTestId("pergunta-indicador").textContent).toBe("2 de 2");
    expect(screen.queryByText("Qual banco?")).toBeNull();
    await u.click(screen.getByRole("button", { name: "Voltar" }));
    expect(screen.getByTestId("pergunta-indicador").textContent).toBe("1 de 2");
    expect((screen.getByLabelText("Postgres") as HTMLInputElement).checked).toBe(true);
    await u.click(screen.getByLabelText("SQLite"));
    const enviar = screen.getByRole("button", { name: "Enviar respostas" }) as HTMLButtonElement;
    expect(enviar.disabled).toBe(true);
    await u.click(screen.getByLabelText("lint"));
    await u.click(screen.getByLabelText("tipos"));
    expect(decidir).not.toHaveBeenCalled();
    await u.click(enviar);
    expect(decidir).toHaveBeenCalledTimes(1);
    expect(decidir).toHaveBeenCalledWith("q-2", "aprovar", { answers: { "Qual banco?": "SQLite", "Quais checagens?": "lint, tipos" } });
  });

  it("teclado (com o foco no cartão): número escolhe e Enter avança na multi-seleção", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={pergunta} acoes={acoes} />);
    screen.getByTestId("ask-aberto").focus();
    await u.keyboard("2"); // Postgres, avança
    expect(screen.getByTestId("pergunta-indicador").textContent).toBe("2 de 2");
    await u.keyboard("1");
    await u.keyboard("2");
    await u.keyboard("{Enter}");
    expect(decidir).toHaveBeenCalledWith("q-2", "aprovar", { answers: { "Qual banco?": "Postgres", "Quais checagens?": "lint, tipos" } });
  });

  it("Esc NÃO recusa a pergunta, nem com o foco no cartão", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={pergunta} acoes={acoes} />);
    screen.getByTestId("ask-aberto").focus();
    await u.keyboard("{Escape}");
    expect(decidir).not.toHaveBeenCalled();
  });

  it("'Outro' com texto livre vira a resposta; a prévia da opção em foco aparece", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={{ ...pergunta, questions: [pergunta.questions![0]] }} acoes={acoes} />);
    await u.hover(screen.getByLabelText("SQLite"));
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

describe("atalhos da permissão (plano 166)", () => {
  it("⌘↵ permite uma vez (com o foco no cartão)", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    screen.getByTestId("ask-aberto").focus();
    await u.keyboard("{Meta>}{Enter}{/Meta}");
    expect(decidir).toHaveBeenLastCalledWith("q-1", "aprovar");
  });

  it("⇧⌘↵ grava a regra sugerida (a primeira, a marcada)", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    screen.getByTestId("ask-aberto").focus();
    await u.keyboard("{Shift>}{Meta>}{Enter}{/Meta}{/Shift}");
    expect(decidir).toHaveBeenLastCalledWith("q-1", "aprovar", { updated_permissions: [{ destination: "session" }] });
  });

  it("Esc NÃO recusa a permissão, nem com o foco no cartão", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    screen.getByTestId("ask-aberto").focus();
    await u.keyboard("{Escape}");
    expect(decidir).not.toHaveBeenCalled();
  });

  it("cartão único mas sem foco dentro (foco no body): nenhuma tecla decide", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={permissao} acoes={acoes} />);
    await u.keyboard("{Meta>}{Enter}{/Meta}{Shift>}{Meta>}{Enter}{/Meta}{/Shift}{Escape}");
    expect(decidir).not.toHaveBeenCalled();
  });

  it("chat oculto: com o foco dentro do cartão escondido, nenhuma tecla decide (permissão)", async () => {
    const u = userEvent.setup();
    render(
      <div hidden data-testid="chat-oculto">
        <CartaoDoPedido ask={permissao} acoes={acoes} />
      </div>,
    );
    screen.getByTestId("ask-aberto").focus();
    await u.keyboard("{Meta>}{Enter}{/Meta}{Shift>}{Meta>}{Enter}{/Meta}{/Shift}{Escape}");
    expect(decidir).not.toHaveBeenCalled();
  });

  it("chat oculto: pergunta não avança, não escolhe e não recusa por tecla", async () => {
    const u = userEvent.setup();
    render(
      <div hidden>
        <CartaoDoPedido ask={{ queue_id: "q-3", kind: "question", questions: [{ question: "Qual?", options: [{ label: "A" }, { label: "B" }] }] }} acoes={acoes} />
      </div>,
    );
    screen.getByTestId("ask-aberto").focus();
    await u.keyboard("1{Enter}{Escape}");
    expect(decidir).not.toHaveBeenCalled();
  });

  it("pergunta: Enter com o foco num botão não avança nem envia (só o clique nativo)", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={{ queue_id: "q-4", kind: "question", questions: [{ question: "Qual?", options: [{ label: "A" }] }] }} acoes={acoes} />);
    await u.click(screen.getByLabelText("A"));
    screen.getByRole("button", { name: "Não responder" }).focus();
    await u.keyboard("{Enter}");
    // o Enter no botão "Não responder" é o clique nativo dele (1 chamada, negar), nunca "enviar respostas"
    expect(decidir).toHaveBeenCalledTimes(1);
    expect(decidir).toHaveBeenCalledWith("q-4", "negar", expect.anything());
  });

  it("não dispara com foco no compositor com texto, nem com dois asks abertos sem foco no cartão", async () => {
    const u = userEvent.setup();
    render(
      <div>
        <textarea aria-label="compositor" />
        <CartaoDoPedido ask={permissao} acoes={acoes} />
      </div>,
    );
    await u.click(screen.getByLabelText("compositor"));
    await u.keyboard("oi{Meta>}{Enter}{/Meta}{Escape}");
    expect(decidir).not.toHaveBeenCalled();
  });

  it("com dois cartões abertos e foco fora deles, nada dispara", async () => {
    const u = userEvent.setup();
    render(
      <div>
        <CartaoDoPedido ask={permissao} acoes={acoes} />
        <CartaoDoPedido ask={{ ...permissao, queue_id: "q-9" }} acoes={acoes} />
      </div>,
    );
    await u.keyboard("{Meta>}{Enter}{/Meta}");
    expect(decidir).not.toHaveBeenCalled();
  });

  it("Sempre permitir (⇧⌘↵) não dispara sem sugestão de regra", async () => {
    const u = userEvent.setup();
    render(<CartaoDoPedido ask={{ ...permissao, suggestions: [] }} acoes={acoes} />);
    await u.keyboard("{Shift>}{Meta>}{Enter}{/Meta}{/Shift}");
    expect(decidir).not.toHaveBeenCalled();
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
