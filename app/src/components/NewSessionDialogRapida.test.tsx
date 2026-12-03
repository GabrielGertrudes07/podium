import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Account } from "@contrato/types";
import { conta, sess } from "@/test/fixtures";
import { limparContas } from "@/lib/accountsCache";
import { contaPreEscolhida, pastasRecentes } from "@/lib/novaSessao";
import { NewSessionDialog } from "./NewSessionDialog";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };
let contas: Account[];
let posts: Record<string, unknown>[];

beforeEach(() => {
  limparContas();
  posts = [];
  contas = [conta({ id: "a", name: "conta-a" }), conta({ id: "b", name: "conta-b" })];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.endsWith("/v1/accounts")) return new Response(JSON.stringify({ items: contas }), { status: 200 });
      if (u.includes("/v1/fs/complete")) {
        const p = new URL(u).searchParams.get("path") ?? "";
        return new Response(JSON.stringify({ dir: p, prefix: "", items: [], truncated: false, valid: true, resolved: p.replace("~", "/home/g") }), { status: 200 });
      }
      posts.push(JSON.parse(String(init?.body)));
      return new Response(JSON.stringify(sess({ account: "a" })), { status: 201 });
    }),
  );
});
afterEach(() => vi.unstubAllGlobals());

const s = (id: string, folder: string, updated_at: string, account = "a") => sess({ id, folder, updated_at, account });
const pasta = () => screen.getByRole("combobox", { name: /Pasta do projeto/ }) as HTMLInputElement;

describe("pastasRecentes", () => {
  it("até 5, mais recente primeiro, sem repetir nem '~' nem vazio", () => {
    const lista = [
      s("1", "/p/um", "2026-12-01T10:00:00Z"),
      s("2", "/p/dois/", "2026-12-01T12:00:00Z"),
      s("3", "/p/um", "2026-12-01T11:00:00Z"),
      s("4", "~", "2026-12-01T13:00:00Z"),
      s("5", "", "2026-12-01T14:00:00Z"),
      s("6", "/p/tres", "2026-11-30T10:00:00Z"),
      s("7", "/p/quatro", "2026-11-29T10:00:00Z"),
      s("8", "/p/cinco", "2026-11-28T10:00:00Z"),
      s("9", "/p/seis", "2026-11-27T10:00:00Z"),
    ];
    expect(pastasRecentes(lista)).toEqual(["/p/dois", "/p/um", "/p/tres", "/p/quatro", "/p/cinco"]);
  });
});

describe("contaPreEscolhida", () => {
  const esgotada = (id: string) => conta({ id, name: id, window_5h: { used_pct: 100, resets_at: "2026-12-02T20:00:00Z" } });
  it("a da sessão mais recente", () => {
    const c = [conta({ id: "a", name: "a" }), conta({ id: "b", name: "b" })];
    expect(contaPreEscolhida(c, [s("1", "/x", "2026-12-01T10:00:00Z", "a"), s("2", "/y", "2026-12-01T11:00:00Z", "b")])).toBe("b");
  });
  it("última esgotada: a com mais cota", () => {
    const c = [conta({ id: "a", name: "a", window_5h: { used_pct: 60, resets_at: "2026-12-02T20:00:00Z" }, window_7d: { used_pct: 60, resets_at: "2026-12-05T20:00:00Z" } }), esgotada("b"), conta({ id: "c", name: "c", window_5h: { used_pct: 10, resets_at: "2026-12-02T20:00:00Z" }, window_7d: { used_pct: 5, resets_at: "2026-12-05T20:00:00Z" } })];
    expect(contaPreEscolhida(c, [s("1", "/y", "2026-12-01T11:00:00Z", "b")])).toBe("c");
  });
});

describe("NewSessionDialog — nova sessão rápida (plano 238)", () => {
  it("conta da sessão mais recente já vem escolhida e a pasta recente preenche o campo com um clique", async () => {
    const sessoes = [s("1", "/home/g/Projetos/velha", "2026-12-01T10:00:00Z", "a"), s("2", "/home/g/Projetos/nova", "2026-12-01T12:00:00Z", "b")];
    const u = userEvent.setup();
    render(<NewSessionDialog cfg={cfg} sessoes={sessoes} onCreated={() => {}} onClose={() => {}} />);
    const radio = await screen.findByRole("radio", { name: /^conta-b/ });
    await waitFor(() => expect(radio).toHaveAttribute("aria-checked", "true"));
    expect(screen.getByRole("button", { name: "Continuar" })).toBeEnabled();
    await u.click(screen.getByRole("button", { name: "Continuar" }));
    await u.click(await screen.findByRole("button", { name: "Continuar" }));
    const recentes = await screen.findByTestId("ns-recentes");
    expect(recentes.querySelectorAll("button")).toHaveLength(2);
    expect(pasta().value).toBe(""); // nunca ~ silencioso
    expect(screen.getByRole("button", { name: "Abrir sessão" })).toBeDisabled();
    await u.click(screen.getByRole("button", { name: "nova" }));
    expect(pasta().value).toBe("/home/g/Projetos/nova");
    await u.click(screen.getByRole("button", { name: "Abrir sessão" }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]).toMatchObject({ account: "b", folder: "/home/g/Projetos/nova" });
  });

  it("com uma conta só pula o passo 1 (cai no passo 2, com a conta escolhida)", async () => {
    contas = [conta({ id: "a", name: "conta-a" })];
    render(<NewSessionDialog cfg={cfg} sessoes={[]} onCreated={() => {}} onClose={() => {}} />);
    expect(await screen.findByLabelText("Modelo")).toBeInTheDocument();
    expect(screen.queryByRole("radio", { name: /^conta-a/ })).toBeNull();
  });

  it("escolher ~ pede confirmação antes de criar; 'Escolher outra pasta' não cria", async () => {
    const u = userEvent.setup();
    render(<NewSessionDialog cfg={cfg} sessoes={[]} onCreated={() => {}} onClose={() => {}} />);
    await u.click(await screen.findByRole("button", { name: "Continuar" }));
    await u.click(await screen.findByRole("button", { name: "Continuar" }));
    expect(screen.queryByTestId("ns-recentes")).toBeNull();
    await u.type(pasta(), "~/");
    await u.click(screen.getByRole("button", { name: "Abrir sessão" }));
    expect(await screen.findByText(/O agente verá todos os seus arquivos/)).toBeInTheDocument();
    expect(posts).toHaveLength(0);
    await u.click(screen.getByRole("button", { name: "Escolher outra pasta" }));
    expect(screen.queryByText(/O agente verá todos os seus arquivos/)).toBeNull();
    await u.click(screen.getByRole("button", { name: "Abrir sessão" }));
    await u.click(await screen.findByRole("button", { name: "Abrir em ~ mesmo assim" }));
    await waitFor(() => expect(posts).toHaveLength(1));
  });
});
