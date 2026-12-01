import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { PreferenciasPainel } from "./PreferenciasPainel";

type Props = Parameters<typeof PreferenciasPainel>[0];
const base = (): Props => ({
  tema: "sistema",
  onTema: vi.fn(),
  tela: { fase: "ligada", erro: "", ligado: true },
  onTela: vi.fn(),
  retomada: { fase: "desligada", erro: "" },
  onRetomada: vi.fn(),
  orquestracao: { fase: "pronta", modo: "ligada", erro: "" },
  onOrquestracao: vi.fn(),
});

beforeEach(() => localStorage.clear());

describe("painel Preferências (plano 79, A)", () => {
  it("fechado: um único botão com texto, sem chave nenhuma à vista", () => {
    render(<PreferenciasPainel {...base()} />);
    const b = screen.getByRole("button", { name: "Preferências" });
    expect(b).toHaveTextContent("Preferências");
    expect(b).toHaveAttribute("data-tour", "preferencias");
    expect(b).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("switch")).toBeNull();
    expect(screen.queryByRole("radio")).toBeNull();
  });

  it("aberto: cada preferência tem nome, uma linha de explicação e o estado em texto", async () => {
    render(<PreferenciasPainel {...base()} tema="escuro" />);
    await userEvent.click(screen.getByRole("button", { name: "Preferências" }));
    const painel = screen.getByRole("dialog", { name: "Preferências" });
    const esperado: Record<string, [string, string]> = {
      tema: ["Tema", "Escuro"],
      avisos: ["Avisos", "Avisos com som"],
      "tela-acesa": ["Tela acesa", "Ligada"],
      retomada: ["Retomada automática", "Desligada"],
      orquestracao: ["Orquestração automática", "Ligada"],
    };
    for (const [id, [titulo, estado]] of Object.entries(esperado)) {
      const sec = painel.querySelector<HTMLElement>(`[data-pref="${id}"]`)!;
      expect(sec, id).toBeTruthy();
      expect(within(sec).getByRole("heading", { name: titulo })).toBeInTheDocument();
      expect(within(sec).getByTestId(`pref-estado-${id}`)).toHaveTextContent(estado);
      expect(sec.querySelector("p")!.textContent!.length).toBeGreaterThan(20); // a linha que explica o que a chave faz
    }
  });

  it("escolher tema, ligar a retomada e desligar a tela acesa chamam os ajustes certos", async () => {
    const p = base();
    render(<PreferenciasPainel {...p} />);
    await userEvent.click(screen.getByRole("button", { name: "Preferências" }));
    await userEvent.click(screen.getByRole("radio", { name: "Claro" }));
    expect(p.onTema).toHaveBeenCalledWith("claro");
    await userEvent.click(screen.getByRole("switch", { name: "Retomada automática: desligada" }));
    expect(p.onRetomada).toHaveBeenCalledWith(true);
    await userEvent.click(screen.getByRole("switch", { name: "Tela acesa: ligada" }));
    expect(p.onTela).toHaveBeenCalledWith(false);
    await userEvent.click(screen.getByRole("radio", { name: /Perguntar antes/ }));
    expect(p.onOrquestracao).toHaveBeenCalledWith("perguntar");
  });

  it("Esc fecha e devolve o foco ao botão; clique fora também fecha", async () => {
    render(
      <div>
        <PreferenciasPainel {...base()} />
        <p>fora</p>
      </div>,
    );
    const b = screen.getByRole("button", { name: "Preferências" });
    await userEvent.click(b);
    expect(b).toHaveAttribute("aria-expanded", "true");
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(b).toHaveFocus();
    await userEvent.click(b);
    await userEvent.click(screen.getByText("fora"));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("erro em qualquer chave: o botão fechado avisa com ponto e texto para leitor de tela, e o painel mostra a causa", async () => {
    render(<PreferenciasPainel {...base()} tela={{ fase: "erro", erro: "sem permissão", ligado: true }} />);
    const b = screen.getByRole("button", { name: /Preferências/ });
    expect(within(b).getByTestId("ponto-erro")).toBeInTheDocument();
    expect(b).toHaveAccessibleName(/há um problema/);
    await userEvent.click(b);
    expect(screen.getByRole("alert")).toHaveTextContent("sem permissão");
  });

  it("sem erro, sem ponto", () => {
    render(<PreferenciasPainel {...base()} />);
    expect(screen.queryByTestId("ponto-erro")).toBeNull();
  });
});

describe("painel Preferências: via rápida (plano 78)", () => {
  it("com a via rápida, a seção aparece com o estado em texto e o clique chama o ajuste", async () => {
    const onViaRapida = vi.fn();
    render(<PreferenciasPainel {...base()} viaRapida={{ fase: "ligada", ligada: true, erro: "" }} onViaRapida={onViaRapida} />);
    await userEvent.click(screen.getByRole("button", { name: "Preferências" }));
    const sec = screen.getByRole("dialog", { name: "Preferências" }).querySelector<HTMLElement>('[data-pref="via-rapida"]')!;
    expect(within(sec).getByRole("heading", { name: "Via rápida para mudança pequena de app" })).toBeInTheDocument();
    expect(within(sec).getByTestId("pref-estado-via-rapida")).toHaveTextContent("Ligada");
    await userEvent.click(within(sec).getByRole("switch"));
    expect(onViaRapida).toHaveBeenCalledWith(false);
  });

  it("sem a via rápida (props ausentes) a seção não aparece", async () => {
    render(<PreferenciasPainel {...base()} />);
    await userEvent.click(screen.getByRole("button", { name: "Preferências" }));
    expect(screen.queryByRole("heading", { name: "Via rápida para mudança pequena de app" })).toBeNull();
  });
});
