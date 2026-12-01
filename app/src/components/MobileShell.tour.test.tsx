// Plano 74: o tour no celular (PWA): passos adaptados, uma vez por aparelho, refazer pela tela Aparelho.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { FakeWS, sess } from "@/test/fixtures";
import { json, summary } from "@/test/costFixtures";
import { passosNaTela, PASSOS_CELULAR, tourAuto, TOUR_KEY } from "@/lib/tour";
import { MobileShell } from "./MobileShell";

const cfg = { addr: "https://mac.tail1234.ts.net", token: "tok-disp" };
const ativa = sess({ title: "Sessão ativa", status: "ativa" });

beforeEach(() => {
  localStorage.clear();
  FakeWS.reset();
  vi.stubGlobal("WebSocket", FakeWS);
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const u = String(url);
      if (u.includes("/v1/cost/summary")) return json(summary());
      if (u.includes("/v1/queue")) return json({ items: [] });
      if (u.includes("/v1/sessions")) return json({ items: [ativa] });
      return json({ error: { code: "not_found", message: "?" } }, 404);
    }),
  );
  tourAuto.ligado = true;
});
afterEach(() => vi.unstubAllGlobals());

describe("tour no celular (plano 74)", () => {
  it("abre no primeiro uso com os passos do celular, cada um com o seu elemento, e não repete", async () => {
    const u = userEvent.setup();
    const { unmount } = render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    await screen.findByText("Sessão ativa");
    const d = await screen.findByRole("dialog", { name: "Suas sessões" });
    expect(d).toHaveTextContent(`Passo 1 de ${PASSOS_CELULAR.length}`);
    expect(passosNaTela(PASSOS_CELULAR).map((p) => p.alvo)).toEqual(PASSOS_CELULAR.map((p) => p.alvo)); // todos os alvos existem na tela do celular
    for (let n = 0; n < PASSOS_CELULAR.length; n++) {
      const atual = await screen.findByRole("dialog", { name: PASSOS_CELULAR[n]!.titulo });
      await u.click(within(atual).getByRole("button", { name: n === PASSOS_CELULAR.length - 1 ? "Concluir" : "Próximo" }));
    }
    expect(screen.queryByTestId("tour")).not.toBeInTheDocument();
    unmount();
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    await screen.findByText("Sessão ativa");
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.queryByTestId("tour")).not.toBeInTheDocument();
  });

  it("botões do tour com alvo de toque de 44 px", async () => {
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    const d = await screen.findByRole("dialog", { name: "Suas sessões" });
    for (const b of within(d).getAllByRole("button")) expect(b.className).toMatch(/min-h-\[44px\]/);
  });

  it("visto: não abre; a tela Aparelho tem 'Ver o tour de novo' e volta para a lista com o tour", async () => {
    localStorage.setItem(TOUR_KEY, JSON.stringify({ visto: true }));
    const u = userEvent.setup();
    render(<MobileShell cfg={cfg} onEsquecer={vi.fn()} />);
    await screen.findByText("Sessão ativa");
    expect(screen.queryByTestId("tour")).not.toBeInTheDocument();
    await u.click(within(screen.getByRole("navigation", { name: "Seções" })).getByRole("button", { name: /Aparelho/ }));
    await u.click(screen.getByRole("button", { name: "Ver o tour de novo" }));
    expect(await screen.findByRole("dialog", { name: "Suas sessões" })).toBeInTheDocument();
    expect(screen.getByText("Sessão ativa")).toBeInTheDocument(); // voltou para a lista
  });
});
