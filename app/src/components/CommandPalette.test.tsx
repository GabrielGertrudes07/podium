import { describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { SearchHit } from "@contrato/types";
import { CommandPalette } from "./CommandPalette";

const acoes = [
  { id: "nova", rotulo: "Nova sessão", chaves: "criar" },
  { id: "historico", rotulo: "Abrir o Histórico" },
  { id: "tema", rotulo: "Alternar tema" },
];

function hit(p: Partial<SearchHit> = {}): SearchHit {
  return { session_id: "s1", title: "Câmeras", status: "encerrada", area: "trabalho", agent: "claude", account: "principal", folder: "/x", orchestrator: false, ended_at: null, snippet: "ajustar «câmeras» do galpão", ...p } as SearchHit;
}

function montar(search = vi.fn().mockResolvedValue([])) {
  const p = { onAcao: vi.fn(), onSessao: vi.fn(), onClose: vi.fn() };
  render(<CommandPalette api={{ search }} acoes={acoes} debounceMs={0} {...p} />);
  return { ...p, search };
}

describe("CommandPalette: estilo do modal (plano 26)", () => {
  it("segue o limite de 480 px e a mesma sombra suave, sem blur", () => {
    montar();
    const d = screen.getByRole("dialog");
    expect(d.className).toContain("sm:max-w-[480px]");
    expect(d.className).toContain("max-h-[80vh]");
    expect(d.className).toContain("border-border");
    expect(d.className).toContain("shadow-[0_28px_80px");
    expect(d.className).not.toMatch(/blur|backdrop/);
  });
});

describe("CommandPalette", () => {
  it("é um combobox com listbox; foco no campo; primeira opção ativa", async () => {
    montar();
    const campo = screen.getByRole("combobox");
    expect(campo).toHaveFocus();
    expect(campo).toHaveAttribute("aria-controls", "cp-lista");
    expect(screen.getAllByRole("option")).toHaveLength(3);
    expect(campo).toHaveAttribute("aria-activedescendant", screen.getAllByRole("option")[0].id);
    expect(screen.getAllByRole("option")[0]).toHaveAttribute("aria-selected", "true");
  });

  it("setas movem a opção ativa (com volta) e Enter escolhe a ação", async () => {
    const p = montar();
    await userEvent.keyboard("{ArrowDown}{ArrowDown}");
    expect(screen.getAllByRole("option")[2]).toHaveAttribute("aria-selected", "true");
    await userEvent.keyboard("{ArrowDown}");
    expect(screen.getAllByRole("option")[0]).toHaveAttribute("aria-selected", "true");
    await userEvent.keyboard("{ArrowUp}{Enter}");
    expect(p.onAcao).toHaveBeenCalledWith("tema");
  });

  it("digitar filtra as ações sem acento e sem caixa", async () => {
    montar();
    await userEvent.type(screen.getByRole("combobox"), "HISTORICO");
    expect(screen.getAllByRole("option")).toHaveLength(1);
    expect(screen.getByRole("option")).toHaveTextContent("Abrir o Histórico");
  });

  it("Esc fecha", async () => {
    const p = montar();
    await userEvent.keyboard("{Escape}");
    expect(p.onClose).toHaveBeenCalledTimes(1);
  });

  it("com 1 caractere não busca; com 2 ou mais busca e lista a sessão com o achado destacado", async () => {
    const search = vi.fn().mockResolvedValue([hit()]);
    montar(search);
    await userEvent.type(screen.getByRole("combobox"), "c");
    expect(search).not.toHaveBeenCalled();
    await userEvent.type(screen.getByRole("combobox"), "â");
    expect(await screen.findByText("Câmeras")).toBeInTheDocument();
    expect(search).toHaveBeenLastCalledWith("câ");
    const marca = document.querySelector("mark");
    expect(marca?.textContent).toBe("câmeras");
  });

  it("escolher sessão entrega o hit e o termo digitado", async () => {
    const p = montar(vi.fn().mockResolvedValue([hit()]));
    await userEvent.type(screen.getByRole("combobox"), "cam");
    await userEvent.click(await screen.findByText("Câmeras"));
    expect(p.onSessao).toHaveBeenCalledWith(expect.objectContaining({ session_id: "s1" }), "cam");
  });

  it("snippet hostil vira texto: nenhuma tag é criada", async () => {
    montar(vi.fn().mockResolvedValue([hit({ snippet: '<img src=x onerror="window.__xss=1"><script>window.__xss=1</script> «a»' })]));
    await userEvent.type(screen.getByRole("combobox"), "ab");
    await screen.findByText("Câmeras");
    expect(document.querySelector("img, script")).toBeNull();
    expect((window as unknown as { __xss?: number }).__xss).toBeUndefined();
    expect(screen.getByRole("listbox").textContent).toContain("<img src=x");
  });

  it("falha da busca aparece no rodapé e as ações continuam", async () => {
    montar(vi.fn().mockRejectedValue(new Error("Busca indisponível.")));
    await userEvent.type(screen.getByRole("combobox"), "no");
    expect(await screen.findByText("Busca indisponível.")).toBeInTheDocument();
  });

  it("resposta de busca antiga não sobrescreve a nova", async () => {
    let soltaVelha: (v: SearchHit[]) => void = () => {};
    const search = vi.fn().mockImplementation((q: string) => (q === "ab" ? new Promise<SearchHit[]>((r) => (soltaVelha = r)) : Promise.resolve([hit({ session_id: "n", title: "Novo" })])));
    montar(search);
    await userEvent.type(screen.getByRole("combobox"), "abc");
    expect(await screen.findByText("Novo")).toBeInTheDocument();
    soltaVelha([hit({ session_id: "v", title: "Velho" })]);
    await new Promise((r) => setTimeout(r, 10));
    await waitFor(() => expect(screen.queryByText("Velho")).not.toBeInTheDocument());
  });
});

describe("CommandPalette: busca no conteúdo das conversas (plano 147)", () => {
  const achado = (p: Partial<SearchHit> = {}) => hit({ session_id: "c1", title: "Certificado", status: "ativa", snippet: "troquei o «certificado» wildcard", role: "agente", msg_ord: 4, msg_id: "u4", ...p });

  it("pede o conteúdo ao daemon e mostra o trecho com quem falou", async () => {
    const search = vi.fn().mockImplementation((_q: string, _l?: number, scope?: string) => Promise.resolve(scope === "conteudo" ? [achado()] : []));
    montar(search);
    await userEvent.type(screen.getByRole("combobox"), "certificado");
    await waitFor(() => expect(screen.getAllByRole("option").some((o) => o.textContent?.includes("agente respondeu"))).toBe(true));
    expect(search).toHaveBeenCalledWith("certificado", 8, "conteudo");
    const op = screen.getAllByRole("option").find((o) => o.textContent?.includes("agente respondeu"));
    expect(op).toBeTruthy();
    expect(op).toHaveTextContent("wildcard");
    expect(op?.querySelector("mark")?.textContent).toBe("certificado"); // só o achado ganha destaque, como texto puro
  });

  it("Enter no trecho entrega o hit com a posição da mensagem ao pai", async () => {
    const search = vi.fn().mockImplementation((_q: string, _l?: number, scope?: string) => Promise.resolve(scope === "conteudo" ? [achado({ role: "dono" })] : []));
    const p = montar(search);
    await userEvent.type(screen.getByRole("combobox"), "certificado");
    await waitFor(() => expect(screen.getAllByRole("option").some((o) => o.textContent?.includes("você disse"))).toBe(true));
    await userEvent.click(screen.getAllByRole("option").find((o) => o.textContent?.includes("você disse"))!);
    expect(p.onSessao).toHaveBeenCalledWith(expect.objectContaining({ session_id: "c1", msg_ord: 4, msg_id: "u4" }), "certificado");
  });

  it("falha só na busca de conteúdo não derruba os resultados de sessões", async () => {
    const search = vi.fn().mockImplementation((_q: string, _l?: number, scope?: string) => (scope === "conteudo" ? Promise.reject(new Error("daemon antigo")) : Promise.resolve([hit()])));
    montar(search);
    await userEvent.type(screen.getByRole("combobox"), "câm");
    await waitFor(() => expect(screen.getAllByRole("option").some((o) => o.textContent?.includes("Câmeras"))).toBe(true));
    expect(screen.queryByText("daemon antigo")).toBeNull();
  });
});

