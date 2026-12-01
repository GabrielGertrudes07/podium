import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { TituloEditavel } from "./TituloEditavel";

function Caso({ onSalvar, valor = "Revisão pós-Core" }: { onSalvar: (t: string) => void; valor?: string }) {
  const [editando, setEditando] = useState(false);
  return (
    <TituloEditavel
      valor={valor}
      editando={editando}
      onEditar={() => setEditando(true)}
      onSalvar={(t) => {
        setEditando(false);
        onSalvar(t);
      }}
      onCancelar={() => setEditando(false)}
    />
  );
}

describe("TituloEditavel (plano 19, item A)", () => {
  it("duplo clique abre o campo com o título selecionado", async () => {
    render(<Caso onSalvar={() => {}} />);
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    await userEvent.dblClick(screen.getByText("Revisão pós-Core"));
    const campo = screen.getByRole("textbox", { name: "Novo título" }) as HTMLInputElement;
    expect(campo).toHaveFocus();
    expect(campo.value).toBe("Revisão pós-Core");
    expect(campo.selectionStart).toBe(0);
    expect(campo.selectionEnd).toBe("Revisão pós-Core".length);
  });

  it("Enter salva o texto sem espaços nas pontas e fecha o campo", async () => {
    const onSalvar = vi.fn();
    render(<Caso onSalvar={onSalvar} />);
    await userEvent.dblClick(screen.getByText("Revisão pós-Core"));
    await userEvent.keyboard("  Plano 19 pronto {Enter}");
    expect(onSalvar).toHaveBeenCalledExactlyOnceWith("Plano 19 pronto");
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  });

  it("Esc cancela: nada é salvo, nem ao perder o foco depois", async () => {
    const onSalvar = vi.fn();
    render(<Caso onSalvar={onSalvar} />);
    await userEvent.dblClick(screen.getByText("Revisão pós-Core"));
    await userEvent.keyboard("outro nome{Escape}");
    expect(onSalvar).not.toHaveBeenCalled();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.getByText("Revisão pós-Core")).toBeInTheDocument();
  });

  it("vazio (ou só espaços) não salva: o campo continua aberto e avisa o motivo", async () => {
    const onSalvar = vi.fn();
    render(<Caso onSalvar={onSalvar} />);
    await userEvent.dblClick(screen.getByText("Revisão pós-Core"));
    await userEvent.keyboard("{Control>}a{/Control}{Backspace}   {Enter}");
    expect(onSalvar).not.toHaveBeenCalled();
    const campo = screen.getByRole("textbox", { name: "Novo título" });
    expect(campo).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByRole("alert")).toHaveTextContent("O título não pode ficar vazio.");
  });

  it("Enter sem mudar o texto fecha sem chamar a API", async () => {
    const onSalvar = vi.fn();
    render(<Caso onSalvar={onSalvar} />);
    await userEvent.dblClick(screen.getByText("Revisão pós-Core"));
    await userEvent.keyboard("{Enter}");
    expect(onSalvar).not.toHaveBeenCalled();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  });

  it("perder o foco com texto novo e válido salva", async () => {
    const onSalvar = vi.fn();
    render(
      <>
        <Caso onSalvar={onSalvar} />
        <button type="button">fora</button>
      </>,
    );
    await userEvent.dblClick(screen.getByText("Revisão pós-Core"));
    await userEvent.keyboard("Nome novo");
    await userEvent.click(screen.getByRole("button", { name: "fora" }));
    expect(onSalvar).toHaveBeenCalledExactlyOnceWith("Nome novo");
  });

  it("limita a 200 caracteres, como a API", async () => {
    render(<Caso onSalvar={() => {}} />);
    await userEvent.dblClick(screen.getByText("Revisão pós-Core"));
    expect(screen.getByRole("textbox", { name: "Novo título" })).toHaveAttribute("maxlength", "200");
  });
});

describe("TituloEditavel — sem título (plano 13)", () => {
  it("mostra Novo chat em muted e, ao editar, o campo começa vazio", () => {
    const { rerender } = render(<TituloEditavel valor="" editando={false} onEditar={() => {}} onSalvar={vi.fn()} onCancelar={() => {}} />);
    const t = screen.getByText("Novo chat");
    expect(t.className).toContain("text-muted-foreground");
    rerender(<TituloEditavel valor="" editando onEditar={() => {}} onSalvar={vi.fn()} onCancelar={() => {}} />);
    expect((screen.getByLabelText("Novo título") as HTMLInputElement).value).toBe("");
  });
  it("título real não fica muted", () => {
    render(<TituloEditavel valor="Meu chat" editando={false} onEditar={() => {}} onSalvar={vi.fn()} onCancelar={() => {}} />);
    expect(screen.getByText("Meu chat").className).not.toContain("text-muted-foreground");
  });
});
