import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Agora, AgoraFilha } from "@contrato/types";
import { CartaoAgora } from "./CartaoAgora";

afterEach(cleanup);
const filha = (p: Partial<AgoraFilha> = {}): AgoraFilha => ({ id: "f1", title: "PLANO 12 - Login", status: "ativa", concluida: false, encerrada: false, rodando_s: 600, ...p });
const agora = (...filhas: AgoraFilha[]): Agora => ({ session_id: "m", gerado_em: "2026-12-02T10:00:00Z", filhas });

describe("CartaoAgora", () => {
  it("mostra etapa, itens x/y, PR, CI e a estimativa", () => {
    render(<CartaoAgora agora={agora(filha({ etapa: "Rodando testes", itens_feitos: 3, itens_total: 5, pr: "#42", ci: "verde", estimativa: { mediana_s: 600, faixa_min_s: 420, faixa_max_s: 900, base: 8, restante_s: 120 } }))} onPerguntar={vi.fn()} onFechar={vi.fn()} />);
    const f = screen.getByTestId("agora-filha");
    expect(within(f).getByText("PLANO 12 - Login")).toBeTruthy();
    expect(within(f).getByText("Etapa: Rodando testes")).toBeTruthy();
    expect(within(f).getByTestId("agora-itens").textContent).toBe("3/5 itens");
    expect(within(f).getByText("PR #42")).toBeTruthy();
    expect(within(f).getByText("CI verde")).toBeTruthy();
    expect(within(f).getByTestId("agora-estimativa").textContent).toContain("7–15 min (base: 8 planos parecidos); faltam ~2 min");
  });

  it("sem plano e sem histórico: nada de itens nem de número de estimativa; CI que falhou aparece", () => {
    render(<CartaoAgora agora={agora(filha({ itens_total: 0, ci: "falhou", parada_ha_s: 300 }))} onPerguntar={vi.fn()} onFechar={vi.fn()} />);
    expect(screen.queryByTestId("agora-itens")).toBeNull();
    expect(screen.queryByTestId("agora-estimativa")).toBeNull();
    expect(screen.getByText("CI falhou").getAttribute("data-ci")).toBe("falhou");
    expect(screen.getByText("parada há 5 min")).toBeTruthy();
  });

  it("'Perguntar à orquestradora' e 'Fechar' chamam os callbacks", async () => {
    const onPerguntar = vi.fn();
    const onFechar = vi.fn();
    render(<CartaoAgora agora={agora(filha())} onPerguntar={onPerguntar} onFechar={onFechar} />);
    await userEvent.click(screen.getByRole("button", { name: "Perguntar à orquestradora" }));
    await userEvent.click(screen.getByRole("button", { name: "Fechar o cartão Agora" }));
    expect(onPerguntar).toHaveBeenCalledTimes(1);
    expect(onFechar).toHaveBeenCalledTimes(1);
    expect(screen.getByText(/Enter de novo para enviar mesmo assim/)).toBeTruthy();
  });
});
