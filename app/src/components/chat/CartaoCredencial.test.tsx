import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRef, useState } from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { QueueItem } from "@contrato/types";
import { CredencialNoChat, PainelCredencial, PedidoDeCredencial } from "./CartaoCredencial";
import { Compositor, type CompositorHandle } from "./Compositor";

// O valor que nunca pode sobrar fora do corpo do POST /v1/credenciais.
const SEGREDO = "s3gr3d0-QUE-NAO-PODE-VAZAR-app";
const cfg = { addr: "http://127.0.0.1:1", token: "t" } as never;
const CAMINHO = "/Users/x/.config/credenciais/loja.env";

const item = (p: Partial<QueueItem> = {}): QueueItem =>
  ({ id: "q1", session_id: "s1", kind: "credencial", command: JSON.stringify({ servico: "loja", variaveis: ["LOJA_TOKEN"], motivo: "preciso <b>ler</b> pedidos" }), risk: "alto", preview: "", status: "pendente", reason: "", created_at: "2026-11-30T12:00:00Z", expires_at: null, decided_at: null, ...p }) as QueueItem;

const json = (corpo: unknown, status = 200) => new Response(JSON.stringify(corpo), { status, headers: { "content-type": "application/json" } });

/** Tudo onde o valor poderia sobrar no navegador: DOM (inclusive value dos campos), localStorage, sessionStorage, URL e console. */
function vazouEm(console_: ReturnType<typeof vi.spyOn>[]): string[] {
  const onde: string[] = [];
  if (document.body.innerHTML.includes(SEGREDO)) onde.push("DOM");
  if ([...document.querySelectorAll("input,textarea")].some((e) => (e as HTMLInputElement).value.includes(SEGREDO))) onde.push("valor de campo");
  for (const s of [localStorage, sessionStorage]) for (let i = 0; i < s.length; i++) if ((s.getItem(s.key(i)!) ?? "").includes(SEGREDO)) onde.push("storage");
  if (window.location.href.includes(SEGREDO)) onde.push("URL");
  if (console_.some((c) => JSON.stringify(c.mock.calls).includes(SEGREDO))) onde.push("console");
  return onde;
}

let consoles: ReturnType<typeof vi.spyOn>[] = [];
beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  consoles = (["log", "info", "warn", "error", "debug"] as const).map((m) => vi.spyOn(console, m));
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("cartão de credencial no chat (pedido do agente)", () => {
  it("campo de senha sem eco nem autocomplete; motivo do agente é texto puro", () => {
    render(<CredencialNoChat cfg={cfg} itens={[item()]} onDecidido={vi.fn()} />);
    const campo = screen.getByLabelText("Valor de LOJA_TOKEN") as HTMLInputElement;
    expect(campo.type).toBe("password");
    expect(campo.getAttribute("autocomplete")).toBe("off");
    expect(campo.getAttribute("name")).toBeNull(); // nada serializável num envio nativo
    expect(screen.getByTestId("credencial-motivo").textContent).toBe("preciso <b>ler</b> pedidos");
    expect(screen.getByTestId("credencial-motivo").querySelector("b")).toBeNull();
    expect(screen.getByRole("heading").textContent).toBe("Pede a credencial loja");
  });

  // Defeito: o valor ficava no DOM/estado depois de salvar, ou ia parar em storage, URL ou console.
  it("Salvar manda o valor só no POST /v1/credenciais e vira uma linha sem valor", async () => {
    const f = vi.fn(async () => json({ ok: true, caminho: CAMINHO, variaveis: ["LOJA_TOKEN"], pedido_status: "aprovado" }));
    vi.stubGlobal("fetch", f);
    const onDecidido = vi.fn();
    const { rerender } = render(<CredencialNoChat cfg={cfg} itens={[item()]} onDecidido={onDecidido} />);
    await userEvent.type(screen.getByLabelText("Valor de LOJA_TOKEN"), SEGREDO);
    await userEvent.click(screen.getByRole("button", { name: "Salvar" }));
    await waitFor(() => expect(screen.getByTestId("credencial-salva")).toBeTruthy());

    expect(f).toHaveBeenCalledTimes(1);
    const [url, init] = f.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("http://127.0.0.1:1/v1/credenciais");
    expect(JSON.parse(String(init.body))).toEqual({ servico: "loja", variaveis: { LOJA_TOKEN: SEGREDO }, pedido: "q1" });
    expect(screen.getByTestId("credencial-salva").textContent).toContain(`Credencial loja salva em ${CAMINHO} (variáveis: LOJA_TOKEN).`);
    expect(onDecidido).toHaveBeenCalledWith(expect.objectContaining({ id: "q1", status: "aprovado" }));
    // a fila tira o item dos pendentes: a linha continua no chat
    rerender(<CredencialNoChat cfg={cfg} itens={[]} onDecidido={onDecidido} />);
    expect(screen.getByTestId("credencial-salva")).toBeTruthy();
    expect(vazouEm(consoles)).toEqual([]);
  });

  // Plano 79: depois de salvar, o cartão inteiro ("Precisa de você" + título "Pede a credencial") ficava na tela para sempre, parecendo
  // ainda pendente. Agora só sobra a linha "salva em" (sem o casco de pendente) e ela some sozinha.
  it("depois de salvar o cartão pendente sai: sobra só a linha sem valor, que some sozinha", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => json({ ok: true, caminho: CAMINHO, variaveis: ["LOJA_TOKEN"], pedido_status: "aprovado" })));
    const { rerender } = render(<CredencialNoChat cfg={cfg} itens={[item()]} onDecidido={vi.fn()} />);
    await userEvent.type(screen.getByLabelText("Valor de LOJA_TOKEN"), SEGREDO);
    await userEvent.click(screen.getByRole("button", { name: "Salvar" }));
    await waitFor(() => expect(screen.getByTestId("credencial-salva")).toBeTruthy());
    expect(screen.queryByTestId("credencial-pendente")).toBeNull();
    expect(screen.queryByText("Precisa de você")).toBeNull();
    expect(screen.queryByTestId("form-credencial")).toBeNull();
    rerender(<CredencialNoChat cfg={cfg} itens={[]} onDecidido={vi.fn()} />);
    expect(screen.getByTestId("credencial-salva")).toBeTruthy();
    await waitFor(() => expect(screen.queryByTestId("credencial-no-chat")).toBeNull(), { timeout: 8000 });
  }, 12000);

  // Defeito: clique duplo mandava dois POSTs (o 2º daria 409 e um erro confuso).
  it("clique repetido não grava duas vezes", async () => {
    let solta: (r: Response) => void = () => {};
    const f = vi.fn(() => new Promise<Response>((r) => (solta = r)));
    vi.stubGlobal("fetch", f);
    render(<CredencialNoChat cfg={cfg} itens={[item()]} onDecidido={vi.fn()} />);
    await userEvent.type(screen.getByLabelText("Valor de LOJA_TOKEN"), SEGREDO);
    const salvar = screen.getByRole("button", { name: "Salvar" });
    salvar.click();
    salvar.click();
    salvar.click();
    expect(f).toHaveBeenCalledTimes(1);
    solta(json({ ok: true, caminho: CAMINHO, variaveis: ["LOJA_TOKEN"], pedido_status: "aprovado" }));
    await waitFor(() => expect(screen.getByTestId("credencial-salva")).toBeTruthy());
    expect(f).toHaveBeenCalledTimes(1);
  });

  // Defeito: com falha, o valor continuava no formulário (estado React) e o erro podia citá-lo.
  it("falha do daemon: erro no próprio cartão, sem o valor, e o campo é limpo", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => json({ code: "already_decided", message: "este pedido já foi fechado (expirado); nada foi gravado" }, 409)));
    render(<CredencialNoChat cfg={cfg} itens={[item()]} onDecidido={vi.fn()} />);
    await userEvent.type(screen.getByLabelText("Valor de LOJA_TOKEN"), SEGREDO);
    await userEvent.click(screen.getByRole("button", { name: "Salvar" }));
    await waitFor(() => expect(screen.getByTestId("credencial-erro")).toBeTruthy());
    expect(screen.getByTestId("credencial-erro").textContent).toContain("digite de novo");
    expect((screen.getByLabelText("Valor de LOJA_TOKEN") as HTMLInputElement).value).toBe("");
    expect(screen.getByRole("button", { name: "Salvar" })).toBeEnabled();
    expect(vazouEm(consoles)).toEqual([]);
  });

  it("valor vazio ou com quebra de linha é recusado antes de sair do app", async () => {
    const f = vi.fn();
    vi.stubGlobal("fetch", f);
    render(<CredencialNoChat cfg={cfg} itens={[item()]} onDecidido={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Salvar" }));
    expect(screen.getByTestId("credencial-erro").textContent).toBe("Preencha o valor de LOJA_TOKEN.");
    expect(f).not.toHaveBeenCalled();
  });

  it("Recusar nega o item uma vez, sem mandar valor", async () => {
    const f = vi.fn(async () => json(item({ status: "negado", reason: "dono" })));
    vi.stubGlobal("fetch", f);
    const onDecidido = vi.fn();
    render(<CredencialNoChat cfg={cfg} itens={[item()]} onDecidido={onDecidido} />);
    await userEvent.type(screen.getByLabelText("Valor de LOJA_TOKEN"), SEGREDO);
    await userEvent.click(screen.getByRole("button", { name: "Recusar" }));
    await waitFor(() => expect(onDecidido).toHaveBeenCalledTimes(1));
    const [url, init] = f.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toContain("/v1/queue/q1/decide");
    expect(JSON.parse(String(init.body))).toEqual({ decision: "negar" });
    expect(vazouEm(consoles)).toEqual([]);
  });

  it("no celular não há campo de valor: só recusar", () => {
    render(<CredencialNoChat cfg={cfg} itens={[item()]} onDecidido={vi.fn()} celular />);
    expect(screen.queryByLabelText("Valor de LOJA_TOKEN")).toBeNull();
    expect(screen.getByRole("button", { name: "Recusar" })).toBeTruthy();
  });

  it("pedido estragado (command fora do formato) não é interpretado: só recusar", () => {
    render(<PedidoDeCredencial item={item({ command: "<script>x</script>" })} salvar={vi.fn()} recusar={vi.fn()} onDecidido={vi.fn()} />);
    expect(screen.queryByTestId("form-credencial")).toBeNull();
    expect(screen.getByRole("button", { name: "Recusar" })).toBeTruthy();
  });
});

/** O mesmo arranjo do ChatView: cadeado do compositor abre o painel; ao salvar, a linha (sem valor) entra no rascunho. */
function ChatComCadeado() {
  const [aberto, setAberto] = useState(false);
  const ref = createRef<CompositorHandle>();
  return (
    <>
      {aberto && <PainelCredencial cfg={cfg} onFechar={() => setAberto(false)} onSalvo={(l) => { setAberto(false); ref.current?.inserirTexto(l); }} />}
      <Compositor ref={ref} session={{ id: "s1", agent: "claude", model: "claude-opus-5-5", effort: "high", folder: "/p" }} rodando={false} parando={false} fila={[]} onEnviar={vi.fn(async () => true)} onParar={vi.fn()} onCancelarFila={vi.fn()} copiar={vi.fn()} onCredencial={() => setAberto((v) => !v)} />
    </>
  );
}

describe("cadeado do compositor (credencial sem pedido do agente)", () => {
  it("sem onCredencial o cadeado não aparece", () => {
    render(<Compositor session={{ id: "s1", agent: "claude", model: "m", effort: "high", folder: "/p" }} rodando={false} parando={false} fila={[]} onEnviar={vi.fn()} onParar={vi.fn()} onCancelarFila={vi.fn()} copiar={vi.fn()} />);
    expect(screen.queryByTestId("botao-credencial")).toBeNull();
  });

  // Defeito: o valor ia para a caixa de texto do chat (e daí para o rascunho no localStorage e para a mensagem).
  it("salva pelo painel e só a linha sem valor entra no rascunho", async () => {
    const f = vi.fn(async () => json({ ok: true, caminho: "/h/.config/credenciais/meu-servico.env", variaveis: ["API_KEY", "API_SECRET"] }));
    vi.stubGlobal("fetch", f);
    const u = userEvent.setup();
    render(<ChatComCadeado />);
    await u.click(screen.getByTestId("botao-credencial"));
    await u.type(screen.getByLabelText("Serviço"), "meu-servico");
    await u.type(screen.getByLabelText("Nome da variável"), "api_key");
    await u.type(screen.getByLabelText("Valor de API_KEY"), SEGREDO);
    await u.click(screen.getByRole("button", { name: "+ outra variável" }));
    await u.type(screen.getAllByLabelText("Nome da variável")[1], "API_SECRET");
    await u.type(screen.getByLabelText("Valor de API_SECRET"), SEGREDO + "2");
    await u.click(screen.getByRole("button", { name: "Salvar" }));
    await waitFor(() => expect(screen.queryByTestId("painel-credencial")).toBeNull());

    expect(JSON.parse(String((f.mock.calls[0] as unknown as [string, RequestInit])[1].body))).toEqual({ servico: "meu-servico", variaveis: { API_KEY: SEGREDO, API_SECRET: SEGREDO + "2" } });
    const caixa = screen.getByRole("textbox", { name: "Mensagem para a sessão" }) as HTMLTextAreaElement;
    expect(caixa.value).toBe("Credencial meu-servico salva em /h/.config/credenciais/meu-servico.env (variáveis: API_KEY, API_SECRET).");
    await waitFor(() => expect(JSON.parse(localStorage.getItem("podium:rascunho:s1") ?? "{}").texto).toBe(caixa.value));
    expect(vazouEm(consoles)).toEqual([]);
  });

  it("serviço com barra (path traversal) é recusado antes de sair do app", async () => {
    const f = vi.fn();
    vi.stubGlobal("fetch", f);
    const u = userEvent.setup();
    render(<ChatComCadeado />);
    await u.click(screen.getByTestId("botao-credencial"));
    await u.type(screen.getByLabelText("Serviço"), "../fora");
    await u.type(screen.getByLabelText("Nome da variável"), "A");
    await u.type(screen.getByLabelText("Valor de A"), SEGREDO);
    await u.click(screen.getByRole("button", { name: "Salvar" }));
    expect(screen.getByTestId("credencial-erro").textContent).toContain("Serviço");
    expect(f).not.toHaveBeenCalled();
  });

  it("Cancelar fecha o painel sem mandar nada e sem tocar no rascunho", async () => {
    const f = vi.fn();
    vi.stubGlobal("fetch", f);
    const u = userEvent.setup();
    render(<ChatComCadeado />);
    await u.click(screen.getByTestId("botao-credencial"));
    await u.type(screen.getByLabelText("Valor de a variável"), SEGREDO);
    await u.click(screen.getByRole("button", { name: "Cancelar" }));
    expect(screen.queryByTestId("painel-credencial")).toBeNull();
    expect(f).not.toHaveBeenCalled();
    expect(vazouEm(consoles)).toEqual([]);
  });
});
