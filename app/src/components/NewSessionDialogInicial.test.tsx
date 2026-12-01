import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { conta, sess } from "@/test/fixtures";
import { limparContas } from "@/lib/accountsCache";
import { NewSessionDialog, type InicialNovaSessao } from "./NewSessionDialog";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };
const inicial: InicialNovaSessao = { account: "principal", agent: "claude", model: "claude-opus-5-5", effort: "high", folder: "/home/g/Projetos/x", modo: "terminal" };
let posts: Record<string, unknown>[];

beforeEach(() => {
  limparContas();
  posts = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.endsWith("/v1/accounts")) return new Response(JSON.stringify({ items: [conta({ id: "principal", name: "principal" })] }), { status: 200 });
      if (u.includes("/v1/fs/complete")) {
        const p = new URL(u).searchParams.get("path") ?? "";
        return new Response(JSON.stringify({ dir: p, prefix: "", items: [], truncated: false, valid: true, resolved: p }), { status: 200 });
      }
      posts.push(JSON.parse(String(init?.body)));
      return new Response(JSON.stringify(sess({ account: "principal" })), { status: 201 });
    }),
  );
});
afterEach(() => vi.unstubAllGlobals());

describe("NewSessionDialog — inicial (plano 13)", () => {
  it("abre no último passo com o botão de criar focado, e criar envia as escolhas da origem sem conversa nem parent", async () => {
    const onCreated = vi.fn();
    render(<NewSessionDialog cfg={cfg} inicial={inicial} onCreated={onCreated} onClose={() => {}} />);
    const botao = await screen.findByRole("button", { name: "Abrir sessão" }, { timeout: 4000 });
    await vi.waitFor(() => expect(botao).toHaveFocus());
    expect((screen.getByRole("combobox", { name: /Pasta do projeto/ }) as HTMLInputElement).value).toBe("/home/g/Projetos/x");
    expect(screen.getByTestId("ns-resumo").textContent).toContain("principal");
    await userEvent.setup().keyboard("{Enter}");
    await vi.waitFor(() => expect(onCreated).toHaveBeenCalled());
    expect(posts[0]).toMatchObject({ account: "principal", agent: "claude", model: "claude-opus-5-5", effort: "high", folder: "/home/g/Projetos/x", mode: "terminal", title: "", parent_id: null, orchestrator: false });
    expect(posts[0]).not.toHaveProperty("budget_usd");
  }, 20000);

  it("modo chat não leva mode no corpo", async () => {
    render(<NewSessionDialog cfg={cfg} inicial={{ ...inicial, modo: "chat" }} onCreated={() => {}} onClose={() => {}} />);
    await userEvent.setup().click(await screen.findByRole("button", { name: "Abrir sessão" }));
    await vi.waitFor(() => expect(posts.length).toBe(1));
    expect(posts[0]).not.toHaveProperty("mode");
  });

  it("conta removida: fica no passo 1 sem conta escolhida e com aviso", async () => {
    render(<NewSessionDialog cfg={cfg} inicial={{ ...inicial, account: "sumiu" }} onCreated={() => {}} onClose={() => {}} />);
    expect(await screen.findByText(/não existe mais/)).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: /^principal/ })).toHaveAttribute("aria-checked", "false");
    expect(screen.getByRole("button", { name: "Continuar" })).toBeDisabled();
  });
});

describe("NewSessionDialog — passo 1 sem rolagem horizontal (plano 13)", () => {
  it("o fieldset das contas tem min-w-0 e a legenda quebra linha, mesmo com conta Codex de motivo longo (jsdom não mede layout: a prova visual é do dono)", async () => {
    const longa = conta({ id: "codex1", name: "codex1", provider: "openai", quota_reason: "stale" });
    limparContas();
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ items: [longa] }), { status: 200 })));
    const { container } = render(<NewSessionDialog cfg={cfg} onCreated={() => {}} onClose={() => {}} />);
    await screen.findByTestId("cota-motivo", {}, { timeout: 4000 });
    const fs = container.ownerDocument.querySelector('fieldset[data-passo="1"]') as HTMLElement;
    expect(screen.getByTestId("cota-motivo").textContent).toContain("janela que já virou");
    expect(fs.className).toContain("min-w-0");
    expect(fs.querySelector("legend")?.className).toContain("break-words");
    expect(container.ownerDocument.querySelector('[data-testid="modal-corpo"]')?.className).toContain("overflow-x-hidden");
  });
});
