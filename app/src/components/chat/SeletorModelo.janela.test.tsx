// Plano 274: o menu de modelo e o submenu "Mais modelos" ficam inteiros dentro da janela estreita (print do dono: submenu cortado à esquerda).
// O jsdom não tem layout: a geometria é simulada de forma fiel ao CSS (painel alinhado à direita do botão + o deslocamento que o hook aplica).
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Effort } from "@contrato/types";
import { registrarModelos } from "@/lib/modelos";
import { SeletorModelo } from "./SeletorModelo";
import { MenuMais } from "./MenuMais";
import { PopoverCompositor } from "./PopoverCompositor";

const catalogo = [
  { id: "claude-opus-5-5", agent: "claude" as const, label: "Opus 5.5", context_window: 200000, has_price: true, efforts: ["low", "medium", "high", "xhigh", "max"] as Effort[] },
  { id: "claude-sonnet-5-5", agent: "claude" as const, label: "Sonnet 5.5", context_window: 200000, has_price: true, efforts: ["low", "medium", "high"] as Effort[] },
  { id: "claude-haiku-5-5", agent: "claude" as const, label: "Haiku 5.5", context_window: 200000, has_price: true, efforts: ["low", "medium"] as Effort[] },
];
const sessao = { agent: "claude" as const, model: "claude-opus-5-5", effort: "high" as const };
const LARGURA_PAINEL = 300;
const ALTURA_PAINEL = 220;
const LARGURA_SUB = 260;

interface Rect { left: number; right: number; top: number; bottom: number }
const rect = (r: Omit<Rect, "right" | "bottom"> & { w: number; h: number }): DOMRect => ({ left: r.left, top: r.top, right: r.left + r.w, bottom: r.top + r.h, width: r.w, height: r.h, x: r.left, y: r.top, toJSON: () => ({}) }) as DOMRect;

function simular(janela: { largura: number; altura: number }, botao: { left: number; w: number }) {
  Object.defineProperty(window, "innerWidth", { configurable: true, value: janela.largura });
  Object.defineProperty(window, "innerHeight", { configurable: true, value: janela.altura });
  const topoBotao = janela.altura - 60;
  const dxDe = (el: HTMLElement) => Number(/translateX\((-?[\d.]+)px\)/.exec(el.style.transform)?.[1] ?? 0);
  // painel alinhado à direita do botão (CSS: right-0), mais o deslocamento aplicado pelo componente
  const painel = (el: HTMLElement): Rect => {
    const left = botao.left + botao.w - LARGURA_PAINEL + dxDe(el);
    return { left, right: left + LARGURA_PAINEL, top: topoBotao - 8 - ALTURA_PAINEL, bottom: topoBotao - 8 };
  };
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
    if (this.dataset.testid === "compositor-modelo") return rect({ left: botao.left, top: topoBotao, w: botao.w, h: 32 });
    if (this.dataset.testid === "popover-compositor") {
      const p = painel(this);
      return rect({ left: p.left, top: p.top, w: LARGURA_PAINEL, h: ALTURA_PAINEL });
    }
    return rect({ left: 0, top: 0, w: 0, h: 0 });
  });
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockImplementation(function (this: HTMLElement) {
    return this.dataset.testid === "popover-compositor" ? LARGURA_PAINEL : 0;
  });
  vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockImplementation(function (this: HTMLElement) {
    return this.dataset.testid === "popover-compositor" ? ALTURA_PAINEL : 0;
  });
  return painel;
}

async function abrirMaisModelos(janela: { largura: number; altura: number }, botao: { left: number; w: number }) {
  const painelDe = simular(janela, botao);
  const u = userEvent.setup();
  render(<SeletorModelo session={sessao} ocupado onTrocar={vi.fn(async () => {})} />);
  await u.click(screen.getByTestId("compositor-modelo"));
  await u.click(screen.getByTestId("item-mais-modelos"));
  return { pop: painelDe(screen.getByTestId("popover-compositor")), janela };
}

describe("menu de modelo em janela estreita (plano 274)", () => {
  beforeEach(() => registrarModelos(catalogo));
  afterEach(() => vi.restoreAllMocks());

  it("a 600 px com o botão no meio: o painel cabe e 'Mais modelos' empilha dentro dele (com Voltar), sem flutuar para fora", async () => {
    const { pop, janela } = await abrirMaisModelos({ largura: 600, altura: 800 }, { left: 300, w: 160 });
    expect(pop.left).toBeGreaterThanOrEqual(8);
    expect(pop.right).toBeLessThanOrEqual(janela.largura - 8);
    expect(screen.queryByTestId("submenu-flutuante")).toBeNull(); // 160px de cada lado: nenhum lado comporta 260
    expect(screen.getByTestId("voltar-menu")).toBeInTheDocument();
    expect(screen.getByTestId("popover-compositor")).toContainElement(screen.getByTestId("submenu-modelos"));
    expect(screen.getByRole("menuitemradio", { name: /Sonnet 5.5/ })).toBeVisible();
  });

  it("a 360 px: idem (o Esforço também empilha)", async () => {
    const painelDe = simular({ largura: 360, altura: 700 }, { left: 190, w: 150 });
    const u = userEvent.setup();
    render(<SeletorModelo session={sessao} ocupado={false} onTrocar={vi.fn(async () => {})} />);
    await u.click(screen.getByTestId("compositor-modelo"));
    await u.click(screen.getByTestId("item-esforco"));
    const pop = painelDe(screen.getByTestId("popover-compositor"));
    expect(pop.left).toBeGreaterThanOrEqual(8);
    expect(pop.right).toBeLessThanOrEqual(352);
    expect(screen.queryByTestId("submenu-flutuante")).toBeNull();
    expect(screen.getByTestId("popover-compositor")).toContainElement(screen.getByTestId("submenu-esforco"));
  });

  it("botão colado na borda esquerda: o painel é empurrado para dentro (não sai pela esquerda)", async () => {
    const { pop } = await abrirMaisModelos({ largura: 600, altura: 800 }, { left: 0, w: 120 });
    expect(pop.left).toBe(8);
  });

  it("janela larga com espaço à esquerda: o submenu flutua ao lado e cabe inteiro", async () => {
    const { pop } = await abrirMaisModelos({ largura: 1280, altura: 800 }, { left: 900, w: 160 });
    const flut = screen.getByTestId("submenu-flutuante");
    expect(flut.className).toContain("right-full");
    expect(pop.left - 8 - LARGURA_SUB).toBeGreaterThanOrEqual(8);
  });

  it("sem espaço à esquerda mas com à direita (painel em 8..308 numa janela de 600): o submenu vai para a direita", async () => {
    await abrirMaisModelos({ largura: 600, altura: 800 }, { left: 0, w: 308 });
    expect(screen.getByTestId("submenu-flutuante").className).toContain("left-full");
  });
});

describe("menu + em janela estreita (plano 274)", () => {
  afterEach(() => vi.restoreAllMocks());
  const dados = { carregarSkills: vi.fn(async () => [{ nome: "testar", descricao: "Escreve teste.", origem: "usuario" as const }]), carregarConectores: vi.fn(async () => []), ligarConector: vi.fn(), autenticarConector: vi.fn(), abrirLogin: vi.fn(async () => true) };
  const montar = () =>
    render(
      <PopoverCompositor nome="Anexar" gatilho={({ alternar, ref }) => <button ref={ref} data-testid="botao-mais" onClick={alternar}>+</button>}>
        {() => <MenuMais celular={false} rodando={false} dados={dados} onUpload={vi.fn()} onSkill={vi.fn()} registrarEsc={vi.fn()} />}
      </PopoverCompositor>,
    );

  it("a 600 px com o '+' em 260..300: Skills não cabe ao lado (300 px) e empilha com Voltar", async () => {
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 600 });
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      if (this.dataset.testid === "botao-mais") return rect({ left: 260, top: 740, w: 40, h: 32 });
      if (this.dataset.testid === "popover-compositor") return rect({ left: 260, top: 500, w: 300, h: 220 });
      return rect({ left: 0, top: 0, w: 0, h: 0 });
    });
    const u = userEvent.setup();
    montar();
    await u.click(screen.getByTestId("botao-mais"));
    await u.click(screen.getByTestId("menu-skills"));
    expect(screen.getByTestId("menu-voltar")).toBeInTheDocument();
    expect(screen.getByTestId("submenu-skills")).toBeInTheDocument();
  });

  it("a 1280 px o submenu flutua à direita do menu", async () => {
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 1280 });
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      if (this.dataset.testid === "popover-compositor") return rect({ left: 100, top: 500, w: 300, h: 220 });
      return rect({ left: 0, top: 0, w: 0, h: 0 });
    });
    const u = userEvent.setup();
    montar();
    await u.click(screen.getByTestId("botao-mais"));
    await u.click(screen.getByTestId("menu-skills"));
    expect(screen.queryByTestId("menu-voltar")).toBeNull();
    expect(document.querySelector("[data-sub]")?.className).toContain("left-full");
  });
});
