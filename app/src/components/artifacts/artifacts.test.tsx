// Plano 67d: prévias na conversa (cartão, chip, atualização), painel (abas, versões, fechar) e as regras de "abrir sozinho".
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useRef } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ChatArtifactEvent } from "@contrato/types";
import { ESTADO_VAZIO, type EstadoChat } from "@/lib/chat/estado";
import { ArtifactsProvider, SessaoDoChatProvider, useArtifacts } from "./ArtifactsProvider";
import { BlocoArtifact } from "./BlocoArtifact";
import { SANDBOX_ARTIFACT } from "@/lib/artifacts/srcdoc";
import { PainelArtifact, nomeNoMeio } from "./PainelArtifact";
import { AjusteAbrirPreviaSozinha } from "../configuracoes/dispositivo";
import { useAlimentarArtifacts } from "./useAlimentarArtifacts";
import type { ConexaoChat } from "@/hooks/useChat";

const CFG = { addr: "http://127.0.0.1:7420", token: "t0ken-secreto" };
const SID = "sess-1";

const ev = (o: Partial<ChatArtifactEvent> = {}): ChatArtifactEvent => ({ id: "art_aaaaaaaaaaaa", path: "/p/tela.html", title: "tela.html", type: "html", version: 1, size_class: "inline", bytes: 900, ...o });

function resposta(tipo: string, corpo: string): Response {
  return new Response(corpo, { status: 200, headers: { "X-Artifact-Type": tipo, "Content-Type": tipo === "md" ? "text/markdown" : "text/html; charset=utf-8" } });
}

beforeEach(() => {
  localStorage.clear();
  vi.stubGlobal("fetch", vi.fn(async () => resposta("html", "<!doctype html><html><head></head><body><p>oi</p></body></html>")));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function Cena({ children }: { children: React.ReactNode }) {
  return (
    <ArtifactsProvider>
      <SessaoDoChatProvider value={{ cfg: CFG, sessionId: SID }}>{children}</SessaoDoChatProvider>
    </ArtifactsProvider>
  );
}

/** Registra o evento como o ChatView faria e desenha o bloco. */
function Registra({ e, vivo = true, primeiraVez = true }: { e: ChatArtifactEvent; vivo?: boolean; primeiraVez?: boolean }) {
  const arts = useArtifacts();
  const feito = useRefOnce(() => arts.registrar(SID, e, vivo));
  void feito;
  return <BlocoArtifact ev={e} primeiraVez={primeiraVez} />;
}
function useRefOnce(fn: () => void) {
  const ja = useRef(false);
  if (!ja.current) {
    ja.current = true;
    queueMicrotask(fn);
  }
  return true;
}

describe("BlocoArtifact", () => {
  it("artifact pequeno vira cartão com iframe isolado: sandbox sem same-origin e CSP no srcdoc", async () => {
    render(<Cena><Registra e={ev()} /></Cena>);
    const f = (await screen.findByTestId("artifact-iframe")) as HTMLIFrameElement;
    expect(f.getAttribute("sandbox")).toBe("allow-scripts");
    expect(f.getAttribute("sandbox")).not.toContain("allow-same-origin");
    expect(f.getAttribute("srcdoc")).toContain("Content-Security-Policy");
    expect(f.getAttribute("srcdoc")).toContain("connect-src 'none'");
    expect(f.getAttribute("src")).toBeNull();
    // o token do daemon vai só no cabeçalho do pedido, nunca para dentro do documento da prévia
    expect(f.getAttribute("srcdoc")).not.toContain(CFG.token);
    expect(screen.getByTestId("artifact-cartao")).toBeTruthy();
  });

  it("no app do Mac, a prévia HTML carrega pelo protocolo próprio (CSP própria), sem srcdoc e sem token na URL", async () => {
    (window as unknown as { podium: unknown }).podium = {};
    try {
      render(<Cena><Registra e={ev({ path: "/p/minha tela.html" })} /></Cena>);
      const f = (await screen.findByTestId("artifact-iframe")) as HTMLIFrameElement;
      const src = f.getAttribute("src") ?? "";
      expect(src.startsWith(`podium-previa://${SID}/art_aaaaaaaaaaaa?path=${encodeURIComponent("/p/minha tela.html")}`)).toBe(true);
      expect(src).not.toContain(CFG.token);
      expect(f.getAttribute("srcdoc")).toBeNull();
      expect(f.getAttribute("sandbox")).toBe("allow-scripts");
      expect(screen.queryByTestId("artifact-estatica")).toBeNull();
    } finally {
      delete (window as unknown as { podium?: unknown }).podium;
    }
  });

  it("fora do app do Mac, avisa que a prévia é estática (os scripts só rodam no app)", async () => {
    render(<Cena><Registra e={ev()} /></Cena>);
    expect(await screen.findByTestId("artifact-estatica")).toBeTruthy();
  });

  it("artifact grande vira cartão com miniatura (fora da tela: sem iframe) e o clique abre o painel", async () => {
    render(
      <Cena>
        <Registra e={ev({ size_class: "panel", bytes: 90_000 })} vivo={false} />
        <PainelArtifact cfg={CFG} sessionId={SID} />
      </Cena>,
    );
    const cartao = await screen.findByTestId("artifact-cartao-miniatura");
    expect(screen.queryByTestId("artifact-chip")).toBeNull();
    expect(screen.queryByTestId("artifact-iframe")).toBeNull();
    expect(fetch).not.toHaveBeenCalled();
    expect(screen.queryByTestId("painel-artifact")).toBeNull();
    fireEvent.click(cartao);
    expect(await screen.findByTestId("painel-artifact")).toBeTruthy();
    expect(await screen.findByTestId("artifact-iframe")).toBeTruthy();
  });

  describe("miniatura no cartão (plano 282)", () => {
    type Obs = { cb: (es: { isIntersecting: boolean }[]) => void; el?: Element; desligado: boolean };
    let obs: Obs[] = [];
    const visivel = (v: boolean) => act(() => obs.filter((o) => !o.desligado).forEach((o) => o.cb([{ isIntersecting: v }])));
    beforeEach(() => {
      obs = [];
      vi.stubGlobal(
        "IntersectionObserver",
        class {
          o: Obs;
          constructor(cb: Obs["cb"]) {
            this.o = { cb, desligado: false };
            obs.push(this.o);
          }
          observe(el: Element) { this.o.el = el; }
          disconnect() { this.o.desligado = true; }
        },
      );
    });
    const grande = (o: Partial<ChatArtifactEvent> = {}) => ev({ size_class: "panel", bytes: 90_000, ...o });

    it("visível: renderiza iframe com a mesma sandbox do painel, sem interação; sai da tela: desmonta", async () => {
      render(<Cena><Registra e={grande()} vivo={false} /></Cena>);
      await screen.findByTestId("artifact-cartao-miniatura");
      expect(screen.queryByTestId("artifact-iframe")).toBeNull();
      await visivel(true);
      const f = (await screen.findByTestId("artifact-iframe")) as HTMLIFrameElement;
      expect(f.getAttribute("sandbox")).toBe(SANDBOX_ARTIFACT);
      expect(f.className).toContain("pointer-events-none");
      expect(f.tabIndex).toBe(-1);
      expect(f.getAttribute("srcdoc")).toContain("Content-Security-Policy");
      await visivel(false);
      expect(screen.queryByTestId("artifact-iframe")).toBeNull();
    });

    it("artifact pequeno não ganha miniatura (segue o cartão inline)", async () => {
      render(<Cena><Registra e={ev()} /></Cena>);
      await screen.findByTestId("artifact-cartao");
      expect(screen.queryByTestId("artifact-miniatura")).toBeNull();
    });

    it("versão nova (evento com outra versão) pede e mostra aquela versão", async () => {
      const { rerender } = render(<Cena><BlocoArtifact ev={grande()} primeiraVez /></Cena>);
      await visivel(true);
      await screen.findByTestId("artifact-iframe");
      expect((fetch as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[0]).toContain("&v=1");
      rerender(<Cena><BlocoArtifact ev={grande({ version: 2 })} primeiraVez /></Cena>);
      await waitFor(() => expect((fetch as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[0]).toContain("&v=2"));
      expect(screen.getByTestId("artifact-cartao-miniatura").textContent).toContain("v2");
    });

    it("erro ao carregar: cai no cartão simples (chip), sem quebrar", async () => {
      (fetch as ReturnType<typeof vi.fn>).mockImplementation(async () => new Response("x", { status: 500 }));
      render(<Cena><BlocoArtifact ev={grande()} primeiraVez /></Cena>);
      await visivel(true);
      expect(await screen.findByTestId("artifact-chip")).toBeTruthy();
      expect(screen.queryByTestId("artifact-cartao-miniatura")).toBeNull();
    });
  });

  it("versão nova de um artifact já mostrado vira linha de atualização, sem segundo iframe", async () => {
    render(<Cena><Registra e={ev({ version: 2 })} primeiraVez={false} /></Cena>);
    const chip = await screen.findByTestId("artifact-chip");
    expect(chip.textContent).toContain("atualizado");
    expect(chip.textContent).toContain("v2");
    expect(screen.queryByTestId("artifact-iframe")).toBeNull();
  });

  it("sem conexão de sessão (teste isolado do chat) mostra só a linha, sem botão", () => {
    render(<BlocoArtifact ev={ev({ size_class: "panel" })} primeiraVez />);
    const chip = screen.getByTestId("artifact-chip");
    expect(chip.tagName).toBe("DIV");
    expect(fetch).not.toHaveBeenCalled();
  });

  it("imagem vira <img> de data URI e markdown não renderiza HTML cru nem imagem remota", async () => {
    (fetch as ReturnType<typeof vi.fn>).mockImplementationOnce(async () => new Response(new Uint8Array([137, 80, 78, 71]), { status: 200, headers: { "X-Artifact-Type": "image", "Content-Type": "image/png" } }));
    render(<Cena><Registra e={ev({ type: "image", title: "a.png", path: "/p/a.png" })} /></Cena>);
    const img = (await screen.findByTestId("artifact-imagem")) as HTMLImageElement;
    expect(img.src.startsWith("data:image/png;base64,")).toBe(true);
    cleanup();

    (fetch as ReturnType<typeof vi.fn>).mockImplementationOnce(async () => resposta("md", "# Título\n\n<script>alert(1)</script>\n\n![x](https://rastreador.exemplo/p.png)"));
    render(<Cena><Registra e={ev({ type: "md", title: "r.md", path: "/p/r.md", id: "art_bbbbbbbbbbbb" })} /></Cena>);
    const md = await screen.findByTestId("artifact-md");
    expect(md.querySelector("script")).toBeNull();
    expect(md.querySelector("img")).toBeNull();
    expect(md.textContent).toContain("Título");
  });

  it("erro do daemon mostra mensagem e 'Tentar de novo' refaz o pedido", async () => {
    const f = fetch as ReturnType<typeof vi.fn>;
    f.mockImplementationOnce(async () => new Response(JSON.stringify({ error: { code: "forbidden", message: "O caminho está fora da pasta da sessão" } }), { status: 403 }));
    render(<Cena><Registra e={ev()} /></Cena>);
    expect((await screen.findByTestId("artifact-erro")).textContent).toContain("fora da pasta");
    fireEvent.click(screen.getByText("Tentar de novo"));
    expect(await screen.findByTestId("artifact-iframe")).toBeTruthy();
  });
});

function Alimenta({ estado, conexao }: { estado: EstadoChat; conexao: ConexaoChat }) {
  useAlimentarArtifacts(SID, estado, conexao);
  const arts = useArtifacts();
  const p = arts.painelDe(SID);
  return (
    <div>
      <span data-testid="aberto">{p.aberto ? "sim" : "nao"}</span>
      <button onClick={() => arts.fechar(SID)}>fechar</button>
      <button onClick={() => arts.definirAbrirSozinho(false)}>nao-abrir-sozinho</button>
    </div>
  );
}

const entrada = (seq: number, e: ChatArtifactEvent) => ({ tipo: "artifact" as const, key: `r-${seq}`, seq, ts: "2026-11-30T12:00:00Z", artifact: e });
const estadoCom = (...es: ReturnType<typeof entrada>[]): EstadoChat => ({ ...ESTADO_VAZIO, entradas: es, ultimaSeq: es.at(-1)?.seq ?? 0 });

describe("abrir sozinho (regras do dono)", () => {
  it("histórico nunca abre o painel; o primeiro grande AO VIVO abre uma vez só", () => {
    const grande1 = ev({ size_class: "panel", id: "art_111111111111", version: 1 });
    const grande2 = ev({ size_class: "panel", id: "art_222222222222", path: "/p/outro.html", title: "outro.html" });
    const { rerender } = render(<ArtifactsProvider><Alimenta estado={estadoCom(entrada(1, grande1))} conexao="carregando" /></ArtifactsProvider>);
    rerender(<ArtifactsProvider><Alimenta estado={estadoCom(entrada(1, grande1))} conexao="conectado" /></ArtifactsProvider>);
    expect(screen.getByTestId("aberto").textContent).toBe("nao"); // histórico

    const vivo1 = ev({ size_class: "panel", id: "art_333333333333", path: "/p/novo.html", title: "novo.html" });
    rerender(<ArtifactsProvider><Alimenta estado={estadoCom(entrada(1, grande1), entrada(2, vivo1))} conexao="conectado" /></ArtifactsProvider>);
    expect(screen.getByTestId("aberto").textContent).toBe("sim");

    fireEvent.click(screen.getByText("fechar"));
    rerender(<ArtifactsProvider><Alimenta estado={estadoCom(entrada(1, grande1), entrada(2, vivo1), entrada(3, grande2))} conexao="conectado" /></ArtifactsProvider>);
    expect(screen.getByTestId("aberto").textContent).toBe("nao"); // fechado, só reabre por clique em chip
  });

  it("com 'abrir sozinho' desligado, o grande ao vivo não abre nada", () => {
    const vivo = ev({ size_class: "panel" });
    const { rerender } = render(<ArtifactsProvider><Alimenta estado={estadoCom()} conexao="conectado" /></ArtifactsProvider>);
    fireEvent.click(screen.getByText("nao-abrir-sozinho"));
    rerender(<ArtifactsProvider><Alimenta estado={estadoCom(entrada(1, vivo))} conexao="conectado" /></ArtifactsProvider>);
    expect(screen.getByTestId("aberto").textContent).toBe("nao");
  });

  it("artifact pequeno ao vivo não abre o painel", () => {
    const { rerender } = render(<ArtifactsProvider><Alimenta estado={estadoCom()} conexao="conectado" /></ArtifactsProvider>);
    rerender(<ArtifactsProvider><Alimenta estado={estadoCom(entrada(1, ev()))} conexao="conectado" /></ArtifactsProvider>);
    expect(screen.getByTestId("aberto").textContent).toBe("nao");
  });
});

describe("PainelArtifact", () => {
  function Cabo({ eventos }: { eventos: ChatArtifactEvent[] }) {
    const arts = useArtifacts();
    const feito = useRef(false);
    if (!feito.current) {
      feito.current = true;
      queueMicrotask(() => {
        for (const e of eventos) arts.registrar(SID, e, false);
        arts.abrir(SID, eventos[0].id);
      });
    }
    return <PainelArtifact cfg={CFG} sessionId={SID} />;
  }

  it("mostra versões, busca a versão escolhida, alterna Prévia|Código e fecha", async () => {
    const f = fetch as ReturnType<typeof vi.fn>;
    render(<ArtifactsProvider><Cabo eventos={[ev({ size_class: "panel", version: 1 }), ev({ size_class: "panel", version: 2 })]} /></ArtifactsProvider>);
    await screen.findByTestId("painel-artifact");
    await waitFor(() => expect(f).toHaveBeenCalled());
    const sel = screen.getByTestId("artifact-versao") as HTMLSelectElement;
    expect(sel.value).toBe("2");
    fireEvent.change(sel, { target: { value: "1" } });
    await waitFor(() => expect(String(f.mock.calls.at(-1)?.[0])).toContain("v=1"));

    fireEvent.click(screen.getByRole("button", { name: "Código" }));
    expect(await screen.findByTestId("artifact-codigo")).toBeTruthy();

    // o navegador só aparece no app instalado
    expect(screen.queryByTestId("artifact-navegador")).toBeNull();

    fireEvent.click(screen.getByTestId("painel-artifact-fechar"));
    await waitFor(() => expect(screen.queryByTestId("painel-artifact")).toBeNull());
  });

  it("expandir alterna e o pedido leva o token só no cabeçalho", async () => {
    const f = fetch as ReturnType<typeof vi.fn>;
    render(<ArtifactsProvider><Cabo eventos={[ev({ size_class: "panel" })]} /></ArtifactsProvider>);
    const painel = await screen.findByTestId("painel-artifact");
    expect(painel.getAttribute("data-expandido")).toBe("false");
    fireEvent.click(screen.getByLabelText("Expandir painel"));
    expect(screen.getByTestId("painel-artifact").getAttribute("data-expandido")).toBe("true");
    await waitFor(() => expect(f).toHaveBeenCalled());
    const [url, init] = f.mock.calls[0] as [string, RequestInit];
    expect(url).not.toContain(CFG.token);
    expect((init.headers as Record<string, string>).Authorization).toBe(`Bearer ${CFG.token}`);
    await act(async () => {});
  });

  it("plano 27: lista os artifacts da sessão (trocar abre o escolhido) e Baixar entrega o arquivo com o conteúdo do daemon", async () => {
    const f = fetch as ReturnType<typeof vi.fn>;
    const criados: Blob[] = [];
    const nomes: string[] = [];
    vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: (b: Blob) => (criados.push(b), "blob:x"), revokeObjectURL: () => undefined }));
    const clique = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      nomes.push(this.download);
    });
    render(<ArtifactsProvider><Cabo eventos={[ev({ id: "art_aaaaaaaaaaaa", title: "um.html", size_class: "panel" }), ev({ id: "art_bbbbbbbbbbbb", title: "dois.html", path: "/p/dois.html", size_class: "panel" })]} /></ArtifactsProvider>);
    const lista = (await screen.findByTestId("artifact-lista")) as HTMLSelectElement;
    expect([...lista.options].map((o) => o.textContent)).toEqual(["um.html", "dois.html"]);
    fireEvent.change(lista, { target: { value: "art_bbbbbbbbbbbb" } });
    await waitFor(() => expect((screen.getByTestId("artifact-lista") as HTMLSelectElement).value).toBe("art_bbbbbbbbbbbb"));
    f.mockClear();
    fireEvent.click(screen.getByRole("button", { name: /Copiar, baixar/ }));
    fireEvent.click(screen.getByTestId("artifact-baixar"));
    await waitFor(() => expect(nomes).toEqual(["dois.html"]));
    expect(String(f.mock.calls[0]?.[0])).toContain("art_bbbbbbbbbbbb");
    expect(await criados[0].text()).toContain("<p>oi</p>");
    clique.mockRestore();
  });
});

describe("plano 171: painel de prévia enxuto", () => {
  function Cabo({ eventos }: { eventos: ChatArtifactEvent[] }) {
    const arts = useArtifacts();
    const feito = useRef(false);
    if (!feito.current) {
      feito.current = true;
      queueMicrotask(() => {
        for (const e of eventos) arts.registrar(SID, e, false);
        arts.abrir(SID, eventos[0].id);
      });
    }
    return <PainelArtifact cfg={CFG} sessionId={SID} />;
  }

  it("cabeçalho de uma linha: nome + alternador + Copiar▾ + expandir + fechar, sem botões de texto Baixar/Copiar caminho/Fechar", async () => {
    render(<ArtifactsProvider><Cabo eventos={[ev({ size_class: "panel", title: "plano-presidente-do-brasil-completo.md", type: "md" })]} /></ArtifactsProvider>);
    await screen.findByTestId("painel-artifact");
    const nome = screen.getByTestId("artifact-nome");
    expect(nome.textContent).toContain("…");
    expect(nome.textContent?.endsWith("completo.md")).toBe(true);
    expect(nome.getAttribute("title")).toContain("plano-presidente-do-brasil-completo.md");
    expect(screen.getByRole("button", { name: "Prévia" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Código" })).toBeTruthy();
    expect(screen.getByRole("button", { name: /Copiar, baixar/ })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Expandir painel" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Fechar painel" })).toBeTruthy();
    for (const t of ["Baixar", "Copiar caminho", "Fechar", "Expandir", "Versão"]) expect(screen.queryByText(t)).toBeNull();
    expect(screen.queryByTestId("artifact-versao")).toBeNull(); // só 1 versão
    expect(screen.queryByRole("checkbox")).toBeNull(); // a chave de abrir sozinho saiu do painel
    await act(async () => {});
  });

  it("Copiar▾ oferece copiar conteúdo, baixar e copiar caminho com as ações de antes", async () => {
    const escrito: string[] = [];
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async (t: string) => void escrito.push(t) } });
    (fetch as ReturnType<typeof vi.fn>).mockImplementation(async () => resposta("md", "# oi mundo"));
    render(<ArtifactsProvider><Cabo eventos={[ev({ size_class: "panel", type: "md", title: "a.md", path: "/p/a.md" })]} /></ArtifactsProvider>);
    await screen.findByTestId("painel-artifact");
    fireEvent.click(screen.getByRole("button", { name: /Copiar, baixar/ }));
    expect(screen.getAllByRole("menuitem").map((i) => i.textContent)).toEqual(["Copiar conteúdo", "Baixar", "Copiar caminho"]);
    fireEvent.click(screen.getByRole("menuitem", { name: "Copiar caminho" }));
    await waitFor(() => expect(escrito).toEqual(["/p/a.md"]));
    fireEvent.click(screen.getByRole("button", { name: /Copiar, baixar/ }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Copiar conteúdo" }));
    await waitFor(() => expect(escrito).toEqual(["/p/a.md", "# oi mundo"]));
  });

  it("seletor de versão compacto só com mais de 1 versão", async () => {
    render(<ArtifactsProvider><Cabo eventos={[ev({ size_class: "panel", version: 1 }), ev({ size_class: "panel", version: 2 })]} /></ArtifactsProvider>);
    const sel = (await screen.findByTestId("artifact-versao")) as HTMLSelectElement;
    expect(sel.getAttribute("aria-label")).toBe("Versão");
    await act(async () => {});
  });

  it("painel estreito: copiar/baixar/caminho/expandir vão para o menu ⋯", async () => {
    class RO {
      constructor(private cb: (e: { contentRect: { width: number } }[]) => void) {}
      observe() {
        this.cb([{ contentRect: { width: 300 } }]);
      }
      disconnect() {}
    }
    vi.stubGlobal("ResizeObserver", RO);
    render(<ArtifactsProvider><Cabo eventos={[ev({ size_class: "panel" })]} /></ArtifactsProvider>);
    await screen.findByTestId("painel-artifact");
    await waitFor(() => expect(screen.getByTestId("painel-artifact").getAttribute("data-estreito")).toBe("true"));
    expect(screen.queryByRole("button", { name: /Copiar, baixar/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Expandir painel" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Mais ações" }));
    expect(screen.getAllByRole("menuitem").map((i) => i.textContent)).toEqual(["Copiar conteúdo", "Baixar", "Copiar caminho", "Expandir painel"]);
    expect(screen.getByRole("button", { name: "Fechar painel" })).toBeTruthy();
  });

  it("nomeNoMeio mantém começo e fim", () => {
    expect(nomeNoMeio("curto.md")).toBe("curto.md");
    const n = nomeNoMeio("plano-presidente-do-brasil-completo.md", 20);
    expect(n.length).toBe(20);
    expect(n.endsWith("pleto.md")).toBe(true);
  });

  it("Configurações traz a chave de abrir sozinho, lê o valor já salvo e grava na mesma chave", async () => {
    localStorage.setItem("podium.artifacts.abrirSozinho", "0");
    render(<ArtifactsProvider><AjusteAbrirPreviaSozinha /></ArtifactsProvider>);
    const sw = screen.getByRole("switch", { name: /Abrir a prévia sozinha/ });
    expect(sw.getAttribute("aria-checked")).toBe("false");
    fireEvent.click(sw);
    expect(localStorage.getItem("podium.artifacts.abrirSozinho")).toBe("1");
    expect(screen.getByRole("switch", { name: /Abrir a prévia sozinha/ }).getAttribute("aria-checked")).toBe("true");
  });

  it("cartão do arquivo no chat: título amigável, 'Documento · MD · v1', sem link separado; clique e teclado abrem o painel", async () => {
    render(
      <Cena>
        <Registra e={ev({ type: "md", title: "plano-presidente-brasil.md", path: "/p/plano.md" })} />
        <PainelArtifact cfg={CFG} sessionId={SID} />
      </Cena>,
    );
    const cartao = await screen.findByTestId("artifact-cartao");
    expect(cartao.textContent).toContain("Plano presidente brasil");
    expect(cartao.textContent).toContain("Documento · MD · v1");
    expect(screen.queryByText("Abrir no painel")).toBeNull();
    fireEvent.click(cartao);
    expect(await screen.findByTestId("painel-artifact")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Fechar painel" }));
    await waitFor(() => expect(screen.queryByTestId("painel-artifact")).toBeNull());
    const alvo = screen.getByRole("button", { name: /Plano presidente brasil/ });
    expect(alvo.tagName).toBe("BUTTON"); // Enter/Espaço ativam o botão nativo
    fireEvent.click(alvo);
    expect(await screen.findByTestId("painel-artifact")).toBeTruthy();
  });
  it("clique em link dentro do cartão, ou com texto selecionado, não abre o painel (plano 176)", async () => {
    render(
      <Cena>
        <Registra e={ev({ type: "md", title: "plano.md", path: "/p/plano.md" })} />
        <PainelArtifact cfg={CFG} sessionId={SID} />
      </Cena>,
    );
    const cartao = await screen.findByTestId("artifact-cartao");
    const a = document.createElement("a");
    a.href = "#x";
    a.textContent = "link";
    cartao.appendChild(a);
    fireEvent.click(a);
    expect(screen.queryByTestId("painel-artifact")).toBeNull();
    const sel = vi.spyOn(window, "getSelection").mockReturnValue({ isCollapsed: false } as Selection);
    fireEvent.click(cartao);
    expect(screen.queryByTestId("painel-artifact")).toBeNull();
    sel.mockRestore();
    fireEvent.click(cartao);
    expect(await screen.findByTestId("painel-artifact")).toBeTruthy();
  });
});
