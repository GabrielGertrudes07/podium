import { beforeEach, describe, expect, it, vi } from "vitest";
import { createRef, type ComponentProps } from "react";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Compositor, type CompositorHandle } from "./Compositor";
import { registrarModelos } from "@/lib/modelos";
import type { Effort } from "@contrato/types";
const sessao = { id: "s1", agent: "claude" as const, model: "claude-opus-5-5", effort: "high" as const, folder: "/p/proj" };
function montar(p: Partial<ComponentProps<typeof Compositor>> = {}) {
  const props = {
    session: sessao,
    rodando: false,
    parando: false,
    fila: [],
    onEnviar: vi.fn(async () => true),
    onParar: vi.fn(),
    copiar: vi.fn(async (f: File) => ({ name: f.name, path: `/anexos/${f.name}`, size: f.size })),
    completar: vi.fn(async () => [] as { name: string; path: string }[]),
    ...p,
  } as ComponentProps<typeof Compositor>;
  const ref = createRef<CompositorHandle>();
  const r = render(<Compositor ref={ref} {...props} />);
  return { ...r, props, ref, caixa: () => screen.getByRole("textbox", { name: "Mensagem para a sessão" }) as HTMLTextAreaElement };
}
const png = (nome = "print.png", tam = 10) => new File([new Uint8Array(tam)], nome, { type: "image/png" });

describe("Compositor", () => {
  beforeEach(() => localStorage.clear());

  it("Enter envia; Shift+Enter quebra a linha; o campo limpa depois do envio", async () => {
    const u = userEvent.setup();
    const { props, caixa } = montar();
    await u.type(caixa(), "linha 1{Shift>}{Enter}{/Shift}linha 2");
    expect(caixa().value).toBe("linha 1\nlinha 2");
    await u.keyboard("{Enter}");
    await waitFor(() => expect(props.onEnviar).toHaveBeenCalledWith("linha 1\nlinha 2", []));
    await waitFor(() => expect(caixa().value).toBe(""));
  });

  it("não envia mensagem vazia nem só espaços", async () => {
    const u = userEvent.setup();
    const { props, caixa } = montar();
    await u.type(caixa(), "   {Enter}");
    expect(props.onEnviar).not.toHaveBeenCalled();
    expect((screen.getByRole("button", { name: "Enviar" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("envio que falha mantém o texto digitado (nada se perde)", async () => {
    const u = userEvent.setup();
    const { props, caixa } = montar({ onEnviar: vi.fn(async () => false) });
    await u.type(caixa(), "importante{Enter}");
    await waitFor(() => expect(props.onEnviar).toHaveBeenCalled());
    expect(caixa().value).toBe("importante");
  });

  it("com turno em andamento e campo vazio o botão vira Parar; Esc também para", async () => {
    const u = userEvent.setup();
    const { props, caixa } = montar({ rodando: true });
    await u.click(screen.getByRole("button", { name: "Parar" }));
    expect(props.onParar).toHaveBeenCalledTimes(1);
    caixa().focus();
    await u.keyboard("{Escape}");
    expect(props.onParar).toHaveBeenCalledTimes(2);
  });

  it("com turno em andamento e texto digitado o botão envia para a fila (não para)", async () => {
    const u = userEvent.setup();
    const { props, caixa } = montar({ rodando: true });
    await u.type(caixa(), "depois");
    await u.click(screen.getByRole("button", { name: "Enviar para a fila" }));
    expect(props.onEnviar).toHaveBeenCalledWith("depois", []);
    expect(props.onParar).not.toHaveBeenCalled();
  });

  it("colar imagem vira bloco de imagem (base64) com miniatura, dá para tirar, e sai junto com a mensagem", async () => {
    const u = userEvent.setup();
    const { props, caixa } = montar();
    fireEvent.paste(caixa(), { clipboardData: { files: [png("colada.png", 4)], items: [], types: ["Files"] } });
    const mini = await screen.findByRole("img", { name: "colada.png" });
    expect(mini.getAttribute("src")).toMatch(/^data:image\/png;base64,/);
    await u.click(screen.getByRole("button", { name: "Tirar o anexo colada.png" }));
    expect(screen.queryByRole("img", { name: "colada.png" })).toBeNull();

    fireEvent.paste(caixa(), { clipboardData: { files: [png("outra.png", 4)], items: [], types: ["Files"] } });
    await screen.findByRole("img", { name: "outra.png" });
    await u.click(screen.getByRole("button", { name: "Enviar" }));
    await waitFor(() => expect(props.onEnviar).toHaveBeenCalled());
    const [texto, anexos] = (props.onEnviar as ReturnType<typeof vi.fn>).mock.calls[0];
    expect(texto).toBe("");
    expect(anexos).toEqual([{ name: "outra.png", media_type: "image/png", data: expect.any(String) }]);
  });

  it("PNG de 8,3 MB (no desktop) é reduzido e vai como bloco de imagem com miniatura, sem cair no cartão genérico (plano 170)", async () => {
    vi.stubGlobal("createImageBitmap", vi.fn().mockResolvedValue({ width: 5000, height: 4000, close: vi.fn() }));
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn(), fillRect: vi.fn() } as unknown as CanvasRenderingContext2D);
    vi.spyOn(HTMLCanvasElement.prototype, "toBlob").mockImplementation((cb) => cb(new Blob([new Uint8Array(900_000)], { type: "image/jpeg" })));
    const u = userEvent.setup();
    const { props, ref } = montar({ session: { ...sessao, id: "s-8mb" } });
    await waitFor(async () => {
      await ref.current!.receberArquivos([png("captura.png", 8_300_000)]);
    });
    expect(props.copiar).not.toHaveBeenCalled();
    await screen.findByRole("img", { name: "captura.jpg" });
    await u.click(screen.getByRole("button", { name: "Enviar" }));
    await waitFor(() => expect(props.onEnviar).toHaveBeenCalled());
    expect((props.onEnviar as ReturnType<typeof vi.fn>).mock.calls[0][1]).toEqual([{ name: "captura.jpg", media_type: "image/jpeg", data: expect.any(String) }]);
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("imagem grande, PDF, .zip e .csv vão pela cópia do daemon (caminho), cada um com seu chip de tipo e tamanho", async () => {
    const { props, ref } = montar({ session: { ...sessao, id: "s-tipos" } }); // id próprio: anexos pendentes ficam na memória por sessão
    const grande = png("enorme.png", 5 * 1024 * 1024 + 1);
    const pdf = new File([new Uint8Array(3)], "doc.pdf", { type: "application/pdf" });
    const zip = new File([new Uint8Array(2048)], "x.zip", { type: "application/zip" });
    const csv = new File(["a,b\n1,2"], "tabela.csv", { type: "text/csv" });
    const semTipo = new File(["x"], "Makefile", { type: "" });
    let r: { ok: number; erros: string[] } = { ok: 0, erros: [] };
    await waitFor(async () => {
      r = await ref.current!.receberArquivos([grande, pdf, zip, csv, semTipo]);
    });
    expect(props.copiar).toHaveBeenCalledTimes(5);
    expect(r).toEqual({ ok: 5, erros: [] });
    const chips = screen.getAllByTestId("anexo-chip");
    const chipZip = chips.find((c) => c.textContent?.includes("x.zip"))!;
    expect(chipZip.textContent).toContain("2 KB");
    expect(within(chipZip).getByRole("img", { name: "Arquivo compactado" })).toBeInTheDocument();
    expect(within(chips.find((c) => c.textContent?.includes("tabela.csv"))!).getByRole("img", { name: "Planilha" })).toBeInTheDocument();
    expect(within(chips.find((c) => c.textContent?.includes("doc.pdf"))!).getByRole("img", { name: "PDF" })).toBeInTheDocument();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("arquivo acima de 20 MB: erro claro com o tamanho, sem copiar nem anexar", async () => {
    const { props, ref } = montar({ session: { ...sessao, id: "s-grande" } });
    const enorme = new File([new Uint8Array(1)], "dump.zip", { type: "application/zip" });
    Object.defineProperty(enorme, "size", { value: 25 * 1024 * 1024 });
    let r: { ok: number; erros: string[] } = { ok: 0, erros: [] };
    await waitFor(async () => {
      r = await ref.current!.receberArquivos([enorme]);
    });
    expect(props.copiar).not.toHaveBeenCalled();
    expect(r.ok).toBe(0);
    expect(r.erros[0]).toContain("dump.zip");
    expect((await screen.findByRole("alert")).textContent).toContain("25 MB e passa de 20 MB");
    expect(screen.queryByTestId("anexo-chip")).toBeNull();
  });

  it("'/' lista comandos e Tab completa; modelo e esforço aparecem só como informação", async () => {
    const u = userEvent.setup();
    const { caixa } = montar();
    // plano 79 (F): o mesmo texto do cabeçalho (esforço em português), não o "high" cru
    expect(screen.getByTestId("compositor-modelo").textContent).toMatch(/Alto$/);
    expect(screen.queryByText("high")).toBeNull();
    // e os botões têm texto visível, não só ícone
    expect(screen.getByRole("button", { name: "Enviar" }).textContent).toBe("Enviar");
    await u.type(caixa(), "/comp");
    expect(screen.getByRole("option", { name: /\/compact/ })).toBeTruthy();
    await u.keyboard("{Tab}");
    expect(caixa().value).toBe("/compact ");
  });

  it("'@' completa pastas a partir da pasta da sessão", async () => {
    const u = userEvent.setup();
    const completar = vi.fn(async () => [{ name: "components", path: "/p/proj/src/components" }]);
    const { caixa } = montar({ completar });
    await u.type(caixa(), "veja @src/co");
    await waitFor(() => expect(completar).toHaveBeenCalledWith("/p/proj/src/co"));
    await u.click(await screen.findByRole("option", { name: /components/ }));
    expect(caixa().value).toBe("veja @src/components/");
  });

  it("sessão encerrada: campo desligado com o motivo", () => {
    const { caixa } = montar({ desabilitado: "Sessão encerrada: só dá para ler a conversa." });
    expect(caixa().disabled).toBe(true);
    expect(caixa().placeholder).toContain("encerrada");
  });
  it("o que o dono digita enquanto o envio está em andamento não é apagado quando o envio termina", async () => {
    const u = userEvent.setup();
    let concluir: (ok: boolean) => void = () => {};
    const onEnviar = vi.fn(() => new Promise<boolean>((r) => (concluir = r)));
    const { caixa } = montar({ onEnviar });
    await u.type(caixa(), "primeira{Enter}");
    await waitFor(() => expect(onEnviar).toHaveBeenCalled());
    await u.type(caixa(), "já digitando a segunda");
    concluir(true);
    await waitFor(() => expect(caixa().value).toBe("primeirajá digitando a segunda"));
  });

  it("anexo colado durante o envio fica; só os anexos enviados saem", async () => {
    const u = userEvent.setup();
    let concluir: (ok: boolean) => void = () => {};
    const onEnviar = vi.fn(() => new Promise<boolean>((r) => (concluir = r)));
    const { caixa } = montar({ onEnviar });
    fireEvent.paste(caixa(), { clipboardData: { files: [png("um.png", 4)], items: [], types: ["Files"] } });
    await screen.findByRole("img", { name: "um.png" });
    await u.click(screen.getByRole("button", { name: "Enviar" }));
    await waitFor(() => expect(onEnviar).toHaveBeenCalled());
    fireEvent.paste(caixa(), { clipboardData: { files: [png("dois.png", 4)], items: [], types: ["Files"] } });
    await screen.findByRole("img", { name: "dois.png" });
    concluir(true);
    await waitFor(() => expect(screen.queryByRole("img", { name: "um.png" })).toBeNull());
    expect(screen.getByRole("img", { name: "dois.png" })).toBeTruthy();
  });

  it("rodapé: 'O Claude é uma IA e pode cometer erros.' e a dica de teclado no placeholder", () => {
    const { caixa } = montar();
    expect(screen.getByTestId("aviso-ia").textContent).toBe("O Claude é uma IA e pode cometer erros.");
    expect(screen.queryByTestId("dica-compositor")).not.toBeInTheDocument();
    expect(caixa().getAttribute("placeholder")).toMatch(/Enter envia/);
  });

  it("sessão do Codex: 'O Codex é uma IA e pode cometer erros.'", () => {
    montar({ session: { id: "s1", agent: "codex", model: "gpt-5.5", effort: "high", folder: "/tmp" } });
    expect(screen.getByTestId("aviso-ia").textContent).toBe("O Codex é uma IA e pode cometer erros.");
  });

  it("no celular o '+' existe, com 44 px, ao lado de câmera e galeria", () => {
    montar({ celular: true });
    expect(screen.getByTestId("botao-anexar").className).toContain("h-11");
    expect(screen.getByRole("button", { name: "Tirar foto" })).toBeInTheDocument();
  });

  // Plano 88 (A): o seletor troca modelo e esforço pelo PATCH; vale na próxima mensagem; turno rodando = só leitura.
  describe("seletor de modelo e esforço", () => {
    const catalogo = [
      { id: "claude-opus-5-5", agent: "claude" as const, label: "Opus 5.5", context_window: 200000, has_price: true, efforts: ["low", "medium", "high", "xhigh", "max"] as Effort[] },
      // Sonnet de teste só até Alto: serve para provar o ajuste de esforço (o Sonnet 5.5 real aceita max; ver prices.json do daemon)
      { id: "claude-sonnet-5-5", agent: "claude" as const, label: "Sonnet 5.5", context_window: 200000, has_price: true, efforts: ["low", "medium", "high"] as Effort[] },
      { id: "gpt-5.5", agent: "codex" as const, label: "GPT-5.5", context_window: 400000, has_price: true },
    ];
    it("fica FORA da caixa do compositor, junto do chip de permissões, que não está dentro do menu", async () => {
      registrarModelos(catalogo);
      const u = userEvent.setup();
      montar({ onTrocarModelo: vi.fn(async () => {}) });
      const caixa = screen.getByLabelText("Mensagem para a sessão").closest("div[class*='rounded-[24px]']") as HTMLElement;
      expect(caixa.contains(screen.getByTestId("compositor-modelo"))).toBe(false);
      expect(caixa.contains(screen.getByTestId("chip-permissoes"))).toBe(false);
      expect(caixa.contains(screen.getByRole("button", { name: "Enviar" }))).toBe(true);
      expect(screen.getByTestId("chip-permissoes").textContent).toBe("Permissões"); // modo ainda desconhecido: não inventa "Manual"
      await u.click(screen.getByTestId("compositor-modelo"));
      expect(screen.getByTestId("menu-modelo").contains(screen.getByTestId("chip-permissoes"))).toBe(false);
      expect(screen.getByTestId("menu-modelo").textContent).not.toMatch(/Permiss/);
    });

    it("menu principal: só o modelo atual, Esforço e Mais modelos; sem 'Contexto de 200 mil tokens'", async () => {
      registrarModelos(catalogo);
      const u = userEvent.setup();
      montar({ onTrocarModelo: vi.fn(async () => {}) });
      const gatilho = screen.getByTestId("compositor-modelo");
      expect(gatilho.textContent).toContain("Opus 5.5");
      expect(gatilho.textContent).toContain("· Alto");
      await u.click(gatilho);
      const menu = screen.getByTestId("menu-modelo");
      expect(screen.getAllByRole("menuitemradio")).toHaveLength(1);
      expect(screen.getByRole("menuitemradio", { name: /Opus 5.5/ })).toHaveAttribute("aria-checked", "true");
      expect(screen.getByTestId("item-esforco").textContent).toContain("Alto");
      expect(screen.getByTestId("item-mais-modelos")).toBeInTheDocument();
      expect(screen.queryByRole("menuitemradio", { name: /Sonnet/ })).toBeNull();
      expect(menu.textContent).not.toMatch(/Contexto de/);
    });

    it("submenu de esforço troca o esforço (PATCH com effort) e mostra Recomendado e o aviso do máximo", async () => {
      registrarModelos(catalogo);
      const u = userEvent.setup();
      const onTrocarModelo = vi.fn(async () => {});
      montar({ onTrocarModelo });
      await u.click(screen.getByTestId("compositor-modelo"));
      await u.click(screen.getByTestId("item-esforco"));
      const sub = screen.getByTestId("submenu-esforco");
      expect(sub.textContent).toMatch(/Mais esforço = respostas mais completas/);
      expect(screen.getByRole("menuitemradio", { name: /Médio/ }).textContent).toContain("Recomendado");
      expect(screen.getByRole("menuitemradio", { name: /Extra/ }).textContent).toContain("usa bem mais");
      await u.click(screen.getByRole("menuitemradio", { name: /Extra/ }));
      expect(onTrocarModelo).toHaveBeenCalledWith({ effort: "xhigh" });
      expect(screen.queryByTestId("menu-modelo")).toBeNull();
    });

    // Plano 14: os cinco níveis aparecem para o modelo que os declara, com rótulos Baixo/Médio/Alto/Extra/Máx.
    it("submenu de esforço mostra os 5 níveis do Opus e Máx envia effort max", async () => {
      registrarModelos(catalogo);
      const u = userEvent.setup();
      const onTrocarModelo = vi.fn(async () => {});
      montar({ onTrocarModelo });
      await u.click(screen.getByTestId("compositor-modelo"));
      await u.click(screen.getByTestId("item-esforco"));
      const nomes = within(screen.getByTestId("submenu-esforco")).getAllByRole("menuitemradio").map((b) => b.textContent?.replace(/Recomendado|usa (bem|muito) mais dos limites|✓/g, "").trim());
      expect(nomes).toEqual(["Baixo", "Médio", "Alto", "Extra", "Máx"]);
      expect(screen.getByRole("menuitemradio", { name: /Máx/ }).textContent).toContain("usa muito mais dos limites");
      await u.click(screen.getByRole("menuitemradio", { name: /Máx/ }));
      expect(onTrocarModelo).toHaveBeenCalledWith({ effort: "max" });
    });

    it("os submenus Esforço e Mais modelos abrem PARA CIMA (ancorados embaixo) e rolam se faltar espaço", async () => {
      registrarModelos(catalogo);
      const u = userEvent.setup();
      montar({ onTrocarModelo: vi.fn(async () => {}) });
      await u.click(screen.getByTestId("compositor-modelo"));
      for (const item of ["item-esforco", "item-mais-modelos"]) {
        await u.click(screen.getByTestId(item));
        const flut = screen.getByTestId("submenu-flutuante");
        expect(flut.className).toContain("bottom-0");
        expect(flut.className).not.toContain("top-0");
        expect(flut.className).toMatch(/max-h-/);
        expect(flut.className).toContain("overflow-y-auto");
      }
    });

    it("sonnet de teste (até Alto): o submenu só mostra os níveis do modelo atual", async () => {
      registrarModelos(catalogo);
      const u = userEvent.setup();
      montar({ onTrocarModelo: vi.fn(async () => {}), session: { id: "s1", agent: "claude", model: "claude-sonnet-5-5", effort: "high", folder: "/tmp" } });
      await u.click(screen.getByTestId("compositor-modelo"));
      await u.click(screen.getByTestId("item-esforco"));
      expect(within(screen.getByTestId("submenu-esforco")).getAllByRole("menuitemradio")).toHaveLength(3);
      expect(screen.queryByRole("menuitemradio", { name: /Máx|Extra/ })).toBeNull();
    });

    it("trocar para um modelo que não aceita o esforço atual manda o maior aceito ≤ atual e avisa em uma linha", async () => {
      registrarModelos(catalogo);
      const u = userEvent.setup();
      const onTrocarModelo = vi.fn(async () => {});
      montar({ onTrocarModelo, session: { id: "s1", agent: "claude", model: "claude-opus-5-5", effort: "max", folder: "/tmp" } });
      await u.click(screen.getByTestId("compositor-modelo"));
      await u.click(screen.getByTestId("item-mais-modelos"));
      await u.click(screen.getByRole("menuitemradio", { name: /Sonnet 5.5/ }));
      expect(onTrocarModelo).toHaveBeenCalledWith({ model: "claude-sonnet-5-5", effort: "high" });
      expect(screen.getByTestId("aviso-esforco").textContent).toBe("Esforço ajustado para Alto: Sonnet 5.5 não aceita Máx.");
    });

    it("trocar para um modelo que aceita o esforço atual NÃO manda effort", async () => {
      registrarModelos(catalogo);
      const u = userEvent.setup();
      const onTrocarModelo = vi.fn(async () => {});
      montar({ onTrocarModelo, session: { id: "s1", agent: "claude", model: "claude-opus-5-5", effort: "medium", folder: "/tmp" } });
      await u.click(screen.getByTestId("compositor-modelo"));
      await u.click(screen.getByTestId("item-mais-modelos"));
      await u.click(screen.getByRole("menuitemradio", { name: /Sonnet 5.5/ }));
      expect(onTrocarModelo).toHaveBeenCalledWith({ model: "claude-sonnet-5-5" });
    });

    it("Mais modelos lista só os outros do agente e troca o modelo", async () => {
      registrarModelos(catalogo);
      const u = userEvent.setup();
      const onTrocarModelo = vi.fn(async () => {});
      montar({ onTrocarModelo });
      await u.click(screen.getByTestId("compositor-modelo"));
      await u.click(screen.getByTestId("item-mais-modelos"));
      expect(screen.queryByRole("menuitemradio", { name: /GPT-5.5/ })).toBeNull(); // modelo do Codex não aparece numa sessão Claude
      expect(within(screen.getByTestId("submenu-modelos")).queryByRole("menuitemradio", { name: /Opus 5.5/ })).toBeNull(); // o atual fica no menu principal
      await u.click(screen.getByRole("menuitemradio", { name: /Sonnet 5.5/ }));
      expect(onTrocarModelo).toHaveBeenCalledWith({ model: "claude-sonnet-5-5" });
    });

    it("com turno em andamento o modelo troca na hora e o esforço é agendado (plano 103)", async () => {
      registrarModelos(catalogo);
      const u = userEvent.setup();
      const onTrocarModelo = vi.fn(async () => {});
      montar({ onTrocarModelo, rodando: true });
      await u.click(screen.getByTestId("compositor-modelo"));
      expect(screen.getByTestId("menu-modelo").textContent).toContain("o modelo troca na hora");
      expect(screen.getByTestId("menu-modelo").textContent).toContain("esforço vale a partir da próxima parada");
      await u.click(screen.getByTestId("item-mais-modelos"));
      const opcao = screen.getByRole("menuitemradio", { name: /Sonnet 5.5/ }) as HTMLButtonElement;
      expect(opcao.disabled).toBe(false);
      await u.click(opcao);
      expect(onTrocarModelo).toHaveBeenCalledWith({ model: "claude-sonnet-5-5" });
    });

    it("esforço agendado (pending_change) aparece no gatilho e no menu", async () => {
      registrarModelos(catalogo);
      const u = userEvent.setup();
      montar({ rodando: true, onTrocarModelo: vi.fn(async () => {}), session: { ...sessao, effort: "high" as const, pending_change: { effort: "low" } } });
      expect(screen.getByTestId("compositor-modelo").textContent).toContain("agendado");
      await u.click(screen.getByTestId("compositor-modelo"));
      expect(screen.getByTestId("esforco-agendado").textContent).toMatch(/Esforço agendado: Baixo/i);
    });

    it("troca recusada pelo daemon mostra o motivo no painel, que continua aberto", async () => {
      registrarModelos(catalogo);
      const u = userEvent.setup();
      montar({ onTrocarModelo: vi.fn(async () => { throw new Error("modelo fora do catálogo"); }) });
      await u.click(screen.getByTestId("compositor-modelo"));
      await u.click(screen.getByTestId("item-mais-modelos"));
      await u.click(screen.getByRole("menuitemradio", { name: /Sonnet 5.5/ }));
      expect((await screen.findByTestId("erro-modelo")).textContent).toContain("modelo fora do catálogo");
      expect(screen.getByTestId("menu-modelo")).toBeInTheDocument();
    });

    it("Esc no submenu volta ao menu; Esc no menu fecha e o foco volta ao botão; seta para a direita abre o submenu", async () => {
      registrarModelos(catalogo);
      const u = userEvent.setup();
      montar({ onTrocarModelo: vi.fn(async () => {}) });
      await u.click(screen.getByTestId("compositor-modelo"));
      screen.getByTestId("item-esforco").focus();
      await u.keyboard("{ArrowRight}");
      expect(screen.getByTestId("submenu-esforco")).toBeInTheDocument();
      await u.keyboard("{Escape}");
      expect(screen.queryByTestId("submenu-esforco")).toBeNull();
      expect(screen.getByTestId("menu-modelo")).toBeInTheDocument();
      await u.keyboard("{Escape}");
      expect(screen.queryByTestId("menu-modelo")).toBeNull();
      expect(screen.getByTestId("compositor-modelo")).toHaveFocus();
    });

    it("chip de permissões sem onTrocarPermissao é só leitura: explica e não oferece opções", async () => {
      const u = userEvent.setup();
      montar({ onTrocarModelo: vi.fn(async () => {}) });
      await u.click(screen.getByTestId("chip-permissoes"));
      expect(screen.getByTestId("explicacao-permissoes")).toBeTruthy();
      expect(screen.queryByRole("menuitemradio")).toBeNull();
    });

    it("chip mostra o modo REAL: Bypass quando permission_mode=bypassPermissions", () => {
      montar({ session: { ...sessao, permission_mode: "bypassPermissions" } as never, onTrocarPermissao: vi.fn(async () => {}) });
      expect(screen.getByTestId("chip-permissoes").textContent).toBe("Bypass");
    });

    it("Codex não mostra o chip de permissões", () => {
      montar({ session: { ...sessao, agent: "codex" } as never, onTrocarPermissao: vi.fn(async () => {}) });
      expect(screen.queryByTestId("chip-permissoes")).toBeNull();
    });

    it("trocar para um modo mais restrito chama a API na hora, sem confirmação", async () => {
      const u = userEvent.setup();
      const onTrocarPermissao = vi.fn(async () => {});
      montar({ session: { ...sessao, permission_mode: "bypassPermissions" } as never, onTrocarPermissao });
      await u.click(screen.getByTestId("chip-permissoes"));
      await u.click(screen.getByRole("menuitemradio", { name: /Aceitar edições/ }));
      expect(onTrocarPermissao).toHaveBeenCalledWith("acceptEdits");
      expect(screen.queryByTestId("confirmar-bypass")).toBeNull();
    });

    it("ligar o bypass pede confirmação: sem confirmar não chama a API; confirmando chama", async () => {
      const u = userEvent.setup();
      const onTrocarPermissao = vi.fn(async () => {});
      montar({ session: { ...sessao, permission_mode: "default" } as never, onTrocarPermissao });
      await u.click(screen.getByTestId("chip-permissoes"));
      await u.click(screen.getByRole("menuitemradio", { name: /Bypass/ }));
      expect(screen.getByTestId("confirmar-bypass").textContent).toMatch(/agir sem perguntar/);
      await u.click(screen.getByRole("button", { name: "Cancelar" }));
      expect(onTrocarPermissao).not.toHaveBeenCalled();
      await u.click(screen.getByRole("menuitemradio", { name: /Bypass/ }));
      await u.click(screen.getByRole("button", { name: "Ligar bypass" }));
      expect(onTrocarPermissao).toHaveBeenCalledWith("bypassPermissions");
    });

    it("mostra o erro quando o daemon recusa a troca e mantém o menu aberto", async () => {
      const u = userEvent.setup();
      const onTrocarPermissao = vi.fn(async () => { throw new Error("o claude recusou o modo"); });
      montar({ session: { ...sessao, permission_mode: "default" } as never, onTrocarPermissao });
      await u.click(screen.getByTestId("chip-permissoes"));
      await u.click(screen.getByRole("menuitemradio", { name: /Plano/ }));
      expect((await screen.findByTestId("erro-permissoes")).textContent).toMatch(/recusou/);
    });

    it("no celular o painel vira folha de baixo (fundo escurecido) e o gatilho tem 44 px", async () => {
      registrarModelos(catalogo);
      const u = userEvent.setup();
      montar({ celular: true, onTrocarModelo: vi.fn(async () => {}) });
      const gatilho = screen.getByTestId("compositor-modelo");
      expect(gatilho.className).toContain("h-11");
      await u.click(gatilho);
      expect(screen.getByTestId("folha-fundo")).toBeInTheDocument();
      expect(screen.getByTestId("popover-compositor").getAttribute("data-folha")).toBe("true");
    });
  });

  // Plano 88 (C): menu "+", arrastar e soltar na caixa, limite claro.
  describe("anexos", () => {
    it("o '+' abre o menu com o upload (⌘U); 'Colar print' saiu e o texto de ajuda traz o limite", async () => {
      const u = userEvent.setup();
      montar();
      await u.click(screen.getByTestId("botao-anexar"));
      const menu = screen.getByTestId("menu-anexo");
      expect(menu.textContent).toContain("Fazer upload ou adicionar arquivo…");
      expect(menu.textContent).toContain("⌘U");
      expect(menu.textContent).not.toContain("Colar print");
      expect(menu.textContent).toContain("Arraste para cá ou cole com ⌘V. Até 20 MB por arquivo.");
    });

    it("escolher pelo seletor de arquivos anexa a imagem com miniatura removível", async () => {
      const u = userEvent.setup();
      montar();
      const entrada = screen.getByTestId("entrada-arquivo") as HTMLInputElement;
      await u.upload(entrada, png("foto.png", 4));
      const mini = await screen.findByRole("img", { name: "foto.png" });
      expect(mini).toBeInTheDocument();
      await u.click(screen.getByRole("button", { name: "Tirar o anexo foto.png" }));
      expect(screen.queryByRole("img", { name: "foto.png" })).toBeNull();
    });

    it("soltar arquivo na caixa anexa uma vez só (o drop não sobe para a tela) e mostra o realce enquanto arrasta", async () => {
      montar();
      const caixa = screen.getByTestId("caixa-compositor");
      const subiu = vi.fn();
      document.body.addEventListener("drop", subiu); // acima da raiz do React: só chega se o stopPropagation falhar
      const dados = { types: ["Files"], files: [png("solto.png", 4)] };
      fireEvent.dragOver(caixa, { dataTransfer: dados });
      expect(caixa.getAttribute("data-arrastando")).toBe("true");
      expect(screen.getByTestId("soltar-aqui").textContent).toContain("20 MB");
      fireEvent.drop(caixa, { dataTransfer: dados });
      expect(await screen.findAllByRole("img", { name: "solto.png" })).toHaveLength(1);
      expect(caixa.getAttribute("data-arrastando")).toBeNull();
      expect(subiu).not.toHaveBeenCalled();
      document.body.removeEventListener("drop", subiu);
    });

    it("arrastar texto (sem arquivo) não ativa o realce", () => {
      montar();
      const caixa = screen.getByTestId("caixa-compositor");
      fireEvent.dragOver(caixa, { dataTransfer: { types: ["text/plain"], files: [] } });
      expect(caixa.getAttribute("data-arrastando")).toBeNull();
    });

    it("sessão encerrada: soltar arquivo não anexa", () => {
      montar({ desabilitado: "Sessão encerrada" });
      const caixa = screen.getByTestId("caixa-compositor");
      fireEvent.drop(caixa, { dataTransfer: { types: ["Files"], files: [png("x.png", 4)] } });
      expect(screen.queryByRole("img", { name: "x.png" })).toBeNull();
    });
  });

  it("nenhum botão de gravação de voz aparece, com ou sem o app do Mac", () => {
    montar();
    expect(screen.queryByRole("button", { name: /gravar|voz/i })).not.toBeInTheDocument();
  });

  describe("parar e enviar a fila (plano 92)", () => {
    const na = (t: string, i = 1) => ({ id: `f${i}`, texto: t, anexos: [] });

    it("plano 167: Cmd+Enter com o compositor vazio e fila não vazia é 'enviar agora' (sem enviar texto novo)", async () => {
      const u = userEvent.setup();
      const onEnviar = vi.fn(async () => true);
      const onI = vi.fn();
      const { caixa } = montar({ session: { ...sessao, effort: "high" as const, id: "s-plano167" }, rodando: true, fila: [na("a")], onEnviar, onPararEEnviarFila: onI });
      caixa().focus();
      await u.keyboard("{Meta>}{Enter}{/Meta}");
      expect(onI).toHaveBeenCalledTimes(1);
      expect(onEnviar).not.toHaveBeenCalled();
    });

    it("Cmd+Enter com turno rodando põe o texto na fila e depois interrompe", async () => {
      const u = userEvent.setup();
      const ordem: string[] = [];
      const onEnviar = vi.fn(async () => (ordem.push("enviar"), true));
      const onI = vi.fn(() => void ordem.push("interromper"));
      const { caixa } = montar({ session: { ...sessao, effort: "high" as const, id: "s-plano08" }, rodando: true, fila: [na("a")], onEnviar, onPararEEnviarFila: onI });
      await u.type(caixa(), "urgente");
      await u.keyboard("{Meta>}{Enter}{/Meta}");
      await waitFor(() => expect(onI).toHaveBeenCalled());
      expect(onEnviar).toHaveBeenCalledWith("urgente", []);
      expect(ordem).toEqual(["enviar", "interromper"]);
    });

    it("Esc com fila é 'parar e enviar a fila'; sem fila é só Parar", async () => {
      const u = userEvent.setup();
      const onI = vi.fn();
      const { caixa, rerender, props } = montar({ rodando: true, fila: [na("a")], onPararEEnviarFila: onI });
      caixa().focus();
      await u.keyboard("{Escape}");
      expect(onI).toHaveBeenCalledTimes(1);
      expect(props.onParar).not.toHaveBeenCalled();
      rerender(<Compositor {...props} rodando fila={[]} onPararEEnviarFila={onI} />);
      caixa().focus();
      await u.keyboard("{Escape}");
      expect(props.onParar).toHaveBeenCalledTimes(1);
      expect(onI).toHaveBeenCalledTimes(1);
    });

    it("Cmd+Enter sem turno rodando não interrompe e o placeholder só cita o atalho com turno rodando", async () => {
      const u = userEvent.setup();
      const onI = vi.fn();
      const { caixa, rerender, props } = montar({ rodando: false, onPararEEnviarFila: onI });
      await u.type(caixa(), "x");
      await u.keyboard("{Meta>}{Enter}{/Meta}");
      expect(onI).not.toHaveBeenCalled();
      expect(caixa().getAttribute("placeholder")).not.toContain("⌘Enter");
      rerender(<Compositor {...props} rodando onPararEEnviarFila={onI} />);
      expect(caixa().getAttribute("placeholder")).toContain("⌘Enter para e envia");
    });
  });
});

describe("Compositor com pergunta pendente (plano 239)", () => {
  beforeEach(() => localStorage.clear());

  it("avisa e envia como resposta (sem enfileirar)", async () => {
    const u = userEvent.setup();
    const responder = vi.fn(async () => {});
    const { props, caixa } = montar({
      perguntaPendente: { pergunta: "Qual banco?", responder },
      fila: [{ id: "m1", texto: "oi", anexos: 0 }] as never,
    });
    expect(screen.getByTestId("aviso-pergunta").textContent).toContain("Há uma pergunta aberta acima: responda ali.");
    expect(screen.queryByRole("button", { name: "Enviar como resposta" })).toBeNull();
    await u.type(caixa(), "Postgres");
    await u.click(screen.getByRole("button", { name: "Enviar como resposta" }));
    await waitFor(() => expect(responder).toHaveBeenCalledWith("Postgres"));
    expect(props.onEnviar).not.toHaveBeenCalled();
    await waitFor(() => expect(caixa().value).toBe(""));
  });

  it("com várias perguntas só avisa: não oferece enviar como resposta", async () => {
    const u = userEvent.setup();
    const { caixa } = montar({ perguntaPendente: { responder: vi.fn(async () => {}) } });
    await u.type(caixa(), "texto");
    expect(screen.getByTestId("aviso-pergunta")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Enviar como resposta" })).toBeNull();
  });

  it("sem pergunta pendente não há aviso", () => {
    montar();
    expect(screen.queryByTestId("aviso-pergunta")).toBeNull();
  });
});
