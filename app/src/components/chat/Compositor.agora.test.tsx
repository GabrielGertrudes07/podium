import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ComponentProps } from "react";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Agora } from "@contrato/types";
import { Compositor } from "./Compositor";
import { CHIP } from "@/lib/chat/chips";

const session = { id: "mae", agent: "claude" as const, model: "claude-opus-5-5", effort: "high" as const, folder: "/p/proj" };
const comFilha: Agora = { session_id: "mae", gerado_em: "2026-12-02T10:00:00Z", filhas: [{ id: "f1", title: "PLANO 1 - X", status: "ativa", concluida: false, encerrada: false, rodando_s: 60 }] };
const semFilha: Agora = { session_id: "mae", gerado_em: "2026-12-02T10:00:00Z", filhas: [] };

function props(p: Partial<ComponentProps<typeof Compositor>> = {}) {
  return { session, rodando: false, parando: false, fila: [], onEnviar: vi.fn(async () => true), onParar: vi.fn(), copiar: vi.fn(), ...p } as ComponentProps<typeof Compositor>;
}
const caixa = () => screen.getByRole("textbox", { name: "Mensagem para a sessão" }) as HTMLTextAreaElement;
beforeEach(() => localStorage.clear());
afterEach(cleanup);

describe("Compositor: cartão Agora (plano 177)", () => {
  it("pergunta de andamento com filhas mostra o cartão, mantém o texto e não envia", async () => {
    const u = userEvent.setup();
    const p = props({ agora: vi.fn(async () => comFilha) });
    render(<Compositor {...p} />);
    await u.type(caixa(), "iai?{Enter}");
    expect(await screen.findByTestId("cartao-agora")).toBeTruthy();
    expect(p.onEnviar).not.toHaveBeenCalled();
    expect(caixa().value).toBe("iai?");
  });

  it("Enter de novo envia mesmo assim e o cartão some", async () => {
    const u = userEvent.setup();
    const p = props({ agora: vi.fn(async () => comFilha) });
    render(<Compositor {...p} />);
    await u.type(caixa(), "iai?{Enter}");
    await screen.findByTestId("cartao-agora");
    await u.type(caixa(), "{Enter}");
    await waitFor(() => expect(p.onEnviar).toHaveBeenCalledWith("iai?", []));
    expect(screen.queryByTestId("cartao-agora")).toBeNull();
    expect((p.agora as ReturnType<typeof vi.fn>).mock.calls.length).toBe(1);
  });

  it("'Perguntar à orquestradora' envia o texto", async () => {
    const u = userEvent.setup();
    const p = props({ agora: vi.fn(async () => comFilha) });
    render(<Compositor {...p} />);
    await u.type(caixa(), "falta muito?{Enter}");
    await u.click(await screen.findByRole("button", { name: "Perguntar à orquestradora" }));
    await waitFor(() => expect(p.onEnviar).toHaveBeenCalledWith("falta muito?", []));
  });

  it("editar o texto fecha o cartão", async () => {
    const u = userEvent.setup();
    render(<Compositor {...props({ agora: vi.fn(async () => comFilha) })} />);
    await u.type(caixa(), "iai?{Enter}");
    await screen.findByTestId("cartao-agora");
    await u.type(caixa(), " e o PR");
    expect(screen.queryByTestId("cartao-agora")).toBeNull();
  });

  it("sem filhas, falha da API ou pedido real: envia normal, sem cartão", async () => {
    const u = userEvent.setup();
    const sem = props({ agora: vi.fn(async () => semFilha) });
    const { unmount } = render(<Compositor {...sem} />);
    await u.type(caixa(), "iai?{Enter}");
    await waitFor(() => expect(sem.onEnviar).toHaveBeenCalledWith("iai?", []));
    unmount();
    localStorage.clear();
    const falha = props({ agora: vi.fn(async () => { throw new Error("daemon fora"); }) });
    const r2 = render(<Compositor {...falha} />);
    await u.type(caixa(), "acabou?{Enter}");
    await waitFor(() => expect(falha.onEnviar).toHaveBeenCalledWith("acabou?", []));
    r2.unmount();
    localStorage.clear();
    const real = props({ agora: vi.fn(async () => comFilha) });
    render(<Compositor {...real} />);
    await u.type(caixa(), "corrige o login e me avisa{Enter}");
    await waitFor(() => expect(real.onEnviar).toHaveBeenCalled());
    expect(real.agora).not.toHaveBeenCalled();
  });

  it("sem a prop agora (sessão comum) a pergunta vai direto", async () => {
    const u = userEvent.setup();
    const p = props();
    render(<Compositor {...p} />);
    await u.type(caixa(), "iai?{Enter}");
    await waitFor(() => expect(p.onEnviar).toHaveBeenCalledWith("iai?", []));
  });
});

describe("Compositor: chips de resposta (plano 177)", () => {
  it("só com o campo vazio; toque envia, segurar edita", async () => {
    const u = userEvent.setup();
    const p = props({ chips: [CHIP.continua, CHIP.mergeia] });
    render(<Compositor {...p} />);
    await u.click(screen.getByRole("button", { name: "Mergeia" }));
    expect(p.onEnviar).toHaveBeenCalledWith("Mergeia", []);
    await u.type(caixa(), "algo");
    expect(screen.queryByTestId("chips-resposta")).toBeNull();
  });

  it("Shift+clique coloca a frase no campo sem enviar", async () => {
    const u = userEvent.setup();
    const p = props({ chips: [CHIP.continua] });
    render(<Compositor {...p} />);
    await u.keyboard("{Shift>}");
    await u.click(screen.getByRole("button", { name: "Continua" }));
    await u.keyboard("{/Shift}");
    expect(caixa().value).toBe("Continua");
    expect(p.onEnviar).not.toHaveBeenCalled();
  });
});
