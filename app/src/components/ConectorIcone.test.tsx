// Plano 43: a lista de Conectores do menu "+" mostra o ícone que o daemon serve e cai para a inicial do SERVIÇO (nunca "C" de
// claude.ai) quando não há ícone, quando a busca falha ou quando a imagem não decodifica.
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ConectorSessao } from "@contrato/types";
import { ConectorIcone } from "./ConectorIcone";
import { MenuMais, type MenuMaisDados } from "./chat/MenuMais";
import { corDoConector, inicialDoConector, limparCacheDeIcones, nomeDoServico } from "@/lib/conectorIcone";

const PNG = "data:image/png;base64,iVBORw0KGgo=";

describe("inicial e cor do conector", () => {
  it.each([
    ["claude.ai HubSpot", "HubSpot", "H"],
    ["claude.ai Box", "Box", "B"],
    ["claude.ai  atlassian", "atlassian", "A"],
    ["plugin:docs:context7", "context7", "C"],
    ["plugin:figma", "figma", "F"],
    ["github", "github", "G"],
    ["claude.ai Éxito", "Éxito", "É"],
    ["claude.ai ", "claude.ai", "C"],
    ["--", "--", "?"],
  ])("%s → serviço %s, inicial %s", (nome, servico, inicial) => {
    expect(nomeDoServico(nome)).toBe(servico);
    expect(inicialDoConector(nome)).toBe(inicial);
  });

  it("a cor é estável por serviço e não depende da origem", () => {
    expect(corDoConector("claude.ai HubSpot")).toBe(corDoConector("HubSpot"));
    expect(corDoConector("claude.ai HubSpot")).toBe(corDoConector("claude.ai HubSpot"));
    expect(new Set(["HubSpot", "Box", "Asana", "Atlassian", "Gmail", "Drive"].map(corDoConector)).size).toBeGreaterThan(1);
  });
});

describe("<ConectorIcone>", () => {
  beforeEach(() => limparCacheDeIcones());

  it("mostra a inicial na hora e troca pela imagem (alt com o nome) quando ela chega", async () => {
    let entregar!: (v: string | null) => void;
    const carregar = vi.fn(() => new Promise<string | null>((r) => (entregar = r)));
    render(<ConectorIcone id="hub" nome="claude.ai HubSpot" carregar={carregar} />);
    expect(screen.getByTestId("conector-inicial-hub").textContent).toBe("H");
    entregar(PNG);
    const img = await screen.findByRole("img", { name: "claude.ai HubSpot" });
    expect(img.getAttribute("src")).toBe(PNG);
    expect(img.className).toContain("rounded-[8px]");
    expect(screen.queryByTestId("conector-inicial-hub")).toBeNull();
    expect(carregar).toHaveBeenCalledWith("hub");
  });

  it("sem ícone (null) fica a inicial do serviço", async () => {
    const carregar = vi.fn(async () => null);
    render(<ConectorIcone id="box" nome="claude.ai Box" carregar={carregar} />);
    await waitFor(() => expect(carregar).toHaveBeenCalled());
    await Promise.resolve();
    expect(screen.queryByRole("img")).toBeNull();
    expect(screen.getByTestId("conector-inicial-box").textContent).toBe("B");
  });

  it("falha da busca fica na inicial e não vai para o cache (a próxima abertura tenta de novo)", async () => {
    const carregar = vi.fn().mockRejectedValueOnce(new Error("daemon fora")).mockResolvedValueOnce(PNG);
    const { unmount } = render(<ConectorIcone id="asana" nome="claude.ai Asana" carregar={carregar} />);
    await waitFor(() => expect(carregar).toHaveBeenCalledTimes(1));
    expect(screen.getByTestId("conector-inicial-asana").textContent).toBe("A");
    unmount();
    render(<ConectorIcone id="asana" nome="claude.ai Asana" carregar={carregar} />);
    expect(await screen.findByRole("img", { name: "claude.ai Asana" })).toBeInTheDocument();
    expect(carregar).toHaveBeenCalledTimes(2);
  });

  it("imagem que não decodifica volta para a inicial", async () => {
    render(<ConectorIcone id="atl" nome="claude.ai Atlassian" carregar={async () => PNG} />);
    fireEvent.error(await screen.findByRole("img", { name: "claude.ai Atlassian" }));
    expect(screen.queryByRole("img")).toBeNull();
    expect(screen.getByTestId("conector-inicial-atl").textContent).toBe("A");
  });

  it("ícone já recebido não é buscado de novo ao reabrir", async () => {
    const carregar = vi.fn(async () => PNG);
    const { unmount } = render(<ConectorIcone id="gh" nome="github" carregar={carregar} />);
    await screen.findByRole("img", { name: "github" });
    unmount();
    render(<ConectorIcone id="gh" nome="github" carregar={carregar} />);
    await screen.findByRole("img", { name: "github" });
    expect(carregar).toHaveBeenCalledTimes(1);
  });
});

describe("menu + › Conectores (plano 43)", () => {
  beforeEach(() => limparCacheDeIcones());

  it("mostra o ícone de quem tem e a inicial do serviço de quem não tem; a lista não espera os ícones", async () => {
    const con = (id: string, nome: string): ConectorSessao => ({ id, nome, origem: "claude.ai", ligado: false, estado: "ok" });
    const icones: Record<string, Promise<string | null>> = {
      hub: Promise.resolve(PNG),
      box: Promise.resolve(null),
      lento: new Promise(() => {}), // nunca chega
    };
    const dados: MenuMaisDados = {
      carregarSkills: vi.fn(async () => []),
      carregarConectores: vi.fn(async () => [con("hub", "claude.ai HubSpot"), con("box", "claude.ai Box"), con("lento", "claude.ai Lento")]),
      ligarConector: vi.fn(),
      autenticarConector: vi.fn(),
      abrirLogin: vi.fn(),
      carregarIcone: vi.fn((id: string) => icones[id]),
    };
    const u = userEvent.setup();
    render(<MenuMais celular={false} rodando={false} dados={dados} onUpload={vi.fn()} onSkill={vi.fn()} registrarEsc={vi.fn()} />);
    await u.click(screen.getByTestId("menu-conectores"));
    expect(await screen.findByRole("switch", { name: "claude.ai Lento" })).toBeInTheDocument();
    expect(screen.getByTestId("conector-inicial-lento").textContent).toBe("L");
    expect(await screen.findByRole("img", { name: "claude.ai HubSpot" })).toHaveAttribute("src", PNG);
    expect(screen.getByTestId("conector-inicial-box").textContent).toBe("B");
    expect(screen.getByTestId("conector-box").textContent).not.toMatch(/^C/);
  });
});
