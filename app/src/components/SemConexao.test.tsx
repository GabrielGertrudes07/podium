import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { ConexaoContext } from "@/lib/conexao";
import { CartaoPlano } from "@/components/chat/CartaoDecisao";
import type { ChatAskEvent } from "@contrato/types";

describe("plano 237: decisão sem conexão", () => {
  it("Aprovar fica desabilitado com o motivo visível e não chama a API", () => {
    const decidir = vi.fn();
    const ask = { queue_id: "q1", plan: "# plano" } as unknown as ChatAskEvent;
    render(
      <ConexaoContext.Provider value={{ semConexao: true, ultimaAtualizacao: "12:30" }}>
        <CartaoPlano ask={ask} acoes={{ decidir } as never} />
      </ConexaoContext.Provider>,
    );
    expect(screen.getByRole("button", { name: "Aprovar" })).toBeDisabled();
    expect(screen.getByTestId("ask-erro")).toHaveTextContent(/Sem conexão/);
    screen.getByRole("button", { name: "Aprovar" }).click();
    expect(decidir).not.toHaveBeenCalled();
  });
});
