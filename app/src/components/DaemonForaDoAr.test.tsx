import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { COMANDO_LIGAR, DaemonForaDoAr } from "./DaemonForaDoAr";

describe("Daemon fora do ar", () => {
  it("mostra como ligar (launchctl e instalador) em vez de pedir endereço e token", () => {
    render(<DaemonForaDoAr cfg={null} onTentar={vi.fn()} onSave={vi.fn()} />);
    expect(screen.getByText(COMANDO_LIGAR)).toBeInTheDocument();
    expect(COMANDO_LIGAR).toContain("launchctl bootstrap gui/$(id -u)");
    expect(COMANDO_LIGAR).toContain("com.podium.podiumd.plist");
    expect(screen.getByText("scripts/instalar.sh")).toBeInTheDocument();
    expect(screen.getByText("Modo manual (avançado)").closest("details")).not.toHaveAttribute("open"); // formulário escondido
  });

  it("Tentar de novo chama a releitura; o modo manual continua salvando endereço e token", async () => {
    const onTentar = vi.fn();
    const onSave = vi.fn();
    render(<DaemonForaDoAr cfg={{ addr: "http://127.0.0.1:7420", token: "" }} onTentar={onTentar} onSave={onSave} />);
    await userEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    expect(onTentar).toHaveBeenCalled();
    await userEvent.click(screen.getByText("Modo manual (avançado)"));
    await userEvent.type(screen.getByLabelText("Token"), "segredo");
    await userEvent.click(screen.getByRole("button", { name: "Conectar" }));
    expect(onSave).toHaveBeenCalledWith({ addr: "http://127.0.0.1:7420", token: "segredo" });
  });
});
