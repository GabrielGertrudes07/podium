import { describe, expect, it, vi } from "vitest";
import { useState } from "react";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Modal, LARGURA_MODAL } from "./Modal";
import { expectLimitesDoModal } from "@/test/modal";
import { Button } from "./ui";

function Exemplo(p: { tamanho?: "sm" | "md" | "lg"; destrutivo?: boolean; bloqueado?: boolean; onClose?: () => void; icone?: "info" | "perigo" }) {
  return (
    <>
      <button>abridor</button>
      <Modal
        titulo="Título curto"
        descricao="Descrição curta"
        tamanho={p.tamanho}
        destrutivo={p.destrutivo}
        bloqueado={p.bloqueado}
        icone={p.icone}
        onClose={p.onClose ?? (() => {})}
        esquerda={<Button>Cancelar</Button>}
        direita={<Button variant={p.destrutivo ? "danger" : "primary"}>Confirmar</Button>}
      >
        <p>corpo</p>
        <input aria-label="campo" />
      </Modal>
    </>
  );
}

describe("Modal: limites de tamanho (plano 26, itens A/B)", () => {
  it("os tokens são 380 / 480 / 640 e o padrão é md (480)", () => {
    expect(LARGURA_MODAL).toEqual({ sm: 380, md: 480, lg: 640 });
    render(<Exemplo />);
    expectLimitesDoModal(screen.getByRole("dialog"), "md");
  });
  it.each(["sm", "md", "lg"] as const)("tamanho %s limita a largura a esse token e a altura a 80% da janela", (t) => {
    render(<Exemplo tamanho={t} />);
    const d = screen.getByRole("dialog");
    expect(d.className).toContain(`sm:max-w-[${LARGURA_MODAL[t]}px]`);
    expect(d.className).toContain("max-h-[80vh]");
    expectLimitesDoModal(d, t);
  });
  it("expectLimitesDoModal reprova um diálogo com outro limite (o teste pega o defeito)", () => {
    render(<div role="dialog" className="max-w-[560px]" />);
    expect(() => expectLimitesDoModal(screen.getByRole("dialog"), "md")).toThrow();
  });
});

describe("Modal: rolagem interna com cabeçalho e rodapé fixos (item A)", () => {
  it("só o corpo rola; título e rodapé ficam fora da área rolável", () => {
    render(<Exemplo />);
    const corpo = screen.getByTestId("modal-corpo");
    expect(corpo.className).toContain("overflow-y-auto");
    expect(corpo.className).toContain("min-h-0");
    expect(corpo).toContainElement(screen.getByText("corpo"));
    expect(corpo).not.toContainElement(screen.getByText("Título curto"));
    expect(corpo).not.toContainElement(screen.getByRole("button", { name: "Confirmar" }));
    expect(screen.getByRole("dialog").className).toContain("flex-col");
    expect(screen.getByRole("dialog").className).toContain("overflow-hidden");
  });
});

describe("Modal: teclado e foco (item B)", () => {
  it("Esc fecha; bloqueado não fecha", async () => {
    const fechar = vi.fn();
    const { unmount } = render(<Exemplo onClose={fechar} />);
    await userEvent.keyboard("{Escape}");
    expect(fechar).toHaveBeenCalledTimes(1);
    unmount();
    const fechar2 = vi.fn();
    render(<Exemplo onClose={fechar2} bloqueado />);
    await userEvent.keyboard("{Escape}");
    expect(fechar2).not.toHaveBeenCalled();
  });
  it("o foco fica preso: Tab no último volta ao primeiro e Shift+Tab no primeiro vai ao último", async () => {
    render(<Exemplo />);
    const confirmar = screen.getByRole("button", { name: "Confirmar" });
    confirmar.focus();
    await userEvent.tab();
    expect(screen.getByRole("textbox", { name: "campo" })).toHaveFocus(); // o primeiro alvo da caixa é o campo do corpo
    await userEvent.tab({ shift: true });
    expect(confirmar).toHaveFocus();
  });
  it("devolve o foco a quem abriu", async () => {
    function Pai() {
      const [aberto, setAberto] = useState(false);
      return (
        <>
          <button onClick={() => setAberto(true)}>abrir</button>
          {aberto && <Modal titulo="T" onClose={() => setAberto(false)} direita={<Button>ok</Button>}>x</Modal>}
        </>
      );
    }
    render(<Pai />);
    await userEvent.click(screen.getByRole("button", { name: "abrir" }));
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByRole("button", { name: "abrir" })).toHaveFocus();
  });
  it("tem nome acessível (título) e descrição", () => {
    render(<Exemplo />);
    expect(screen.getByRole("dialog", { name: "Título curto" })).toHaveAccessibleDescription("Descrição curta");
  });
});

describe("Modal: clique no fundo", () => {
  it("fecha nos não destrutivos", async () => {
    const fechar = vi.fn();
    render(<Exemplo onClose={fechar} />);
    await userEvent.click(screen.getByTestId("modal-fundo"));
    expect(fechar).toHaveBeenCalledTimes(1);
  });
  it("não fecha nos destrutivos nem enquanto bloqueado, e clicar dentro da caixa nunca fecha", async () => {
    const fechar = vi.fn();
    const { unmount } = render(<Exemplo onClose={fechar} destrutivo />);
    await userEvent.click(screen.getByTestId("modal-fundo"));
    expect(fechar).not.toHaveBeenCalled();
    unmount();
    render(<Exemplo onClose={fechar} bloqueado />);
    await userEvent.click(screen.getByTestId("modal-fundo"));
    await userEvent.click(screen.getByRole("dialog"));
    expect(fechar).not.toHaveBeenCalled();
  });
  it("sem backdrop-filter (o dono teve lag), com fundo escuro, borda e sombra forte", () => {
    render(<Exemplo />);
    const fundo = screen.getByTestId("modal-fundo");
    expect(fundo.className).not.toMatch(/backdrop/);
    expect(screen.getByRole("dialog").className).not.toMatch(/backdrop|blur/);
    // plano 280: foco na janela = fundo escuro, borda sutil e sombra forte (sem blur)
    expect(fundo.className).toContain("bg-black/65");
    expect(screen.getByRole("dialog").className).toContain("border-border");
    expect(screen.getByRole("dialog").className).toContain("shadow-[0_28px_80px");
  });
});

describe("Modal: rodapé, ícone e perigo", () => {
  it("secundário à esquerda e primário à direita, no rodapé", () => {
    render(<Exemplo />);
    const rodape = screen.getByTestId("modal-rodape");
    const [esq, dir] = [...rodape.children];
    expect(esq).toContainElement(screen.getByRole("button", { name: "Cancelar" }));
    expect(dir).toContainElement(screen.getByRole("button", { name: "Confirmar" }));
  });
  it("ícone por tipo: perigo em vermelho, info neutro; sem ícone por padrão", () => {
    const { unmount } = render(<Exemplo icone="perigo" />);
    expect(screen.getByTestId("modal-icone").className).toContain("text-err");
    unmount();
    render(<Exemplo icone="info" />);
    expect(screen.getByTestId("modal-icone").className).not.toContain("text-err");
  });
  it("vermelho só no botão destrutivo (variante danger)", () => {
    render(<Exemplo destrutivo />);
    expect(screen.getByRole("button", { name: "Confirmar" }).className).toContain("bg-err");
    expect(screen.getByRole("button", { name: "Cancelar" }).className).not.toContain("bg-err");
  });
});

describe("Modal: folha inferior no celular/estreito (item E)", () => {
  it("o fundo alinha embaixo, a caixa perde o raio de baixo e os botões têm alvo de 44 px", () => {
    render(<Exemplo />);
    expect(screen.getByTestId("modal-fundo").className).toContain("max-sm:items-end");
    const d = screen.getByRole("dialog");
    expect(d.className).toContain("max-sm:rounded-b-none");
    expect(d.className).toContain("max-sm:max-w-none");
    expect(d.className).toContain("max-sm:[&_button]:min-h-[44px]");
  });
});
