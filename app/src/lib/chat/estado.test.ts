import { describe, expect, it } from "vitest";
import type { ChatEvent } from "@contrato/types";
import { agrupar, aplicar, aplicarVarios, ESTADO_VAZIO, ferramentasCorrigidas, MAX_ENTRADAS, pedidoAberto, pensandoAgora } from "./estado";

let seq = 0;
const ev = (p: Partial<ChatEvent> & Pick<ChatEvent, "kind">): ChatEvent => ({ seq: ++seq, ts: "2026-11-29T12:00:00Z", turn: 1, ...p });
const reinicia = () => {
  seq = 0;
};

describe("estado do chat", () => {
  it("texto em pedaços forma uma resposta só e a mensagem final a fecha sem duplicar", () => {
    reinicia();
    const e = aplicarVarios(ESTADO_VAZIO, [
      ev({ kind: "turn_start" }),
      ev({ kind: "text_delta", text: "Olá, " }),
      ev({ kind: "text_delta", text: "mundo" }),
    ]);
    expect(e.rodando).toBe(true);
    expect(e.entradas).toHaveLength(1);
    expect(e.entradas[0]).toMatchObject({ tipo: "texto", texto: "Olá, mundo", streaming: true });
    const f = aplicar(e, ev({ kind: "message", role: "assistant", blocks: [{ type: "text", text: "Olá, mundo!" }] }));
    expect(f.entradas).toHaveLength(1);
    expect(f.entradas[0]).toMatchObject({ texto: "Olá, mundo!", streaming: false });
  });

  it("evento com seq já vista é ignorado (a reconexão repete) e gap não altera o estado", () => {
    reinicia();
    const a = ev({ kind: "text_delta", text: "x" });
    const e1 = aplicar(ESTADO_VAZIO, a);
    expect(aplicar(e1, a)).toBe(e1);
    expect(aplicar(e1, { seq: 0, ts: "", kind: "gap", gap: { oldest_seq: 5, last_seq: 9 } })).toBe(e1);
    expect(e1.ultimaSeq).toBe(a.seq);
  });

  it("turn_end encerra o streaming e marca como falha a ferramenta que ficou rodando", () => {
    reinicia();
    const e = aplicarVarios(ESTADO_VAZIO, [
      ev({ kind: "turn_start" }),
      ev({ kind: "text_delta", text: "pensando" }),
      ev({ kind: "tool", tool: { id: "t1", name: "Bash", input: { command: "sleep 9" }, status: "running" } }),
      ev({ kind: "turn_end", turn_end: { stop_reason: "interrupted", duration_ms: 10, cost_usd: 0, tokens: { input: 1, output: 1 } } as never }),
    ]);
    expect(e.rodando).toBe(false);
    expect(e.entradas.find((x) => x.tipo === "texto")).toMatchObject({ streaming: false });
    expect(e.entradas.find((x) => x.tipo === "tool")).toMatchObject({ status: "error" });
    expect(e.entradas.some((x) => x.tipo === "fim")).toBe(true);
  });

  it("a ferramenta mantém o input quando o evento de resultado não traz", () => {
    reinicia();
    const e = aplicarVarios(ESTADO_VAZIO, [
      ev({ kind: "tool", tool: { id: "t1", name: "Edit", input: { file_path: "/a.go", old_string: "a", new_string: "b" }, status: "running" } }),
      ev({ kind: "tool", tool: { id: "t1", name: "Edit", status: "ok", output: "feito" } }),
    ]);
    expect(e.entradas).toHaveLength(1);
    expect(e.entradas[0]).toMatchObject({ tipo: "tool", status: "ok", output: "feito", input: { file_path: "/a.go", old_string: "a", new_string: "b" } });
  });

  it("permissão pede a ferramenta em 'waiting' e a decisão a devolve a 'running'", () => {
    reinicia();
    const ask = { queue_id: "q1", kind: "permission" as const, tool: "Bash", description: "rodar" };
    let e = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "tool", tool: { id: "t1", name: "Bash", input: {}, status: "running" } }), ev({ kind: "ask", ask })]);
    expect(e.entradas.find((x) => x.tipo === "tool")).toMatchObject({ status: "waiting" });
    expect(pedidoAberto(e.entradas)?.ask.queue_id).toBe("q1");
    // o mesmo ask repetido não cria outro cartão
    e = aplicar(e, ev({ kind: "ask", ask }));
    expect(e.entradas.filter((x) => x.tipo === "ask")).toHaveLength(1);
    e = aplicar(e, ev({ kind: "ask_resolved", resolved: { queue_id: "q1", decision: "aprovar", by: "dono" } }));
    expect(e.entradas.find((x) => x.tipo === "tool")).toMatchObject({ status: "running" });
    expect(pedidoAberto(e.entradas)).toBeNull();
  });

  it("erro fatal zera o 'rodando' e guarda o erro para oferecer o terminal", () => {
    reinicia();
    const e = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "turn_start" }), ev({ kind: "error", error: { code: "processo_morreu", message: "o claude parou", fatal: true } })]);
    expect(e.rodando).toBe(false);
    expect(e.fatal?.code).toBe("processo_morreu");
  });

  it("leituras seguidas viram uma linha 'Leu N' e outra ferramenta no meio a separa", () => {
    reinicia();
    const t = (id: string, name: string) => ev({ kind: "tool", tool: { id, name, input: { file_path: `/${id}` }, status: "ok" } });
    const e = aplicarVarios(ESTADO_VAZIO, [t("1", "Read"), t("2", "Grep"), t("3", "Read"), t("4", "Edit"), t("5", "Read")]);
    const blocos = agrupar(e.entradas);
    expect(blocos).toHaveLength(1);
    const itens = (blocos[0] as Extract<(typeof blocos)[number], { tipo: "ferramentas" }>).itens;
    expect(itens.map((i) => (i.tipo === "leu" ? `leu${i.ferramentas.length}` : i.tipo === "escreveu" ? `escreveu${i.ferramentas.length}` : i.name))).toEqual(["leu3", "Edit", "leu1"]);
  });

  it("plano 171: 2 ou mais escritas seguidas viram um grupo 'escreveu'; uma só continua linha própria", () => {
    reinicia();
    const t = (id: string, name: string) => ev({ kind: "tool", tool: { id, name, input: { file_path: `/${id}` }, status: "ok" } });
    const e = aplicarVarios(ESTADO_VAZIO, [t("1", "Write"), t("2", "Edit"), t("3", "Edit"), t("4", "Bash"), t("5", "Edit")]);
    const itens = (agrupar(e.entradas)[0] as Extract<ReturnType<typeof agrupar>[number], { tipo: "ferramentas" }>).itens;
    expect(itens.map((i) => (i.tipo === "escreveu" ? `escreveu${i.ferramentas.length}` : i.tipo === "leu" ? "leu" : i.name))).toEqual(["escreveu3", "Bash", "Edit"]);
  });

  it("mensagem do dono com imagem vira entrada de usuário com a imagem", () => {
    reinicia();
    const e = aplicar(ESTADO_VAZIO, ev({ kind: "message", role: "user", blocks: [{ type: "text", text: "veja" }, { type: "image", media_type: "image/png", data: "AAAA" }] }));
    expect(e.entradas[0]).toMatchObject({ tipo: "usuario", texto: "veja", imagens: [{ mediaType: "image/png", data: "AAAA" }] });
  });

  it("a lista em memória tem teto", () => {
    reinicia();
    let e = ESTADO_VAZIO;
    for (let i = 0; i < MAX_ENTRADAS + 20; i++) e = aplicar(e, ev({ kind: "message", role: "user", blocks: [{ type: "text", text: `m${i}` }] }));
    expect(e.entradas).toHaveLength(MAX_ENTRADAS);
    expect(e.entradas[e.entradas.length - 1]).toMatchObject({ texto: `m${MAX_ENTRADAS + 19}` });
  });
});

// Plano 88 (H): "Pensando…" nasce só de eventos.
describe("pensandoAgora (plano 88 H)", () => {
  const fim = { ok: true, cost_usd: 0, input_tokens: 1, output_tokens: 1, duration_ms: 1 };
  it("turno ativo sem nada na tela: pensando; texto chegando, ferramenta rodando ou turno fechado: não", () => {
    reinicia();
    const ativo = aplicar(ESTADO_VAZIO, ev({ kind: "turn_start" }));
    expect(pensandoAgora(ESTADO_VAZIO)).toBe(false); // sem turno
    expect(pensandoAgora(ativo)).toBe(true); // antes do 1º token
    expect(pensandoAgora(aplicar(ativo, ev({ kind: "text_delta", text: "Oi" })))).toBe(false);
    const comTool = aplicar(ativo, ev({ kind: "tool", tool: { id: "t1", name: "Bash", status: "running" } }));
    expect(pensandoAgora(comTool)).toBe(false); // a linha da ferramenta já gira
    const toolOk = aplicar(comTool, ev({ kind: "tool", tool: { id: "t1", name: "Bash", status: "ok", output: "x" } }));
    expect(pensandoAgora(toolOk)).toBe(true); // entre ferramentas o agente está raciocinando
    expect(pensandoAgora(aplicar(toolOk, ev({ kind: "turn_end", turn_end: fim })))).toBe(false);
  });
});

// Plano 88 (J): erro de ferramenta que o agente corrigiu na chamada seguinte do mesmo turno.
describe("ferramentasCorrigidas (plano 88 J)", () => {
  const tool = (id: string, status: "ok" | "error") => ev({ kind: "tool", tool: { id, name: "Bash", status, output: "" } });
  it("erro seguido de sucesso é 'corrigido'; erro seguido de erro ou sem seguinte continua erro", () => {
    reinicia();
    const e1 = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "turn_start" }), tool("a", "error"), tool("b", "ok")]);
    expect([...ferramentasCorrigidas(e1.entradas)]).toEqual(["a"]);
    const e2 = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "turn_start" }), tool("a", "error"), tool("b", "error"), tool("c", "ok")]);
    expect([...ferramentasCorrigidas(e2.entradas)]).toEqual(["b"]); // "a" não foi corrigido por "b" (também falhou)
    const e3 = aplicarVarios(ESTADO_VAZIO, [ev({ kind: "turn_start" }), tool("a", "error")]);
    expect(ferramentasCorrigidas(e3.entradas).size).toBe(0);
  });
});

// Plano 167 — Defeito: a fila entregue virava UMA bolha. O daemon agora grava um evento por mensagem; aqui cada um é uma entrada
// própria, na ordem, tanto ao vivo quanto ao recarregar o histórico (o mesmo reducer).
describe("fila entregue (plano 167)", () => {
  it("3 mensagens entregues = 3 bolhas de usuário separadas, também ao reaplicar o histórico", async () => {
    const { aplicarVarios, ESTADO_VAZIO } = await import("./estado");
    const evs = ["a", "b", "c"].map((t, i) => ({ seq: i + 1, ts: "2026-12-02T10:00:00Z", turn: 2, kind: "message", role: "user", blocks: [{ type: "text", text: t }] }));
    const mostrar = (st: ReturnType<typeof aplicarVarios>) => st.entradas.filter((e) => e.tipo === "usuario").map((e) => (e as { texto: string }).texto);
    expect(mostrar(aplicarVarios(ESTADO_VAZIO, evs as never))).toEqual(["a", "b", "c"]);
    const recarregado = aplicarVarios(aplicarVarios(ESTADO_VAZIO, [] as never), evs as never);
    expect(mostrar(recarregado)).toEqual(["a", "b", "c"]);
  });
});
