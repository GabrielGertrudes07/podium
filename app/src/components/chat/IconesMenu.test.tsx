import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { MODOS_PERMISSAO } from "./SeletorModelo";
import { ChipPermissoes } from "./SeletorModelo";
import { IconeModo, MedidorEsforco } from "./IconesMenu";
import { ESFORCOS_ORDEM } from "@/lib/modelos";
import userEvent from "@testing-library/user-event";

describe("ícones e cores dos menus (plano 18)", () => {
  it("cada modo de permissão tem ícone próprio no menu e rótulo acessível", async () => {
    render(<ChipPermissoes modo="plan" onTrocar={async () => {}} />);
    expect(screen.getByRole("button", { name: "Permissões: Plano" }).querySelector('[data-modo="plan"]')).not.toBeNull();
    await userEvent.click(screen.getByTestId("chip-permissoes"));
    const itens = screen.getAllByRole("menuitemradio");
    expect(itens).toHaveLength(MODOS_PERMISSAO.length);
    MODOS_PERMISSAO.forEach((m, i) => {
      expect(itens[i]!.textContent).toContain(m.rotulo);
      expect(itens[i]!.querySelector(`[data-modo="${m.id}"] svg`)).not.toBeNull();
    });
    expect(itens[4]!.querySelector(".text-err")).not.toBeNull(); // Bypass é o de alerta
  });

  it("o medidor reflete o nível do esforço (1 a 5)", () => {
    const { container } = render(
      <>
        {ESFORCOS_ORDEM.map((n) => <MedidorEsforco key={n} nivel={n} />)}
      </>,
    );
    expect(Array.from(container.querySelectorAll("[data-nivel]")).map((e) => e.getAttribute("data-nivel"))).toEqual(["1", "2", "3", "4", "5"]);
  });

  it("modo desconhecido cai no escudo neutro", () => {
    const { container } = render(<IconeModo modo="dontAsk" />);
    expect(container.querySelector('[data-modo="dontAsk"] svg')).not.toBeNull();
  });
});
