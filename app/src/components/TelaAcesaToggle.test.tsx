import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { AwakeDisplay } from "@contrato/types";
import { faseDaTela, useTelaAcesa } from "@/hooks/useTelaAcesa";
import { TelaAcesaToggle } from "./TelaAcesaToggle";
import { json } from "@/test/costFixtures";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };

/** Daemon de mentira só para a chave: guarda o desejo e devolve o que o teste mandar em `real`. */
function daemon(inicial: AwakeDisplay, falhaPut?: Response) {
  const st = { ...inicial };
  const f = vi.fn(async (url: string, init?: RequestInit) => {
    if (!String(url).endsWith("/v1/awake/display")) return json({ error: { code: "not_found", message: "?" } }, 404);
    if (init?.method === "PUT") {
      if (falhaPut) return falhaPut;
      st.ligado = JSON.parse(String(init.body)).ligado;
      st.rodando = st.ligado;
      st.erro = "";
    }
    return json(st);
  });
  vi.stubGlobal("fetch", f);
  return { f, st };
}
const puts = (f: ReturnType<typeof daemon>["f"]) => f.mock.calls.filter((c) => c[1]?.method === "PUT");

function Cabecalho() {
  const t = useTelaAcesa(cfg);
  return <TelaAcesaToggle vista={t} onAlternar={(l) => void t.alternar(l)} />;
}

describe("faseDaTela", () => {
  const e = (ligado: boolean, rodando: boolean, erro = ""): AwakeDisplay => ({ ligado, rodando, erro });
  it.each([
    ["sem leitura ainda", null, null, "", false, "carregando"],
    ["desligada", e(false, false), null, "", false, "desligada"],
    ["ligada e rodando", e(true, true), null, "", false, "ligada"],
    ["ligada mas o processo não roda", e(true, false, "o caffeinate encerrou sozinho"), null, "", false, "erro"],
    ["pedido de ligar em andamento", e(false, false), "ligando", "", false, "ligando"],
    ["falha de rede", e(true, true), null, "Não consegui falar com o daemon.", false, "erro"],
    ["daemon antigo (404)", null, null, "", true, "indisponivel"],
  ] as const)("%s", (_n, estado, pend, falha, indisp, fase) => {
    expect(faseDaTela(estado, pend, falha, indisp).fase).toBe(fase);
  });
  it("o desejo (ligado) acompanha o daemon e o pedido em andamento, nunca a fase de erro", () => {
    expect(faseDaTela(e(false, false), null, "falha ao ligar", false).ligado).toBe(false);
    expect(faseDaTela(e(true, true), null, "falha ao desligar", false).ligado).toBe(true);
    expect(faseDaTela(e(true, false, "x"), null, "", false).ligado).toBe(true);
    expect(faseDaTela(e(false, false), "ligando", "", false).ligado).toBe(true);
    expect(faseDaTela(e(true, true), "desligando", "", false).ligado).toBe(false);
    expect(faseDaTela(null, null, "", true).ligado).toBe(false);
  });
  it("ligada sem rodar sempre traz uma mensagem", () => {
    expect(faseDaTela(e(true, false), null, "", false).erro).not.toBe("");
  });
});

describe("TelaAcesaToggle", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("desligada: mostra o rótulo e a dica, e ligar chama PUT {ligado:true}", async () => {
    const { f } = daemon({ ligado: false, rodando: false, erro: "" });
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch", { name: "Tela acesa: desligada" });
    await waitFor(() => expect(chave).toBeEnabled());
    expect(chave).toHaveAttribute("aria-checked", "false");
    expect(chave).toHaveAttribute("title", expect.stringContaining("Impede a tela do Mac de apagar"));
    await userEvent.click(chave);
    await waitFor(() => expect(chave).toHaveAttribute("aria-checked", "true"));
    expect(chave).toHaveAttribute("data-fase", "ligada");
    expect(puts(f)).toHaveLength(1);
    expect(JSON.parse(String(puts(f)[0][1]?.body))).toEqual({ ligado: true });
    expect(String(puts(f)[0][1]?.headers && (puts(f)[0][1]!.headers as Record<string, string>).Authorization)).toBe("Bearer tok");
  });

  it("ligando: mostra o estado intermediário e não aceita segundo clique", async () => {
    let solta!: (r: Response) => void;
    const { f } = daemon({ ligado: false, rodando: false, erro: "" });
    const base = f.getMockImplementation()!;
    f.mockImplementation(async (url, init) => (init?.method === "PUT" ? new Promise<Response>((r) => (solta = r)) : base(url, init)));
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch");
    await waitFor(() => expect(chave).toBeEnabled());
    await userEvent.click(chave);
    expect(chave).toHaveAttribute("data-fase", "ligando");
    expect(chave).toHaveAccessibleName("Tela acesa: ligando…");
    expect(chave).toBeDisabled();
    await userEvent.click(chave);
    expect(puts(f)).toHaveLength(1);
    solta(json({ ligado: true, rodando: true, erro: "" }));
    await waitFor(() => expect(chave).toHaveAttribute("data-fase", "ligada"));
  });

  it("ligada: desligar chama PUT {ligado:false}; funciona pelo teclado (Espaço)", async () => {
    const { f } = daemon({ ligado: true, rodando: true, erro: "" });
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch");
    await waitFor(() => expect(chave).toHaveAttribute("data-fase", "ligada"));
    await userEvent.tab();
    expect(chave).toHaveFocus();
    await userEvent.keyboard(" ");
    await waitFor(() => expect(chave).toHaveAttribute("data-fase", "desligada"));
    expect(JSON.parse(String(puts(f)[0][1]?.body))).toEqual({ ligado: false });
  });

  it("erro: ligada mas sem processo mostra o estado de erro com a mensagem, e o clique desliga", async () => {
    const { f } = daemon({ ligado: true, rodando: false, erro: "não consegui iniciar o caffeinate: sem permissão" });
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch", { name: "Tela acesa: erro" });
    expect(chave).toHaveAttribute("title", expect.stringContaining("sem permissão"));
    expect(chave).toHaveAttribute("aria-checked", "true");
    await userEvent.click(chave);
    await waitFor(() => expect(chave).toHaveAttribute("data-fase", "desligada"));
    expect(JSON.parse(String(puts(f)[0][1]?.body))).toEqual({ ligado: false });
  });

  it("PUT que falha não finge sucesso: volta com erro e o estado de antes continua valendo", async () => {
    daemon({ ligado: false, rodando: false, erro: "" }, json({ error: { code: "internal", message: "não consegui salvar a chave" } }, 500));
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch");
    await waitFor(() => expect(chave).toBeEnabled());
    await userEvent.click(chave);
    await waitFor(() => expect(chave).toHaveAttribute("data-fase", "erro"));
    expect(chave).toHaveAttribute("title", expect.stringContaining("não consegui salvar a chave"));
  });

  it("PUT de ligar que falha deixa a chave DESMARCADA e o clique seguinte tenta ligar de novo (não manda desligar)", async () => {
    // defeito nomeado (plano 73): a fase de erro marcava a chave; o clique de nova tentativa mandava {ligado:false}
    const { f } = daemon({ ligado: false, rodando: false, erro: "" }, json({ error: { code: "internal", message: "não consegui salvar a chave" } }, 500));
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch");
    await waitFor(() => expect(chave).toBeEnabled());
    await userEvent.click(chave);
    await waitFor(() => expect(chave).toHaveAttribute("data-fase", "erro"));
    expect(chave).toHaveAttribute("aria-checked", "false");
    await userEvent.click(chave);
    await waitFor(() => expect(puts(f)).toHaveLength(2));
    expect(JSON.parse(String(puts(f)[1][1]?.body))).toEqual({ ligado: true });
  });

  it("sem resposta do daemon (fetch rejeitado, ex.: CORS de daemon antigo) explica em português e sugere reiniciar", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_u: string, init?: RequestInit) => {
        if (init?.method === "PUT") throw new TypeError("Failed to fetch");
        return json({ ligado: false, rodando: false, erro: "" });
      }),
    );
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch");
    await waitFor(() => expect(chave).toBeEnabled());
    await userEvent.click(chave);
    await waitFor(() => expect(chave).toHaveAttribute("data-fase", "erro"));
    expect(chave.getAttribute("title")).toMatch(/Não consegui falar com o daemon.*reinicie o podiumd/);
    expect(chave.getAttribute("title")).not.toMatch(/Failed to fetch/);
  });

  it("texto para iniciante: diz o que faz, quando usar e o que não faz", async () => {
    daemon({ ligado: false, rodando: false, erro: "" });
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch", { name: "Tela acesa: desligada" });
    const dica = chave.getAttribute("title") ?? "";
    expect(dica).toMatch(/Impede a tela do Mac de apagar/);
    expect(dica).toMatch(/Ligue quando/);
    expect(dica).toMatch(/Não impede o Mac de dormir se você fechar a tampa/);
    expect(dica).not.toMatch(/caffeinate/i);
  });

  it("daemon antigo sem a rota (404): chave indisponível, sem erro vermelho", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => json({ error: { code: "not_found", message: "rota inexistente" } }, 404)));
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch", { name: "Tela acesa: indisponível" });
    expect(chave).toBeDisabled();
    expect(chave).toHaveAttribute("title", expect.stringContaining("reinicie o podiumd"));
  });
});
