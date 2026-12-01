import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ComponentProps } from "react";
import { cleanup, render, screen, waitFor, act } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Compositor } from "./Compositor";
import { apagarRascunho, envioEmCurso, gravarRascunho, lerRascunho } from "@/lib/rascunho";
import { moverRascunho } from "@/lib/troca";
import type { PodiumEvent } from "@contrato/types";

const base = { agent: "claude" as const, model: "claude-opus-5-5", effort: "high" as const, folder: "/p/proj" };
const sessaoA = { ...base, id: "sessao-A" };
const sessaoB = { ...base, id: "sessao-B" };
const png = (nome = "print.png") => new File([new Uint8Array(10)], nome, { type: "image/png" });

function props(p: Partial<ComponentProps<typeof Compositor>> = {}) {
  return {
    session: sessaoA,
    rodando: false,
    parando: false,
    fila: [],
    onEnviar: vi.fn(async () => true),
    onParar: vi.fn(),
    onCancelarFila: vi.fn(),
    copiar: vi.fn(async (f: File) => ({ name: f.name, path: `/anexos/${f.name}`, size: f.size })),
    ...p,
  } as ComponentProps<typeof Compositor>;
}
const caixa = () => screen.getByRole("textbox", { name: "Mensagem para a sessão" }) as HTMLTextAreaElement;

beforeEach(() => localStorage.clear());
afterEach(() => { cleanup(); vi.restoreAllMocks(); });

describe("Compositor: rascunho por sessão", () => {
  it("A→B→A (a mesma instância, só muda a sessão): o texto volta e não vaza para B", async () => {
    const u = userEvent.setup();
    const p = props();
    const { rerender } = render(<Compositor {...p} />);
    await u.type(caixa(), "texto da A");
    rerender(<Compositor {...p} session={sessaoB} />);
    expect(caixa().value).toBe("");
    await u.type(caixa(), "texto da B");
    rerender(<Compositor {...p} session={sessaoA} />);
    expect(caixa().value).toBe("texto da A");
    rerender(<Compositor {...p} session={sessaoB} />);
    expect(caixa().value).toBe("texto da B");
  });

  it("troca logo depois de digitar (antes do debounce) não perde o texto", async () => {
    const u = userEvent.setup();
    const p = props();
    const { rerender } = render(<Compositor {...p} />);
    await u.type(caixa(), "rápido");
    rerender(<Compositor {...p} session={sessaoB} />);
    expect(JSON.parse(localStorage.getItem("podium:rascunho:sessao-A")!).texto).toBe("rápido");
  });

  it("desmontar e montar de novo (recarregar) restaura do localStorage, cursor no fim", async () => {
    const u = userEvent.setup();
    const p = props();
    const a = render(<Compositor {...p} />);
    await u.type(caixa(), "sobrevive");
    a.unmount();
    render(<Compositor {...p} />);
    expect(caixa().value).toBe("sobrevive");
    expect(caixa().selectionStart).toBe("sobrevive".length);
  });

  it("anexos ficam na memória por sessão ao trocar A→B→A", async () => {
    const p = props();
    const { rerender } = render(<Compositor {...p} />);
    // anexa pelo colar de arquivo
    const arquivo = png();
    await act(async () => {
      const ev = new Event("paste", { bubbles: true, cancelable: true }) as Event & { clipboardData?: unknown };
      ev.clipboardData = { files: [arquivo] };
      caixa().dispatchEvent(ev);
    });
    await waitFor(() => expect(screen.getByAltText("print.png")).toBeTruthy());
    rerender(<Compositor {...p} session={sessaoB} />);
    expect(screen.queryByAltText("print.png")).toBeNull();
    rerender(<Compositor {...p} session={sessaoA} />);
    expect(screen.getByAltText("print.png")).toBeTruthy();
  });

  it("envio com sucesso apaga o rascunho da sessão", async () => {
    const u = userEvent.setup();
    const p = props();
    render(<Compositor {...p} />);
    await u.type(caixa(), "vai embora");
    await u.keyboard("{Enter}");
    await waitFor(() => expect(caixa().value).toBe(""));
    await waitFor(() => expect(localStorage.getItem("podium:rascunho:sessao-A")).toBeNull());
  });

  it("envio com falha mantém o rascunho", async () => {
    const u = userEvent.setup();
    const p = props({ onEnviar: vi.fn(async () => false) });
    const { rerender } = render(<Compositor {...p} />);
    await u.type(caixa(), "fica");
    await u.keyboard("{Enter}");
    await waitFor(() => expect(p.onEnviar).toHaveBeenCalled());
    rerender(<Compositor {...p} session={sessaoB} />);
    expect(JSON.parse(localStorage.getItem("podium:rascunho:sessao-A")!).texto).toBe("fica");
  });

  it("localStorage que lança exceção não quebra o compositor", async () => {
    const u = userEvent.setup();
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("indisponível"); });
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("cheio"); });
    const p = props();
    const { rerender } = render(<Compositor {...p} />);
    await u.type(caixa(), "segue");
    expect(caixa().value).toBe("segue");
    rerender(<Compositor {...p} session={sessaoB} />);
    expect(caixa().value).toBe("");
  });
});

// Revisão do PR #160, item 1: enviar com a troca adiada. O session.rotated chega ANTES da resposta do POST (o texto já foi entregue
// à nova); o rascunho da antiga ainda o guarda até o envio voltar. Não pode reaparecer como rascunho da nova.
describe("Compositor: enviar enquanto a sessão troca", () => {
  const rotated = { type: "session.rotated", at: "x", data: { old_id: "sessao-A", new_id: "sessao-B", title: "t", message: "m" } } as PodiumEvent;
  it("o texto enviado não volta como rascunho da sessão nova", async () => {
    const u = userEvent.setup();
    const onEnviar = vi.fn(async () => {
      moverRascunho(rotated, lerRascunho, gravarRascunho, apagarRascunho, envioEmCurso); // o evento chega no meio do POST
      return true;
    });
    render(<Compositor {...props({ onEnviar })} />);
    await u.type(caixa(), "já enviada{Enter}");
    await waitFor(() => expect(onEnviar).toHaveBeenCalled());
    await waitFor(() => expect(caixa().value).toBe(""));
    expect(lerRascunho("sessao-B")).toBe("");
    expect(lerRascunho("sessao-A")).toBe("");
  });
  it("se o envio falha depois da troca, o texto vai para a nova (não se perde)", async () => {
    const u = userEvent.setup();
    const onEnviar = vi.fn(async () => {
      moverRascunho(rotated, lerRascunho, gravarRascunho, apagarRascunho, envioEmCurso);
      return false;
    });
    render(<Compositor {...props({ onEnviar })} />);
    await u.type(caixa(), "não chegou{Enter}");
    await waitFor(() => expect(onEnviar).toHaveBeenCalled());
    await waitFor(() => expect(lerRascunho("sessao-B")).toBe("não chegou"));
  });
});
