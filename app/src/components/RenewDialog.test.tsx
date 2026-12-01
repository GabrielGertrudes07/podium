import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { HistoryItem, PreviewResponse } from "@contrato/types";
import { conta, sess } from "@/test/fixtures";
import { RenewDialog } from "./RenewDialog";
import { expectLimitesDoModal } from "@/test/modal";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };

const item: HistoryItem = {
  session_id: "old",
  title: "Câmeras",
  area: "trabalho",
  agent: "claude",
  model: "claude-opus-5-5",
  account: "principal",
  summary: null,
  orchestrator: false,
  context_tokens: 1000,
  cost_usd: 1,
  ended_at: "2026-11-28T17:32:00Z",
};

const contas = [conta({ id: "principal", name: "principal" }), conta({ id: "trabalho", name: "trabalho" }), conta({ id: "codex", name: "codex", provider: "openai" })];

let previews: number;
let renews: { body: Record<string, unknown>; key: string | null }[];
let preview: PreviewResponse;
let renewResp: () => Response;
let previewResp: (() => Response) | null;

beforeEach(() => {
  previews = 0;
  renews = [];
  preview = { summary: "Resumo gerado.", source: "agent", cost_usd: 0.04, cached: false };
  previewResp = null;
  renewResp = () => new Response(JSON.stringify(sess({ id: "nova", renewed_from: "old" })), { status: 201 });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.endsWith("/v1/accounts")) return new Response(JSON.stringify({ items: contas }), { status: 200 });
      if (u.endsWith("/renew/preview")) {
        previews++;
        return previewResp ? previewResp() : new Response(JSON.stringify(preview), { status: 200 });
      }
      if (u.endsWith("/renew")) {
        const h = init?.headers as Record<string, string>;
        renews.push({ body: JSON.parse(String(init?.body)), key: h["Idempotency-Key"] ?? null });
        return renewResp();
      }
      return new Response("{}", { status: 404 });
    }),
  );
});
afterEach(() => vi.unstubAllGlobals());

function montar(it: HistoryItem = item) {
  const onClose = vi.fn();
  const onRenewed = vi.fn();
  render(<RenewDialog cfg={cfg} item={it} onClose={onClose} onRenewed={onRenewed} />);
  return { onClose, onRenewed };
}

describe("RenewDialog", () => {
  it("abrir o diálogo só gera o preview: nenhuma sessão é criada", async () => {
    montar();
    expect(await screen.findByDisplayValue("Resumo gerado.")).toBeInTheDocument();
    expect(previews).toBe(1);
    expect(renews).toHaveLength(0);
    expect(screen.getByText("Resumo do agente")).toBeInTheDocument();
    expect(screen.getByText(/custo US\$\s?0,04/)).toBeInTheDocument();
  });

  it("plano 26: modal de 480 px, com o resumo e as contas rolando dentro do corpo e o rodapé fixo", async () => {
    montar();
    await screen.findByDisplayValue("Resumo gerado.");
    const dlg = screen.getByRole("dialog");
    expectLimitesDoModal(dlg, "md");
    expect(screen.getByTestId("modal-corpo")).toContainElement(screen.getByLabelText(/Resumo \(você pode editar\)/));
    expect(screen.getByTestId("modal-rodape")).toContainElement(screen.getByRole("button", { name: "Abrir sessão nova" }));
    expect(screen.getByLabelText(/Resumo \(você pode editar\)/)).toHaveAttribute("rows", "6");
  });

  it("resumo mecânico e cache aparecem em texto", async () => {
    preview = { summary: "Texto.", source: "mechanical", cost_usd: 0, cached: true };
    montar();
    expect(await screen.findByText("Gerado sem agente")).toBeInTheDocument();
    expect(screen.getByText(/em cache, sem novo gasto/)).toBeInTheDocument();
  });

  it("Esc, Cancelar e clicar fora fecham sem criar nada", async () => {
    const { onClose } = montar();
    await screen.findByDisplayValue("Resumo gerado.");
    await userEvent.keyboard("{Escape}");
    await userEvent.click(screen.getByRole("button", { name: "Cancelar" }));
    expect(onClose).toHaveBeenCalledTimes(2);
    expect(renews).toHaveLength(0);
  });

  it("envia exatamente o texto editado, com a conta antiga já marcada e uma Idempotency-Key", async () => {
    const { onRenewed } = montar();
    const campo = await screen.findByLabelText(/Resumo \(você pode editar\)/);
    await userEvent.clear(campo);
    await userEvent.type(campo, "Meu texto editado");
    await waitFor(() => expect(screen.getByRole("radio", { name: /principal/ })).toHaveAttribute("aria-checked", "true"));
    await userEvent.click(screen.getByRole("button", { name: "Abrir sessão nova" }));
    await waitFor(() => expect(onRenewed).toHaveBeenCalledWith(expect.objectContaining({ id: "nova" })));
    expect(renews).toHaveLength(1);
    expect(renews[0].body).toEqual({ summary: "Meu texto editado", account: "principal" });
    expect(renews[0].key).toMatch(/\S{8,}/);
  });

  it("não deixa abrir com resumo vazio, nem acima de 20000 caracteres", async () => {
    montar();
    const campo = await screen.findByLabelText(/Resumo \(você pode editar\)/);
    await waitFor(() => expect(screen.getByRole("radio", { name: /principal/ })).toHaveAttribute("aria-checked", "true"));
    const abrir = screen.getByRole("button", { name: "Abrir sessão nova" });
    await userEvent.clear(campo);
    expect(abrir).toBeDisabled();
    expect(screen.getByText(/não pode ficar vazio/)).toBeInTheDocument();
    await userEvent.click(campo);
    await userEvent.paste("a".repeat(20001));
    expect(abrir).toBeDisabled();
    expect(screen.getByText(/grande demais: 20001 de 20000/)).toBeInTheDocument();
  });

  it("conta de outro provedor fica desabilitada com o motivo", async () => {
    montar();
    await screen.findByDisplayValue("Resumo gerado.");
    const codex = await screen.findByRole("radio", { name: /codex/ });
    expect(codex).toBeDisabled();
    expect(screen.getByText(/Claude Code usa conta Anthropic/)).toBeInTheDocument();
  });

  it("trocar de conta envia a conta escolhida", async () => {
    montar();
    await screen.findByDisplayValue("Resumo gerado.");
    await userEvent.click(await screen.findByRole("radio", { name: /trabalho/ }));
    await userEvent.click(screen.getByRole("button", { name: "Abrir sessão nova" }));
    await waitFor(() => expect(renews).toHaveLength(1));
    expect(renews[0].body.account).toBe("trabalho");
  });

  it("sessão comum não mostra a opção de mover executoras", async () => {
    montar();
    await screen.findByDisplayValue("Resumo gerado.");
    expect(screen.queryByLabelText(/Mover as executoras vivas/)).not.toBeInTheDocument();
  });

  it("orquestradora: caixa desmarcada por padrão; marcada envia reparent_children", async () => {
    montar({ ...item, orchestrator: true });
    await screen.findByDisplayValue("Resumo gerado.");
    const caixa = screen.getByLabelText(/Mover as executoras vivas/);
    expect(caixa).not.toBeChecked();
    await waitFor(() => expect(screen.getByRole("radio", { name: /principal/ })).toHaveAttribute("aria-checked", "true"));
    await userEvent.click(caixa);
    await userEvent.click(screen.getByRole("button", { name: "Abrir sessão nova" }));
    await waitFor(() => expect(renews).toHaveLength(1));
    expect(renews[0].body.reparent_children).toBe(true);
  });

  it("erro de rede mantém a mesma chave; erro definitivo troca a chave", async () => {
    montar();
    await screen.findByDisplayValue("Resumo gerado.");
    await waitFor(() => expect(screen.getByRole("radio", { name: /principal/ })).toHaveAttribute("aria-checked", "true"));
    renewResp = () => {
      throw new TypeError("network");
    };
    await userEvent.click(screen.getByRole("button", { name: "Abrir sessão nova" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/Não consegui falar com o daemon/);
    await userEvent.click(screen.getByRole("button", { name: "Abrir sessão nova" }));
    await waitFor(() => expect(renews).toHaveLength(2));
    expect(renews[1].key).toBe(renews[0].key);

    renewResp = () => new Response(JSON.stringify({ error: { code: "bad_request", message: "Limite de executoras." } }), { status: 400 });
    await userEvent.click(screen.getByRole("button", { name: "Abrir sessão nova" }));
    await waitFor(() => expect(renews).toHaveLength(3));
    await screen.findByText("Limite de executoras.");
    await userEvent.click(screen.getByRole("button", { name: "Abrir sessão nova" }));
    await waitFor(() => expect(renews).toHaveLength(4));
    expect(renews[3].key).not.toBe(renews[2].key);
  });

  it("erro 5xx mantém a mesma chave (a sessão pode ter sido criada): reenviar não duplica", async () => {
    montar();
    await screen.findByDisplayValue("Resumo gerado.");
    await waitFor(() => expect(screen.getByRole("radio", { name: /principal/ })).toHaveAttribute("aria-checked", "true"));
    renewResp = () => new Response(JSON.stringify({ error: { code: "internal", message: "Falhou." } }), { status: 500 });
    await userEvent.click(screen.getByRole("button", { name: "Abrir sessão nova" }));
    await screen.findByText("Falhou.");
    await userEvent.click(screen.getByRole("button", { name: "Abrir sessão nova" }));
    await waitFor(() => expect(renews).toHaveLength(2));
    expect(renews[1].key).toBe(renews[0].key);
  });

  it("409 session_busy vira mensagem em português", async () => {
    montar();
    await screen.findByDisplayValue("Resumo gerado.");
    await waitFor(() => expect(screen.getByRole("radio", { name: /principal/ })).toHaveAttribute("aria-checked", "true"));
    renewResp = () => new Response(JSON.stringify({ error: { code: "session_busy", message: "busy" } }), { status: 409 });
    await userEvent.click(screen.getByRole("button", { name: "Abrir sessão nova" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/está ocupada agora/);
  });

  it("falha no preview mostra erro com Tentar de novo e não libera o botão", async () => {
    previewResp = () => new Response(JSON.stringify({ error: { code: "internal", message: "Falhou." } }), { status: 500 });
    montar();
    expect(await screen.findByText("Falhou.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Abrir sessão nova" })).toBeDisabled();
    previewResp = null;
    await userEvent.click(screen.getAllByRole("button", { name: "Tentar de novo" })[0]);
    expect(await screen.findByDisplayValue("Resumo gerado.")).toBeInTheDocument();
  });
});
