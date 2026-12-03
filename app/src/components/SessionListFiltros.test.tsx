import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { sess } from "@/test/fixtures";
import { groupRoots, indexSessions } from "@/lib/sessions";
import { SessionList } from "./SessionList";

const a = sess({ title: "Trab Trabalho", area: "trabalho", account: "trabalho" });
const b = sess({ title: "Trab Principal", area: "trabalho", account: "principal" });
const c = sess({ title: "Pess Principal", area: "pessoal", account: "principal" });
const map = indexSessions([a, b, c]);

describe("filtro de conta", () => {
  it("groupRoots filtra só por conta (a área não é mais critério)", () => {
    expect(groupRoots(map, "principal").flatMap((x) => x.sessions.map((s) => s.title)).sort()).toEqual(["Pess Principal", "Trab Principal"]);
    expect(groupRoots(map, "trabalho").flatMap((x) => x.sessions)).toHaveLength(1);
  });

  it("sem filtro nem rótulo de área: nada de Pessoal/Trabalho na lista (plano 70)", () => {
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    expect(screen.queryByRole("combobox", { name: "Filtrar por área" })).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: /^(Pessoal|Trabalho)$/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("region", { name: /^(Pessoal|Trabalho)$/ })).not.toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: /Trab|Pess/ }).length).toBeGreaterThanOrEqual(3);
  });

  it("o filtro de conta vem das sessões abertas", async () => {
    const u = userEvent.setup();
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    await u.selectOptions(screen.getByRole("combobox", { name: "Filtrar por conta" }), "principal");
    expect(screen.queryByText("Trab Trabalho")).not.toBeInTheDocument();
    expect(screen.getByText("Trab Principal")).toBeInTheDocument();
    expect(screen.getByText("Pess Principal")).toBeInTheDocument();
  });

  it("conta sem resultado mostra o texto do filtro e 'Limpar filtros' devolve tudo", async () => {
    const u = userEvent.setup();
    const so = indexSessions([a]);
    localStorage.setItem("podium.filtro.conta", "principal");
    render(<SessionList map={so} selectedId={null} onSelect={() => {}} />);
    expect(screen.getByText("Nenhuma sessão · conta principal.")).toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Limpar filtros" }));
    expect(screen.getByText("Trab Trabalho")).toBeInTheDocument();
  });

  it("o filtro de conta fica lembrado só no cliente (localStorage) e volta ao remontar", async () => {
    const u = userEvent.setup();
    const { unmount } = render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    await u.selectOptions(screen.getByRole("combobox", { name: "Filtrar por conta" }), "trabalho");
    unmount();
    render(<SessionList map={map} selectedId={null} onSelect={() => {}} />);
    expect(screen.getByRole("combobox", { name: "Filtrar por conta" })).toHaveValue("trabalho");
    expect(screen.queryByText("Trab Principal")).not.toBeInTheDocument();
  });

  it("o filtro é uma linha só, mesmo com 6 contas, sem campo de busca (item F)", () => {
    const seis = indexSessions(["a", "b", "c", "d", "e", "f"].map((c) => sess({ title: `S ${c}`, account: c })));
    render(<SessionList map={seis} selectedId={null} onSelect={() => {}} />);
    const bloco = screen.getByTestId("filtros");
    expect(bloco).toHaveClass("flex-none");
    expect(bloco).not.toHaveClass("flex-wrap");
    expect(bloco.children).toHaveLength(1);
    expect(bloco.className).toMatch(/sr-only/); // plano 172: os filtros ficam atrás do ícone "Filtros da lista"
    expect(bloco.children[0].className).toMatch(/\bmin-w-0\b/);
    expect(screen.queryByRole("searchbox")).not.toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "Filtrar por conta" }).querySelectorAll("option")).toHaveLength(7);
  });
});
