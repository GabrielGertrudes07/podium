import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { TrocaContaMenu } from "./TrocaContaMenu";

describe("plano 259: trocar de conta quando a cota acaba", () => {
  it("tem as três opções e grava a escolhida (sempre, nunca, perguntar)", async () => {
    for (const [nome, id] of [["Sempre", "sempre"], ["Nunca", "nunca"], ["Perguntar", "perguntar"]] as const) {
      const onEscolher = vi.fn();
      const { unmount } = render(<TrocaContaMenu vista={{ fase: "pronta", valor: id === "sempre" ? "nunca" : "sempre", erro: "" }} onEscolher={onEscolher} />);
      await userEvent.click(screen.getByRole("radio", { name: new RegExp(nome) }));
      expect(onEscolher).toHaveBeenCalledWith(id);
      unmount();
    }
    render(<TrocaContaMenu vista={{ fase: "pronta", valor: "perguntar", erro: "" }} onEscolher={vi.fn()} />);
    expect(screen.getAllByRole("radio")).toHaveLength(3);
  });

  it("mostra o estado em texto e marca a escolha gravada", () => {
    render(<TrocaContaMenu vista={{ fase: "pronta", valor: "sempre", erro: "" }} onEscolher={vi.fn()} />);
    expect(screen.getByTestId("pref-estado-troca-conta")).toHaveTextContent("Sempre");
    expect(screen.getByRole("radio", { name: /Sempre/ })).toHaveAttribute("aria-checked", "true");
  });

  it("nunca explica que só avisa que parou por cota", () => {
    render(<TrocaContaMenu vista={{ fase: "pronta", valor: "nunca", erro: "" }} onEscolher={vi.fn()} />);
    expect(screen.getByText(/Não troca nem pergunta: só avisa que a sessão parou por cota/, { selector: "span" })).toBeInTheDocument();
  });

  it("daemon antigo: indisponível e sem clique", () => {
    render(<TrocaContaMenu vista={{ fase: "indisponivel", valor: null, erro: "" }} onEscolher={vi.fn()} />);
    expect(screen.getByRole("radio", { name: /Sempre/ })).toBeDisabled();
  });
});
