import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { FakeWS } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { MobileShell } from "./MobileShell";

const cfg = { addr: "https://mac.tail1234.ts.net", token: "tok-disp" };

beforeEach(() => {
  FakeWS.reset();
  vi.stubGlobal("WebSocket", FakeWS);
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const u = String(url);
    if (u.includes("/v1/funcionarios/inbox")) {
      return json({ pendentes: 2, itens: [{ tipo: "alerta", funcionario_id: "f1", funcionario_nome: "Conciliador", texto: "Entregou com alerta" }] });
    }
    if (u.includes("/v1/cost/summary")) return json(summary());
    if (u.includes("/v1/queue")) return json({ items: [] });
    if (u.includes("/v1/sessions")) return json({ items: [] });
    return json({ error: { code: "not_found", message: "?" } }, 404);
  }));
});
afterEach(() => vi.unstubAllGlobals());

describe("MobileShell: agentes (plano 155)", () => {
  it("a aba mostra o selo com a contagem de pendentes e abre na inbox, sem botões de decidir", async () => {
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    expect(await screen.findByTestId("contagem-agentes")).toHaveTextContent("2");
    await userEvent.click(screen.getByRole("button", { name: /Agentes/ }));
    expect(await screen.findByText("Entregou com alerta")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Aprovar" })).toBeNull();
  });
});
