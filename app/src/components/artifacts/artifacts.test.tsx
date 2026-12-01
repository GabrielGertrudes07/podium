// Plano 67d: prévias na conversa (cartão, chip, atualização), painel (abas, versões, fechar) e as regras de "abrir sozinho".
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useRef } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ChatArtifactEvent } from "@contrato/types";
import { ESTADO_VAZIO, type EstadoChat } from "@/lib/chat/estado";
import { ArtifactsProvider, SessaoDoChatProvider, useArtifacts } from "./ArtifactsProvider";
import { BlocoArtifact } from "./BlocoArtifact";
import { PainelArtifact } from "./PainelArtifact";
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

  it("artifact grande vira chip e o clique abre o painel", async () => {
    render(
      <Cena>
        <Registra e={ev({ size_class: "panel", bytes: 90_000 })} vivo={false} />
        <PainelArtifact cfg={CFG} sessionId={SID} />
      </Cena>,
    );
    const chip = await screen.findByTestId("artifact-chip");
    expect(screen.queryByTestId("artifact-iframe")).toBeNull();
    expect(screen.queryByTestId("painel-artifact")).toBeNull();
    fireEvent.click(chip);
    expect(await screen.findByTestId("painel-artifact")).toBeTruthy();
    expect(await screen.findByTestId("artifact-iframe")).toBeTruthy();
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
    expect(chip.tagName).toBe("P");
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

    fireEvent.click(screen.getByText("Código"));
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
    fireEvent.click(screen.getByTestId("artifact-baixar"));
    await waitFor(() => expect(nomes).toEqual(["dois.html"]));
    expect(String(f.mock.calls[0]?.[0])).toContain("art_bbbbbbbbbbbb");
    expect(await criados[0].text()).toContain("<p>oi</p>");
    clique.mockRestore();
  });
});
