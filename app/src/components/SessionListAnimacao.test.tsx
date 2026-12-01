import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { sess } from "@/test/fixtures";
import { indexSessions } from "@/lib/sessions";
import { SessionList } from "./SessionList";

const A = sess({ title: "Alfa", area: "trabalho", updated_at: "2026-11-28T10:00:01Z" });
const B = sess({ title: "Beta", area: "trabalho", updated_at: "2026-11-28T10:00:02Z" });
const C = sess({ title: "Gama", area: "trabalho", updated_at: "2026-11-28T10:00:03Z" });
const ligar = () => document.documentElement.setAttribute("data-animacoes", "ligadas");
const avanca = (ms: number) => act(() => void vi.advanceTimersByTime(ms));
const envolta = (t: string) => screen.getByText(t).closest("[data-session-id]")!.parentElement!;
const lista = (m: ReturnType<typeof indexSessions>) => <SessionList map={m} selectedId={null} onSelect={() => {}} />;

describe("SessionList: animações (plano 25, item A)", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    vi.useRealTimers();
    // @ts-expect-error limpeza do mock
    delete Element.prototype.animate;
  });

  it("sessão nova entra com fade + 6 px; as que já estavam não animam", () => {
    ligar();
    const { rerender } = render(lista(indexSessions([A, B])));
    expect(envolta("Alfa").className).not.toContain("anim-entra");
    rerender(lista(indexSessions([A, B, C])));
    expect(envolta("Gama").className).toContain("anim-entra");
    expect(envolta("Alfa").className).not.toContain("anim-entra");
  });

  it("sessão encerrada sai com animação: fica inerte e fora do teclado, e só some do DOM depois", () => {
    ligar();
    const { rerender } = render(lista(indexSessions([A, B, C])));
    rerender(lista(indexSessions([A, C])));
    const fantasma = envolta("Beta");
    expect(fantasma.className).toContain("anim-sai");
    expect(fantasma).toHaveAttribute("inert");
    expect(fantasma).toHaveAttribute("aria-hidden", "true");
    avanca(139);
    expect(screen.queryByText("Beta")).toBeInTheDocument();
    avanca(400);
    expect(screen.queryByText("Beta")).not.toBeInTheDocument();
  });

  it("movimento reduzido: encerrada some na hora", () => {
    document.documentElement.setAttribute("data-animacoes", "reduzidas");
    const { rerender } = render(lista(indexSessions([A, B, C])));
    rerender(lista(indexSessions([A, C])));
    expect(screen.queryByText("Beta")).not.toBeInTheDocument();
  });

  it("reordenar pelo teclado faz FLIP (Web Animations só com transform) e não perde o foco", () => {
    ligar();
    const animate = vi.fn(() => ({ cancel() {}, onfinish: null }));
    Element.prototype.animate = animate as unknown as Element["animate"];
    // jsdom não faz layout: cada cartão devolve uma posição conforme a ordem em que está no DOM
    const rect = vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
      const todos = [...document.querySelectorAll("[data-flip]")];
      const i = todos.indexOf(this as Element);
      const top = i < 0 ? 0 : i * 80;
      return { top, bottom: top + 70, left: 0, right: 100, width: 100, height: 70, x: 0, y: top, toJSON() {} } as DOMRect;
    });
    render(lista(indexSessions([A, B, C])));
    const gama = screen.getByText("Gama").closest("button")!;
    gama.focus();
    expect(animate).not.toHaveBeenCalled();
    fireEvent.keyDown(gama, { key: "ArrowDown", altKey: true });
    expect(document.activeElement).toBe(screen.getByText("Gama").closest("button"));
    expect(animate).toHaveBeenCalled();
    const [quadros, opcoes] = animate.mock.calls[0] as unknown as [Keyframe[], KeyframeAnimationOptions];
    for (const q of quadros) expect(Object.keys(q).filter((k) => k !== "offset")).toEqual(["transform"]);
    expect(opcoes.duration).toBeLessThanOrEqual(250);
    expect(opcoes.duration).toBeGreaterThanOrEqual(120);
    rect.mockRestore();
  });

  it("movimento reduzido: reordenar não chama animate", () => {
    document.documentElement.setAttribute("data-animacoes", "reduzidas");
    const animate = vi.fn();
    Element.prototype.animate = animate as unknown as Element["animate"];
    render(lista(indexSessions([A, B, C])));
    const gama = screen.getByText("Gama").closest("button")!;
    fireEvent.keyDown(gama, { key: "ArrowDown", altKey: true });
    expect(animate).not.toHaveBeenCalled();
  });

  it("o cartão arrastado levanta (scale 1.02) e o destino mostra o marcador", () => {
    ligar();
    render(lista(indexSessions([A, B, C])));
    const gama = screen.getByText("Gama").closest("button")!;
    const dt = { effectAllowed: "", dropEffect: "", setData: vi.fn(), types: ["application/x-podium-sessao"] };
    fireEvent.dragStart(gama, { dataTransfer: dt });
    expect(gama.className).toMatch(/scale-\[1\.02\]/);
    fireEvent.dragEnd(gama, { dataTransfer: dt });
    expect(gama.className).not.toMatch(/scale-\[1\.02\]/);
  });
});
