import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { DiffArquivo, DiffSessao } from "@contrato/types";
import { sess } from "@/test/fixtures";
import { DiffView } from "./DiffView";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };
const resumo = (a: Partial<DiffArquivo>): DiffArquivo => ({ caminho: "a.go", status: "modificado", binario: false, adicoes: 1, remocoes: 1, ...a });
const completo = (arquivos: DiffArquivo[], extra: Partial<DiffSessao> = {}): DiffSessao => ({ base: "origin/main", arquivos, total: arquivos.length, truncado: false, nao_rastreados: 0, ...extra });
const linhasA: DiffArquivo = resumo({
  linhas: [
    { t: "@", texto: "@@ -1,2 +1,2 @@", a: 0, b: 0 },
    { t: " ", texto: "um", a: 1, b: 1 },
    { t: "-", texto: "dois", a: 2, b: 0 },
    { t: "+", texto: "DOIS", a: 0, b: 2 },
  ],
});

let chamadas: { method: string; url: string; body: string | null }[];
let rotas: (url: string, method: string) => Response;

beforeEach(() => {
  chamadas = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      chamadas.push({ method, url: String(url), body: init?.body ? String(init.body) : null });
      return rotas(String(url), method);
    }),
  );
});
afterEach(() => vi.unstubAllGlobals());

const json = (c: unknown, status = 200) => new Response(JSON.stringify(c), { status });

describe("DiffView", () => {
  it("comenta linhas e envia todos numa mensagem só por POST /input", async () => {
    const lista = completo([resumo({}), resumo({ caminho: "b.ts", adicoes: 1, remocoes: 0 })]);
    const b: DiffArquivo = resumo({ caminho: "b.ts", remocoes: 0, linhas: [{ t: "@", texto: "@@ -0,0 +1 @@", a: 0, b: 0 }, { t: "+", texto: "novo", a: 0, b: 1 }] });
    rotas = (url, method) => {
      if (method === "POST") return json({ accepted: true }, 202);
      if (url.includes("arquivo=a.go")) return json(completo([linhasA]));
      if (url.includes("arquivo=b.ts")) return json(completo([b]));
      return json(lista);
    };
    const onClose = vi.fn();
    const u = userEvent.setup();
    render(<DiffView cfg={cfg} session={sess({ id: "s1" })} onClose={onClose} />);

    await u.click(await screen.findByRole("button", { name: "Comentar a.go:2" }));
    await u.type(screen.getByRole("textbox", { name: /Comentário em a.go:2/ }), "use outro nome");
    await u.click(screen.getByRole("button", { name: "Salvar" }));
    expect(screen.getByTestId("diff-comentario")).toHaveTextContent("use outro nome");

    await u.click(screen.getByRole("button", { name: "Próximo arquivo" }));
    await u.click(await screen.findByRole("button", { name: "Comentar b.ts:1" }));
    await u.type(screen.getByRole("textbox"), "falta teste");
    await u.keyboard("{Meta>}{Enter}{/Meta}"); // Cmd+Enter dentro da caixa só guarda
    expect(chamadas.filter((c) => c.method === "POST")).toHaveLength(0);

    await u.click(screen.getByTestId("diff-enviar"));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    const posts = chamadas.filter((c) => c.method === "POST");
    expect(posts).toHaveLength(1);
    expect(posts[0]!.url).toContain("/v1/sessions/s1/input");
    const texto = JSON.parse(posts[0]!.body!).text as string;
    expect(texto).toContain("2 comentários");
    expect(texto).toContain("a.go:2\n> DOIS\nuse outro nome");
    expect(texto).toContain("b.ts:1\n> novo\nfalta teste");
  });

  it("segredo, binário e arquivo grande mostram aviso e nem pedem as linhas", async () => {
    rotas = () => json(completo([resumo({ caminho: ".env", omitido: "segredo" }), resumo({ caminho: "i.png", binario: true }), resumo({ caminho: "g.txt", omitido: "grande" })]));
    const u = userEvent.setup();
    render(<DiffView cfg={cfg} session={sess({ id: "s1" })} onClose={() => {}} />);
    expect(await screen.findByTestId("diff-aviso")).toHaveTextContent(/segredo/i);
    await u.selectOptions(screen.getByTestId("diff-arquivos"), "1");
    expect(screen.getByTestId("diff-aviso")).toHaveTextContent(/binário/i);
    await u.selectOptions(screen.getByTestId("diff-arquivos"), "2");
    expect(screen.getByTestId("diff-aviso")).toHaveTextContent(/grande demais/i);
    expect(chamadas.some((c) => c.url.includes("arquivo="))).toBe(false);
    expect(screen.queryByTestId("diff-bloco")).toBeNull();
  });

  it("o bloco do diff rola na horizontal e o resto não", async () => {
    rotas = (url) => json(url.includes("arquivo=") ? completo([linhasA]) : completo([resumo({})]));
    render(<DiffView cfg={cfg} session={sess({ id: "s1" })} onClose={() => {}} />);
    const bloco = await screen.findByTestId("diff-bloco");
    expect(bloco.className).toContain("overflow-x-auto");
    expect(screen.getByTestId("modal-corpo").className).toContain("overflow-x-hidden");
  });

  it("diff truncado avisa, vazio avisa e erro de envio mantém os comentários", async () => {
    rotas = (url, method) => {
      if (method === "POST") return json({ error: { code: "session_ended", message: "a sessão está encerrada" } }, 409);
      return json(url.includes("arquivo=") ? completo([linhasA]) : completo([resumo({})], { truncado: true, total: 500 }));
    };
    const u = userEvent.setup();
    render(<DiffView cfg={cfg} session={sess({ id: "s1" })} onClose={() => {}} />);
    expect(await screen.findByTestId("diff-truncado")).toHaveTextContent("500 arquivos");
    await u.click(await screen.findByRole("button", { name: "Comentar a.go:1" }));
    await u.type(screen.getByRole("textbox"), "x");
    await u.click(screen.getByRole("button", { name: "Salvar" }));
    await u.click(screen.getByTestId("diff-enviar"));
    expect(await screen.findByRole("alert")).toHaveTextContent(/encerrada/);
    expect(within(screen.getByTestId("diff-view")).getByTestId("diff-comentario")).toHaveTextContent("x");
  });

  it("sem mudanças mostra o estado vazio", async () => {
    rotas = () => json(completo([]));
    render(<DiffView cfg={cfg} session={sess({ id: "s1" })} onClose={() => {}} />);
    expect(await screen.findByTestId("diff-vazio")).toHaveTextContent("origin/main");
  });
});
