import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Account } from "@contrato/types";
import { conta } from "@/test/fixtures";
import { limparContas } from "@/lib/accountsCache";
import { NewSessionDialog } from "./NewSessionDialog";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };

function servir(items: Account[]) {
  limparContas();
  vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ items }), { status: 200 })));
}
afterEach(() => vi.unstubAllGlobals());

// Plano 53: o aviso de "nenhuma conta" não manda mais rodar um comando de importação e reiniciar o daemon; leva à aba Contas.
describe("Nova sessão sem conta", () => {
  it("a mensagem vira um botão que fecha o diálogo e abre a aba Contas", async () => {
    servir([]);
    const onClose = vi.fn();
    const onIrParaContas = vi.fn();
    render(<NewSessionDialog cfg={cfg} onCreated={vi.fn()} onClose={onClose} onIrParaContas={onIrParaContas} />);
    const botao = await screen.findByRole("button", { name: "Cadastre uma na aba Contas" });
    expect(screen.queryByText(/podiumd accounts/)).not.toBeInTheDocument();
    expect(screen.queryByText(/reinicie o daemon/)).not.toBeInTheDocument();
    await userEvent.setup().click(botao);
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(onIrParaContas).toHaveBeenCalledTimes(1);
  });
});

describe("Nova sessão: o agente vem da conta (plano 70)", () => {
  async function passoDoAgente(contas: Account[], escolha: RegExp) {
    servir(contas);
    render(<NewSessionDialog cfg={cfg} onCreated={vi.fn()} onClose={vi.fn()} />);
    const u = userEvent.setup();
    await u.click(await screen.findByRole("radio", { name: escolha }));
    await u.click(screen.getByRole("button", { name: "Continuar" }));
    return screen.findByTestId("ns-agente");
  }

  it("conta Claude: o agente é Claude Code e não há seletor nem Codex", async () => {
    const agente = await passoDoAgente([conta({ id: "principal", name: "principal" })], /^principal/);
    expect(agente).toHaveTextContent("Claude Code");
    expect(screen.queryByRole("radiogroup", { name: "Agente" })).not.toBeInTheDocument();
    expect(screen.queryByRole("radio", { name: /Codex/ })).not.toBeInTheDocument();
  });

  it("com conta Codex cadastrada, escolher a conta Claude continua sem seletor de agente", async () => {
    const agente = await passoDoAgente([conta({ id: "principal", name: "principal" }), conta({ id: "cx", name: "cx", provider: "openai" })], /^principal/);
    expect(agente).toHaveTextContent("Claude Code");
    expect(screen.queryByRole("radiogroup", { name: "Agente" })).not.toBeInTheDocument();
  });

  it("escolher a conta Codex mostra Codex", async () => {
    const agente = await passoDoAgente([conta({ id: "principal", name: "principal" }), conta({ id: "cx", name: "cx", provider: "openai" })], /^cx/);
    expect(agente).toHaveTextContent("Codex");
  });
});
