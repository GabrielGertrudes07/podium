import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor, fireEvent } from "@testing-library/react";

// O mermaid real (MB, precisa de layout de navegador) fica de fora: mock na borda, que devolve o que o mermaid devolveria.
// função comum (não vi.fn) para o erro: o spy do vitest relata como falha a rejeição que ele mesmo rastreia
const chamadas: unknown[][] = [];
let impl: (...a: unknown[]) => Promise<unknown> = async () => ({ svg: "" });
const render_ = Object.assign((...a: unknown[]) => (chamadas.push(a), impl(...a)), {
  mockReset: () => {
    chamadas.length = 0;
  },
  mockResolvedValue: (v: unknown) => {
    impl = async () => v;
  },
  mockFalha: (e: Error) => {
    impl = () => new Promise((_, rej) => setTimeout(() => rej(e), 0));
  },
});
vi.mock("mermaid", () => ({ default: { initialize: vi.fn(), render: (...a: unknown[]) => render_(...a) } }));

import { Markdown } from "./Markdown";

const SVG = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><g><text>Início</text></g></svg>';
const FECHADO = "Antes\n\n```mermaid\nflowchart TD\n  A-->B\n```\n\nDepois";

beforeEach(() => render_.mockReset());

describe("Markdown: diagrama mermaid", () => {
  it("bloco fechado vira SVG", async () => {
    render_.mockResolvedValue({ svg: SVG });
    render(<Markdown texto={FECHADO} />);
    const area = await screen.findByTestId("diagrama-svg");
    expect(area.querySelector("svg text")?.textContent).toBe("Início");
    expect(chamadas[0]).toEqual([expect.stringContaining("diagrama-mermaid"), "flowchart TD\n  A-->B"]);
  });

  it("bloco aberto no streaming continua como código e não chama o mermaid", () => {
    render(<Markdown texto={"Olha:\n\n```mermaid\nflowchart TD\n  A-->"} streaming />);
    expect(screen.getByTestId("bloco-codigo")).toBeTruthy();
    expect(screen.queryByTestId("diagrama")).toBeNull();
    expect(chamadas).toHaveLength(0);
  });

  it("bloco já fechado durante o streaming desenha mesmo com outro bloco aberto depois", async () => {
    render_.mockResolvedValue({ svg: SVG });
    render(<Markdown texto={"```mermaid\nA-->B\n```\n\n```js\nconst x ="} streaming />);
    expect(await screen.findByTestId("diagrama-svg")).toBeTruthy();
  });

  it("erro de sintaxe mostra o código e o aviso, sem quebrar a mensagem", async () => {
    render_.mockFalha(new Error("Parse error"));
    render(<Markdown texto={FECHADO} />);
    expect(await screen.findByTestId("diagrama-erro")).toHaveProperty("textContent", "não consegui desenhar");
    expect(screen.getByTestId("bloco-codigo").textContent).toContain("A-->B");
    expect(screen.getByText("Depois")).toBeTruthy();
  });

  it("Ver código alterna e Copiar usa o código-fonte", async () => {
    render_.mockResolvedValue({ svg: SVG });
    const escrever = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText: escrever } });
    render(<Markdown texto={FECHADO} />);
    await screen.findByTestId("diagrama-svg");
    fireEvent.click(screen.getByText("Ver código"));
    expect(screen.getByTestId("diagrama-codigo").textContent).toBe("flowchart TD\n  A-->B");
    fireEvent.click(screen.getByLabelText("Copiar código"));
    await waitFor(() => expect(escrever).toHaveBeenCalledWith("flowchart TD\n  A-->B"));
  });

  it("clicar amplia num modal com zoom", async () => {
    render_.mockResolvedValue({ svg: SVG });
    render(<Markdown texto={FECHADO} />);
    fireEvent.click(await screen.findByTestId("diagrama-svg"));
    expect(screen.getByRole("dialog")).toBeTruthy();
    fireEvent.click(screen.getByLabelText("Aumentar"));
    expect(screen.getByTestId("diagrama-zoom").textContent).toBe("125%");
    fireEvent.click(screen.getByLabelText("Fechar diagrama"));
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});

describe("Markdown: diagrama não executa script (XSS)", () => {
  it("<script>, <foreignObject>, onerror e href javascript: do SVG são removidos", async () => {
    const mau =
      '<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><script>window.__xss=1</script>' +
      '<foreignObject><img src="x" onerror="window.__xss=2"/></foreignObject>' +
      '<a xlink:href="javascript:window.__xss=3"><text onclick="window.__xss=4">&lt;script&gt;alert(1)&lt;/script&gt;</text></a>' +
      '<rect onload="window.__xss=5"/></svg>';
    render_.mockResolvedValue({ svg: mau });
    render(<Markdown texto={"```mermaid\nflowchart TD\n  A[\"<script>alert(1)</script><img src=x onerror=alert(2)>\"]\n```"} />);
    const area = await screen.findByTestId("diagrama-svg");
    expect(area.querySelector("script, foreignObject, img")).toBeNull();
    for (const el of area.querySelectorAll("*")) {
      for (const a of el.attributes) {
        expect(a.name.toLowerCase().startsWith("on")).toBe(false);
        expect(a.value).not.toMatch(/javascript:/i);
      }
    }
    // o texto literal continua visível como texto, não como elemento
    expect(area.textContent).toContain("<script>alert(1)</script>");
    expect((window as unknown as { __xss?: number }).__xss).toBeUndefined();
  });

  it("o mermaid roda com securityLevel strict e sem htmlLabels", async () => {
    const m = (await import("mermaid")).default;
    render_.mockResolvedValue({ svg: SVG });
    render(<Markdown texto={FECHADO} />);
    await screen.findByTestId("diagrama-svg");
    expect(m.initialize).toHaveBeenCalledWith(expect.objectContaining({ securityLevel: "strict", htmlLabels: false, flowchart: expect.objectContaining({ htmlLabels: false }) }));
  });
});
