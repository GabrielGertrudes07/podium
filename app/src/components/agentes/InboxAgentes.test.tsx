import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { FuncionarioDecisao, FuncionarioInboxItem } from "@contrato/types";
import { ApiError } from "@/lib/api";
import { InboxAgentes } from "./InboxAgentes";

// Fixtures escritas à mão no formato de daemon/internal/api/funcionarios_inbox.go.
const aprovacao = {
  id: "ap1", tipo: "estimativa_teto" as const, funcionario_id: "f1", funcionario_nome: "Conciliador", execucao_id: "ex1",
  motivo: "estimativa acima do teto", estado: "pendente" as const, estimativa_usd: 1.5, teto_usd: 1, criado_em: "2026-12-02T10:00:00Z", expira_em: "2026-12-03T10:00:00Z",
};
const itens: FuncionarioInboxItem[] = [
  { tipo: "aprovacao", funcionario_id: "f1", funcionario_nome: "Conciliador", execucao_id: "ex1", texto: "Pede aprovação para rodar", aprovacao },
  { tipo: "falha", funcionario_id: "f2", funcionario_nome: "Cobrador", execucao_id: "ex2", texto: "Falhou: timeout", quando: "2026-12-01T09:00:00Z" },
];

function monta(decidir: (id: string, d: "aprovar" | "recusar") => Promise<FuncionarioDecisao>, celular = false) {
  const onReload = vi.fn();
  render(<InboxAgentes itens={itens} carga="ok" api={{ decidirAprovacao: vi.fn(decidir) }} onReload={onReload} celular={celular} />);
  return onReload;
}

describe("InboxAgentes", () => {
  it("aprovar mostra o resultado devolvido pelo servidor e recarrega", async () => {
    const onReload = monta(async () => ({ aprovacao: { ...aprovacao, estado: "aprovado" }, execucao: { estado: "rodando" } as never, repetido: false }));
    await userEvent.click(screen.getByRole("button", { name: "Aprovar" }));
    expect(await screen.findByText("Aprovado: a execução está rodando.")).toBeInTheDocument();
    expect(onReload).toHaveBeenCalled();
  });

  it("recusar mostra que a execução ficou cancelada", async () => {
    monta(async () => ({ aprovacao: { ...aprovacao, estado: "recusado" }, execucao: { estado: "cancelada" } as never, repetido: false }));
    await userEvent.click(screen.getByRole("button", { name: "Recusar" }));
    expect(await screen.findByText("Recusado: a execução ficou cancelada.")).toBeInTheDocument();
  });

  it("pedido expirado (410) explica e não finge sucesso", async () => {
    monta(async () => { throw new ApiError(410, "expirado", "venceu"); });
    await userEvent.click(screen.getByRole("button", { name: "Aprovar" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("expirou sem decisão");
  });

  it("retomar sem saldo (422) mostra a mensagem do servidor e diz que o pedido fica", async () => {
    monta(async () => { throw new ApiError(422, "sem_saldo", "Sem saldo no mês."); });
    await userEvent.click(screen.getByRole("button", { name: "Aprovar" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Sem saldo no mês. O pedido continua na inbox.");
  });

  it("celular lê a inbox mas não decide: sem botões, com 'Decida no Mac'", () => {
    monta(async () => { throw new Error("não devia chamar"); }, true);
    expect(screen.queryByRole("button", { name: "Aprovar" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Recusar" })).toBeNull();
    expect(screen.getByText("Decida no Mac.")).toBeInTheDocument();
    expect(screen.getByText("Falhou: timeout")).toBeInTheDocument();
  });
});
