import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Tour } from "./Tour";
import type { PassoTour } from "@/lib/tour";

const passos: PassoTour[] = [
  { alvo: "um", titulo: "Primeiro", texto: "Texto do primeiro passo." },
  { alvo: "fora", titulo: "Fora da tela", texto: "Este elemento não existe." },
  { alvo: "dois", titulo: "Segundo", texto: "Texto do segundo passo." },
  { alvo: "tres", titulo: "Terceiro", texto: "Texto do terceiro passo." },
];

function pagina() {
  return render(
    <div>
      <button data-tour="um">botão um</button>
      <button data-tour="dois">botão dois</button>
      <button data-tour="tres">botão três</button>
    </div>,
  );
}

describe("Tour (plano 74)", () => {
  it("mostra o balão do primeiro passo com contagem só dos passos que têm elemento na tela", async () => {
    pagina();
    const onFechar = vi.fn();
    render(<Tour passos={passos} onFechar={onFechar} />);
    const balao = await screen.findByRole("dialog", { name: "Primeiro" });
    expect(balao).toHaveTextContent("Passo 1 de 3");
    expect(balao).toHaveTextContent("Texto do primeiro passo.");
    expect(screen.getByTestId("tour-destaque")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Próximo" })).toHaveFocus();
    expect(screen.queryByRole("button", { name: "Voltar" })).not.toBeInTheDocument();
  });

  it("Próximo e Voltar andam pelos passos; o último vira Concluir e fecha como 'concluiu'", async () => {
    pagina();
    const onFechar = vi.fn();
    const u = userEvent.setup();
    render(<Tour passos={passos} onFechar={onFechar} />);
    await screen.findByRole("dialog", { name: "Primeiro" });
    await u.click(screen.getByRole("button", { name: "Próximo" }));
    expect(screen.getByRole("dialog", { name: "Segundo" })).toHaveTextContent("Passo 2 de 3");
    await u.click(screen.getByRole("button", { name: "Voltar" }));
    expect(screen.getByRole("dialog", { name: "Primeiro" })).toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Próximo" }));
    await u.click(screen.getByRole("button", { name: "Próximo" }));
    expect(screen.getByRole("dialog", { name: "Terceiro" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Pular tour" })).not.toBeInTheDocument();
    expect(onFechar).not.toHaveBeenCalled();
    await u.click(screen.getByRole("button", { name: "Concluir" }));
    expect(onFechar).toHaveBeenCalledExactlyOnceWith("concluiu");
  });

  it("Pular tour e Esc fecham como 'pulou' no meio do caminho", async () => {
    pagina();
    const onFechar = vi.fn();
    const u = userEvent.setup();
    const { unmount } = render(<Tour passos={passos} onFechar={onFechar} />);
    await screen.findByRole("dialog");
    await u.click(screen.getByRole("button", { name: "Pular tour" }));
    expect(onFechar).toHaveBeenLastCalledWith("pulou");
    unmount();
    onFechar.mockClear();
    render(<Tour passos={passos} onFechar={onFechar} />);
    await screen.findByRole("dialog");
    await u.keyboard("{Escape}");
    expect(onFechar).toHaveBeenCalledExactlyOnceWith("pulou");
  });

  it("setas avançam e voltam; as teclas não chegam aos atalhos do app por baixo", async () => {
    pagina();
    const atalho = vi.fn();
    window.addEventListener("keydown", atalho);
    const u = userEvent.setup();
    render(<Tour passos={passos} onFechar={vi.fn()} />);
    await screen.findByRole("dialog", { name: "Primeiro" });
    await u.keyboard("{ArrowRight}");
    expect(screen.getByRole("dialog", { name: "Segundo" })).toBeInTheDocument();
    await u.keyboard("{ArrowLeft}");
    expect(screen.getByRole("dialog", { name: "Primeiro" })).toBeInTheDocument();
    fireEvent.keyDown(document.body, { key: " " });
    fireEvent.keyDown(document.body, { key: "k", ctrlKey: true }); // a paleta também fica de fora
    expect(atalho).not.toHaveBeenCalled();
    window.removeEventListener("keydown", atalho);
  });

  it("Tab fica dentro do balão", async () => {
    pagina();
    const u = userEvent.setup();
    render(<Tour passos={passos} onFechar={vi.fn()} />);
    await screen.findByRole("dialog");
    // primeiro passo: Pular tour, Próximo (sem Voltar); o foco começa em Próximo (último) e Tab volta ao primeiro
    await u.tab();
    expect(screen.getByRole("button", { name: "Pular tour" })).toHaveFocus();
    await u.tab({ shift: true });
    expect(screen.getByRole("button", { name: "Próximo" })).toHaveFocus();
  });

  it("sem nenhum alvo na tela, fecha sozinho em vez de escurecer a tela", async () => {
    const onFechar = vi.fn();
    render(<Tour passos={passos} onFechar={onFechar} />);
    await vi.waitFor(() => expect(onFechar).toHaveBeenCalledExactlyOnceWith("pulou"));
    expect(screen.queryByTestId("tour")).not.toBeInTheDocument();
  });

  it("animações reduzidas: destaque e balão sem transição", async () => {
    pagina();
    document.documentElement.setAttribute("data-animacoes", "reduzidas");
    render(<Tour passos={passos} onFechar={vi.fn()} />);
    const destaque = await screen.findByTestId("tour-destaque");
    expect(destaque.className).not.toMatch(/transition/);
    expect(screen.getByTestId("tour-balao").className).not.toMatch(/transition/);
  });

  it("animações ligadas: o destaque desliza entre os passos (só top/left/width/height)", async () => {
    pagina();
    document.documentElement.setAttribute("data-animacoes", "ligadas");
    render(<Tour passos={passos} onFechar={vi.fn()} />);
    const destaque = await screen.findByTestId("tour-destaque");
    expect(destaque.className).toMatch(/transition-\[top,left,width,height\]/);
  });

  it("clique na camada escura não fecha nem aciona a interface por baixo", async () => {
    const abaixo = vi.fn();
    render(
      <div>
        <button data-tour="um" onClick={abaixo}>
          por baixo
        </button>
      </div>,
    );
    const onFechar = vi.fn();
    render(<Tour passos={[passos[0]!]} onFechar={onFechar} />);
    await screen.findByRole("dialog");
    fireEvent.mouseDown(screen.getByTestId("tour"));
    fireEvent.click(screen.getByTestId("tour").firstElementChild!);
    expect(onFechar).not.toHaveBeenCalled();
    expect(abaixo).not.toHaveBeenCalled();
  });
});
