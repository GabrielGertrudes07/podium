import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ReinicioAutoMenu } from "./ReinicioAutoMenu";
import { FaixaDreno } from "./FaixaDreno";
import { PreferenciasPainel } from "./PreferenciasPainel";

describe("plano 75: reiniciar sozinho com dreno", () => {
  it("a opção Com dreno existe, explica o que faz e grava 'dreno'", async () => {
    const onEscolher = vi.fn();
    render(<ReinicioAutoMenu vista={{ fase: "pronta", valor: "perguntar", erro: "" }} onEscolher={onEscolher} />);
    expect(screen.getByTestId("pref-estado-reinicio")).toHaveTextContent("Perguntar");
    expect(screen.getByText(/segura turnos novos e reinicia quando os atuais terminarem \(até 15 min\)/i, { selector: "span" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("radio", { name: /Com dreno/ }));
    expect(onEscolher).toHaveBeenCalledWith("dreno");
  });

  it("estado em texto: dreno escolhido aparece marcado", () => {
    render(<ReinicioAutoMenu vista={{ fase: "pronta", valor: "dreno", erro: "" }} onEscolher={vi.fn()} />);
    expect(screen.getByTestId("pref-estado-reinicio")).toHaveTextContent("Com dreno");
    expect(screen.getByRole("radio", { name: /Com dreno/ })).toHaveAttribute("aria-checked", "true");
  });

  it("daemon antigo: indisponível e sem clique", () => {
    render(<ReinicioAutoMenu vista={{ fase: "indisponivel", valor: null, erro: "" }} onEscolher={vi.fn()} />);
    expect(screen.getByRole("radio", { name: /Com dreno/ })).toBeDisabled();
  });

  it("aparece no painel Preferências só quando recebe a vista", async () => {
    const base = {
      tema: "sistema" as const,
      onTema: vi.fn(),
      tela: { fase: "ligada" as const, erro: "", ligado: true },
      onTela: vi.fn(),
      retomada: { fase: "desligada" as const, erro: "" },
      onRetomada: vi.fn(),
      orquestracao: { fase: "pronta" as const, modo: "ligada" as const, erro: "" },
      onOrquestracao: vi.fn(),
    };
    const { unmount } = render(<PreferenciasPainel {...base} />);
    await userEvent.click(screen.getByRole("button", { name: "Preferências" }));
    expect(screen.queryByText("Reiniciar sozinho depois de instalar")).toBeNull();
    unmount();
    render(<PreferenciasPainel {...base} reinicio={{ fase: "pronta", valor: "dreno", erro: "" }} onReinicio={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Preferências" }));
    expect(screen.getByText("Reiniciar sozinho depois de instalar")).toBeInTheDocument();
  });

  it("faixa de dreno mostra a fila; sem dreno não aparece", () => {
    const st = { version: "v", restart_pending: true, restart_blocked: true, idle_minutes: 10 };
    const { rerender } = render(<FaixaDreno status={st} />);
    expect(screen.queryByTestId("faixa-dreno")).toBeNull();
    rerender(<FaixaDreno status={{ ...st, dreno: { desde: "2026-12-01T10:00:00Z", teto_em: "2026-12-01T10:15:00Z", fila: 2 } }} />);
    expect(screen.getByTestId("faixa-dreno")).toHaveTextContent("Reiniciando quando os turnos terminarem (2 na fila)");
  });
});
