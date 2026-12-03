import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { conta } from "@/test/fixtures";
import { CotaDaConta } from "./CotaDaConta";

const agora = new Date("2026-11-28T14:00:00Z");

describe("CotaDaConta", () => {
  it("plano 80: leitura boa com 5 h sem reinício (null): barra em 0% e 'sem janela ativa', sem 'renova' nem 1970", () => {
    render(<CotaDaConta agora={agora} a={conta({ window_5h: { used_pct: 0, resets_at: null }, window_7d: { used_pct: 12, resets_at: "2026-12-01T12:00:00Z" } })} />);
    const [b5, b7] = screen.getAllByRole("meter");
    expect(b5.parentElement).toHaveTextContent("sem janela ativa");
    expect(b5.parentElement).not.toHaveTextContent("renova");
    expect(b7.parentElement).toHaveTextContent("renova");
    expect(document.body.textContent).not.toMatch(/1970|Invalid/);
  });

  it("plano 80: login_incomplete aparece com a ação de entrar de novo", () => {
    render(<CotaDaConta agora={agora} a={conta({ login: "logged_in", quota_status: "degradada", quota_reason: "login_incomplete" })} />);
    expect(screen.getByText(/login desta conta está incompleto/)).toBeInTheDocument();
  });

  it("plano 287: quem pede login (ação do dono) usa text-err; o motivo de cota usa o token de aviso, não o mesmo", () => {
    const { unmount } = render(<CotaDaConta agora={agora} a={conta({ login: "logged_in", quota_status: "degradada", quota_reason: "login_incomplete" })} />);
    expect(screen.getByText(/login desta conta está incompleto/).className).toContain("text-err");
    unmount();
    render(<CotaDaConta agora={agora} a={conta({ login: "logged_in", quota_status: "degradada", quota_reason: "renewing_login" })} />);
    const aviso = screen.getByText(/o Podium está renovando sozinho/);
    expect(aviso.className).toContain("text-aviso-texto");
    expect(aviso.className).not.toContain("text-err");
  });
});
