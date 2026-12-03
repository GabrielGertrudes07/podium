import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ChatEvent, QueueItem } from "@contrato/types";
import { aplicarVarios, ESTADO_VAZIO, agrupar } from "@/lib/chat/estado";
import { GrupoDeFerramentas } from "./LinhaFerramenta";
import { Api } from "@/lib/api";
import { SessaoDoChatProvider } from "@/components/artifacts/ArtifactsProvider";

let seq = 0;
const tool = (id: string, name: string, input: unknown, extra: Partial<NonNullable<ChatEvent["tool"]>> = {}): ChatEvent => ({ seq: ++seq, ts: "2026-11-29T12:00:00Z", turn: 1, kind: "tool", tool: { id, name, input, status: "ok", ...extra } });

/** Plano 172: o grupo do turno é uma linha-resumo recolhida; `abrir` (padrão) expande a lista, como o dono faria. */
function abrirGrupo() {
  const r = screen.getByTestId("resumo-ferramentas");
  if (r.getAttribute("aria-expanded") !== "true") fireEvent.click(r);
}

function grupo(evs: ChatEvent[], abrir = true, agent = "claude") {
  const bloco = agrupar(aplicarVarios(ESTADO_VAZIO, evs).entradas)[0];
  if (bloco.tipo !== "ferramentas") throw new Error("esperava bloco de ferramentas");
  const r = render(
    <SessaoDoChatProvider value={{ cfg: { addr: "http://x", token: "t" } as never, sessionId: "s1" }}>
      <GrupoDeFerramentas bloco={bloco} agent={agent} />
    </SessaoDoChatProvider>,
  );
  if (abrir) abrirGrupo();
  return r;
}

describe("linhas de ferramenta", () => {
  it("começa recolhida (uma linha) e expande o diff do Edit ao clicar", async () => {
    seq = 0;
    const u = userEvent.setup();
    grupo([tool("e1", "Edit", { file_path: "/p/main.go", old_string: "a := 1\nb := 2", new_string: "a := 1\nb := 3" })], false);
    expect(screen.queryByTestId("diff")).toBeNull();
    expect(screen.getByTestId("resumo-ferramentas").textContent).toBe("Editou 1 arquivo"); // plano 172: só a linha-resumo
    expect(screen.queryByTestId("linha-ferramenta")).toBeNull();
    abrirGrupo();
    const botao = within(screen.getByTestId("linha-ferramenta")).getByRole("button");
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
    const botao = within(screen.getByTestId("linha-leu")).getByRole("button");
    expect(screen.queryByText("/b.go")).toBeNull();
    await u.click(botao);
    expect(screen.getByText("/b.go")).toBeTruthy();
  });

  it("Bash corta a saída em 200 linhas e avisa o total; o conteúdo é texto, nunca HTML", async () => {
    seq = 0;
    const u = userEvent.setup();
    const saida = Array.from({ length: 260 }, (_, i) => `linha ${i}`).join("\n") + "\n<img src=x onerror=alert(1)>";
    const { container } = grupo([tool("b1", "Bash", { command: "make" }, { output: saida })]);
    await u.click(within(screen.getByTestId("linha-ferramenta")).getByRole("button"));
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
    const r = render(<GrupoDeFerramentas bloco={bloco} pedidos={pedidos as QueueItem[]} />);
    abrirGrupo();
    return r;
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

describe("linha Subagente expansível (plano 151)", () => {
  const sub = { tool_use_id: "toolu_1", agent_id: "aaaa", terminou: true, ferramentas: [{ name: "Bash", resumo: "git diff", ordem: 1 }], resposta: "Achei 2 problemas", tokens_in: 10, tokens_out: 2000, cache_read: 0, cache_write: 0, cost_usd: 0.5, parte_do_custo_da_sessao: true };
  it("expande carregando ferramentas, resposta e custo (já incluído no da sessão)", async () => {
    seq = 0;
    const u = userEvent.setup();
    vi.spyOn(Api.prototype, "getSubagente").mockResolvedValue(sub as never);
    grupo([tool("toolu_1", "Agent", { description: "Revisar", prompt: "faça" })], true, "claude");
    expect(Api.prototype.getSubagente).not.toHaveBeenCalled(); // sob demanda
    await u.click(screen.getByRole("button", { name: /Subagente/ }));
    expect(await screen.findByText("git diff")).toBeTruthy();
    expect(screen.getByTestId("subagente-detalhe").textContent).toMatch(/Achei 2 problemas.*|US\$ 0,50.*já incluído/s);
    expect(Api.prototype.getSubagente).toHaveBeenCalledWith("s1", "toolu_1");
  });
  it("Codex: sem expansão com motivo, sem chamar o daemon", async () => {
    seq = 0;
    const u = userEvent.setup();
    const spy = vi.spyOn(Api.prototype, "getSubagente").mockClear();
    grupo([tool("toolu_2", "Agent", { description: "x" })], true, "codex");
    await u.click(screen.getByRole("button", { name: /Subagente/ }));
    expect(screen.getByText(/Codex não grava a transcrição/)).toBeTruthy();
    expect(spy).not.toHaveBeenCalled();
  });
});

// Regra obrigatória (plano 172, defeito visto no PR #271): pedido pendente, espera e erro nunca ficam escondidos num grupo recolhido.
describe("grupo recolhido nunca esconde o que pede o dono (plano 172)", () => {
  const ITEM = "01a22f06-6b22-7314-81a3-4dc845527b13";
  const pend = { id: ITEM, session_id: "s1", kind: "pasta_externa", command: "/x", risk: "medio", preview: "", status: "pendente", reason: "", created_at: "2026-12-01T00:34:39Z", expires_at: null, decided_at: null };

  it("ferramenta esperando o dono: grupo abre sozinho e o resumo diz 'espera você'", () => {
    seq = 0;
    grupo([tool("w1", "Bash", { command: "rm x" }, { status: "waiting" })], false);
    expect(screen.getByTestId("resumo-ferramentas").getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByTestId("resumo-estado").textContent).toContain("espera você");
    expect(screen.getByTestId("linha-ferramenta")).toBeTruthy();
  });

  it("pedido pendente ligado à ferramenta (já 'ok'): abre sozinho e diz 'espera você'", () => {
    seq = 0;
    const bloco = agrupar(aplicarVarios(ESTADO_VAZIO, [tool("c1", "mcp__podium__criar_sessao", { titulo: "P" }, { output: `aguardando o dono (item ${ITEM})` })]).entradas)[0];
    if (bloco.tipo !== "ferramentas") throw new Error("bloco");
    render(<GrupoDeFerramentas bloco={bloco} pedidos={[pend] as unknown as QueueItem[]} />);
    expect(screen.getByTestId("resumo-ferramentas").getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByTestId("resumo-estado").textContent).toContain("espera você");
    expect(screen.getByTestId("pedido-da-ferramenta").textContent).toBe("aguardando você");
  });

  it("erro sem correção: abre sozinho e diz 'erro'; erro que o agente corrigiu não força abrir", () => {
    seq = 0;
    grupo([tool("f1", "Bash", { command: "b" }, { status: "error" })], false);
    expect(screen.getByTestId("resumo-ferramentas").getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByTestId("resumo-estado").textContent).toContain("erro");
  });

  it("tudo concluído: grupo recolhido e sem aviso de estado", () => {
    seq = 0;
    grupo([tool("o1", "Bash", { command: "c" })], false);
    expect(screen.getByTestId("resumo-ferramentas").getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByTestId("resumo-estado")).toBeNull();
  });

  it("o grupo que estava recolhido abre quando um pedido chega depois", () => {
    seq = 0;
    const evs = [tool("c1", "mcp__podium__criar_sessao", { titulo: "P" }, { output: `aguardando o dono (item ${ITEM})` })];
    const bloco = agrupar(aplicarVarios(ESTADO_VAZIO, evs).entradas)[0];
    if (bloco.tipo !== "ferramentas") throw new Error("bloco");
    const { rerender } = render(<GrupoDeFerramentas bloco={bloco} pedidos={[]} />);
    expect(screen.getByTestId("resumo-ferramentas").getAttribute("aria-expanded")).toBe("false");
    rerender(<GrupoDeFerramentas bloco={bloco} pedidos={[pend] as unknown as QueueItem[]} />);
    expect(screen.getByTestId("resumo-ferramentas").getAttribute("aria-expanded")).toBe("true");
  });
});

// Plano 176: pedido pendente dentro do grupo de escritas não pode ficar escondido na lista recolhida.
describe("grupo de escritas com pedido pendente (plano 176)", () => {
  it("2ª escrita esperando o dono: o grupo abre sozinho e o resumo diz 'espera você'", () => {
    seq = 0;
    grupo([
      tool("w1", "Write", { file_path: "/p/a.ts", content: "a" }, { status: "ok" }),
      tool("w2", "Write", { file_path: "/p/b.ts", content: "b" }, { status: "waiting" }),
    ]);
    const escreveu = screen.getByTestId("linha-escreveu");
    expect(escreveu.textContent).toContain("espera você");
    expect(escreveu.textContent).not.toContain("rodando");
    expect(screen.getAllByTestId("linha-ferramenta")).toHaveLength(2);
    expect(screen.getAllByText("espera você").length).toBeGreaterThan(1);
  });

  it("sem pedido pendente continua recolhido", () => {
    seq = 0;
    grupo([tool("w1", "Write", { file_path: "/p/a.ts", content: "a" }, { status: "ok" }), tool("w2", "Edit", { file_path: "/p/b.ts", old_string: "x", new_string: "y" }, { status: "ok" })]);
    expect(screen.queryAllByTestId("linha-ferramenta")).toHaveLength(0);
  });
});
