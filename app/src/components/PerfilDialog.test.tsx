import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { conta } from "@/test/fixtures";
import { PerfilDialog } from "./PerfilDialog";
import { corPadrao, iniciais, lerPerfis, perfilDe, salvarPerfis } from "@/lib/perfis";
import { areaFonte, centralizar, escalaBase, limitar, zoomNoCentro } from "@/lib/foto";

const contas = [conta({ id: "principal", name: "principal" }), conta({ id: "trabalho", name: "trabalho", provider: "openai" })];

beforeEach(() => localStorage.clear());

describe("perfis (lib)", () => {
  it("iniciais, cor padrão estável e perfil vazio para conta sem perfil", () => {
    expect(iniciais("Conta principal")).toBe("CP");
    expect(iniciais("codex")).toBe("C");
    expect(iniciais("  ")).toBe("?");
    expect(corPadrao("principal")).toBe(corPadrao("principal"));
    expect(perfilDe(lerPerfis(), "x")).toMatchObject({ nome: "", foto: "", bio: "" });
  });

  it("lixo no localStorage não quebra: volta vazio", () => {
    localStorage.setItem("podium.perfis.v1", "{quebrado");
    expect(lerPerfis()).toEqual({ ativo: "", porConta: {} });
  });
});

describe("recorte (geometria)", () => {
  it("a imagem sempre cobre o quadro: não dá para arrastar e mostrar fundo vazio", () => {
    const e = escalaBase(400, 200, 100); // lado menor (200) encosta no quadro de 100
    expect(e).toBe(0.5);
    expect(limitar({ x: 50, y: 50 }, 400, 200, e, 100)).toEqual({ x: 0, y: 0 });
    expect(limitar({ x: -500, y: -500 }, 400, 200, e, 100)).toEqual({ x: -100, y: 0 });
    expect(centralizar(400, 200, e, 100)).toEqual({ x: -50, y: 0 });
  });

  it("zoom mantém o centro e a área recortada sai em pixels da imagem original", () => {
    expect(zoomNoCentro({ x: -50, y: 0 }, 0.5, 1, 100)).toEqual({ x: -150, y: -50 });
    expect(areaFonte({ x: -150, y: -50 }, 1, 100)).toEqual({ sx: 150, sy: 50, lado: 100 });
  });
});

describe("PerfilDialog", () => {
  it("cada conta tem o seu perfil: nome e cor de uma não mudam a outra", async () => {
    const u = userEvent.setup();
    render(<PerfilDialog contas={contas} onClose={vi.fn()} />);
    await u.type(screen.getByLabelText("Nome de exibição"), "João");
    await u.click(screen.getByRole("radio", { name: "Verde" }));
    await u.click(screen.getByRole("radio", { name: /trabalho/ }));
    expect(screen.getByLabelText("Nome de exibição")).toHaveValue("");
    await u.type(screen.getByLabelText("Nome de exibição"), "Firma");
    const p = lerPerfis();
    expect(p.porConta.principal).toMatchObject({ nome: "João", cor: 2 });
    expect(p.porConta.trabalho.nome).toBe("Firma");
  });

  it("escolher foto abre o recorte; Usar esta foto grava o recorte; Remover apaga", async () => {
    const u = userEvent.setup();
    const carregar = vi.fn(async () => ({ ok: true as const, dataUrl: "data:image/jpeg;base64,ORIG" }));
    const exportar = vi.fn(() => "data:image/jpeg;base64,RECORTE");
    render(<PerfilDialog contas={contas} onClose={vi.fn()} carregar={carregar} exportar={exportar} />);
    await u.upload(screen.getByTestId("perfil-arquivo"), new File(["x"], "eu.png", { type: "image/png" }));
    const recorte = await screen.findByTestId("recorte-foto");
    expect(lerPerfis().porConta.principal).toBeUndefined(); // nada gravado antes de confirmar o recorte
    fireEvent.load(recorte.querySelector("img")!);
    await u.click(screen.getByRole("button", { name: "Usar esta foto" }));
    expect(exportar).toHaveBeenCalled();
    expect(lerPerfis().porConta.principal.foto).toBe("data:image/jpeg;base64,RECORTE");
    expect(screen.queryByTestId("recorte-foto")).not.toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Remover" }));
    expect(lerPerfis().porConta.principal.foto).toBe("");
  });

  it("Cancelar no recorte não muda a foto", async () => {
    const u = userEvent.setup();
    const carregar = vi.fn(async () => ({ ok: true as const, dataUrl: "data:image/jpeg;base64,ORIG" }));
    render(<PerfilDialog contas={contas} onClose={vi.fn()} carregar={carregar} />);
    await u.upload(screen.getByTestId("perfil-arquivo"), new File(["x"], "eu.png", { type: "image/png" }));
    await screen.findByTestId("recorte-foto");
    await u.click(screen.getByRole("button", { name: "Cancelar" }));
    expect(screen.getByTestId("perfil-editor")).toBeInTheDocument();
    expect(lerPerfis().porConta.principal).toBeUndefined();
  });

  it("foto que falha mostra o erro em português e não abre o recorte", async () => {
    const u = userEvent.setup();
    const carregar = vi.fn(async () => ({ ok: false as const, erro: "Escolha um arquivo de imagem." }));
    render(<PerfilDialog contas={contas} onClose={vi.fn()} carregar={carregar} />);
    await u.upload(screen.getByTestId("perfil-arquivo"), new File(["x"], "eu.png", { type: "image/png" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Escolha um arquivo de imagem.");
    expect(screen.queryByTestId("recorte-foto")).not.toBeInTheDocument();
  });

  it("no app do Mac usa o seletor nativo (Fotos do iCloud); cancelar não mostra erro", async () => {
    const u = userEvent.setup();
    const escolherFoto = vi
      .fn()
      .mockResolvedValueOnce({ ok: false, cancelado: true })
      .mockResolvedValueOnce({ ok: true, dataUrl: "data:image/jpeg;base64,HEIC" });
    window.podium = { getConfig: vi.fn(), setConfig: vi.fn(), escolherFoto } as never;
    try {
      render(<PerfilDialog contas={contas} onClose={vi.fn()} />);
      await u.click(screen.getByRole("button", { name: "Escolher foto" }));
      expect(escolherFoto).toHaveBeenCalledTimes(1);
      expect(screen.queryByRole("alert")).not.toBeInTheDocument();
      await u.click(screen.getByRole("button", { name: "Escolher foto" }));
      expect(await screen.findByTestId("recorte-foto")).toBeInTheDocument();
      expect(screen.getByTestId("recorte-foto").querySelector("img")).toHaveAttribute("src", "data:image/jpeg;base64,HEIC");
    } finally {
      delete window.podium;
    }
  });

  it("arrastar uma foto (do app Fotos ou do Finder) abre o recorte", async () => {
    const carregar = vi.fn(async () => ({ ok: true as const, dataUrl: "data:image/jpeg;base64,ARR" }));
    render(<PerfilDialog contas={contas} onClose={vi.fn()} carregar={carregar} />);
    const f = new File(["x"], "praia.jpg", { type: "image/jpeg" });
    fireEvent.drop(screen.getByTestId("perfil-editor"), { dataTransfer: { files: [f], types: ["Files"] } });
    expect(await screen.findByTestId("recorte-foto")).toBeInTheDocument();
    expect(carregar).toHaveBeenCalledWith(f);
  });

  it("Usar como perfil ativo marca a conta; abrir de novo começa nela", async () => {
    const u = userEvent.setup();
    const { unmount } = render(<PerfilDialog contas={contas} onClose={vi.fn()} />);
    await u.click(screen.getByRole("radio", { name: /trabalho/ }));
    await u.click(screen.getByRole("button", { name: "Usar como perfil ativo" }));
    expect(lerPerfis().ativo).toBe("trabalho");
    expect(screen.getByText(/Este é o perfil ativo/)).toBeInTheDocument();
    unmount();
    render(<PerfilDialog contas={contas} onClose={vi.fn()} />);
    expect(screen.getByRole("radio", { name: /trabalho/ })).toHaveAttribute("aria-checked", "true");
  });

  it("sem contas, explica onde cadastrar", () => {
    render(<PerfilDialog contas={[]} onClose={vi.fn()} />);
    expect(screen.getByText(/Cadastre uma conta na aba Contas/)).toBeInTheDocument();
  });

  it("armazenamento cheio: avisa em vez de perder o perfil em silêncio", async () => {
    const u = userEvent.setup();
    salvarPerfis({ ativo: "", porConta: {} });
    render(<PerfilDialog contas={contas} onClose={vi.fn()} />);
    const orig = Storage.prototype.setItem;
    Storage.prototype.setItem = () => {
      throw new Error("QuotaExceededError");
    };
    try {
      await u.type(screen.getByLabelText("Nome de exibição"), "x");
      expect(await screen.findByRole("alert")).toHaveTextContent("Não consegui guardar");
    } finally {
      Storage.prototype.setItem = orig;
    }
  });
});

describe("arquivoParaFoto (lib)", () => {
  it("arquivo que não é imagem é recusado com mensagem em português, sem quebrar", async () => {
    const { arquivoParaFoto } = await import("@/lib/foto");
    expect(await arquivoParaFoto(new File(["x"], "notas.txt", { type: "text/plain" }))).toEqual({ ok: false, erro: "Escolha um arquivo de imagem." });
  });
  it("HEIC fora do app do Mac explica o caminho em vez de falhar calado", async () => {
    const { arquivoParaFoto } = await import("@/lib/foto");
    const r = await arquivoParaFoto(new File(["x"], "IMG_1.HEIC", { type: "image/heic" }));
    expect(r.ok).toBe(false);
    expect(r.ok === false && r.erro).toMatch(/HEIC só abrem no app do Podium/);
  });
});
