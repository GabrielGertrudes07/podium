import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { FaixaVersaoNova } from "./FaixaVersaoNova";
import { consultarVersao } from "@/lib/versao";
import { gravarRascunho, lerRascunho } from "@/lib/rascunho";

const resposta = (build: unknown, ok = true) => ({ ok, json: async () => ({ build }) }) as unknown as Response;
const montar = async (construcao = "b1") => {
  render(<FaixaVersaoNova construcao={construcao} />);
  await act(async () => {});
};

beforeEach(() => {
  localStorage.clear();
  vi.stubGlobal("location", { ...window.location, reload: vi.fn() });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("FaixaVersaoNova (plano 77)", () => {
  it("build igual: sem faixa", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => resposta("b1")));
    await montar("b1");
    expect(screen.queryByTestId("faixa-versao-nova")).toBeNull();
  });

  it("build diferente: mostra a faixa", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => resposta("b2")));
    await montar("b1");
    expect(screen.getByTestId("faixa-versao-nova").textContent).toContain("Versão nova do Podium instalada");
  });

  it("erro de rede, 404 e JSON ruim: silêncio", async () => {
    for (const f of [vi.fn(async () => Promise.reject(new Error("rede"))), vi.fn(async () => resposta("b2", false)), vi.fn(async () => resposta(42))]) {
      vi.stubGlobal("fetch", f);
      await montar("b1");
      expect(screen.queryByTestId("faixa-versao-nova")).toBeNull();
      cleanup();
    }
    expect(await consultarVersao(vi.fn(async () => Promise.reject(new Error("x"))) as unknown as typeof fetch)).toBeNull();
  });

  it("consulta sem cache", async () => {
    const f = vi.fn(async () => resposta("b1"));
    vi.stubGlobal("fetch", f);
    await montar("b1");
    expect(f).toHaveBeenCalledWith(expect.stringContaining("version.json"), { cache: "no-store" });
  });

  it("sem rascunho: recarrega direto", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => resposta("b2")));
    await montar("b1");
    fireEvent.click(screen.getByText("Atualizar agora"));
    await act(async () => {});
    expect(location.reload).toHaveBeenCalledTimes(1);
  });

  it("com rascunho: pergunta antes e o rascunho continua depois do recarregamento", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => resposta("b2")));
    gravarRascunho("s1", "texto que não enviei");
    await montar("b1");
    fireEvent.click(screen.getByText("Atualizar agora"));
    expect(location.reload).not.toHaveBeenCalled();
    expect(screen.getByTestId("faixa-versao-nova").textContent).toContain("Há texto no compositor");
    fireEvent.click(screen.getByText("Sim, atualizar"));
    await act(async () => {});
    expect(location.reload).toHaveBeenCalledTimes(1);
    // recarregamento simulado: a memória some, o localStorage fica; o compositor novo lê de lá
    expect(lerRascunho("s1")).toBe("texto que não enviei");
  });

  it("no desktop usa o IPC relaunch e não recarrega a página", async () => {
    const relaunch = vi.fn(async () => {});
    vi.stubGlobal("podium", { relaunch });
    vi.stubGlobal("fetch", vi.fn(async () => resposta("b2")));
    await montar("b1");
    fireEvent.click(screen.getByText("Atualizar agora"));
    await act(async () => {});
    expect(relaunch).toHaveBeenCalledTimes(1);
    expect(location.reload).not.toHaveBeenCalled();
  });
});
