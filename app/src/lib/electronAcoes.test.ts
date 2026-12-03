// Plano 38: abrir PR e abrir no editor (lado Electron, funções puras com `existe` e `executar` injetados).
import { createRequire } from "node:module";
import { describe, expect, it, vi } from "vitest";
import { CSP_ARTIFACT } from "@/lib/artifacts/srcdoc";

const { urlDePRValida, urlAjusteValida, urlLoginValida, abrirNoEditor, expandeHome, tentativas, prepararArtifact, navegacaoDeSubframeNegada, origemDaPreviaApp } = createRequire(import.meta.url)("../../electron/acoes.cjs") as {
  urlDePRValida: (u: unknown) => string;
  urlAjusteValida: (u: unknown) => string;
  urlLoginValida: (u: unknown) => string;
  abrirNoEditor: (a: { editor?: string; pasta: unknown; existe: (p: string) => boolean; executar: (c: string, a: string[]) => Promise<void> }) => Promise<{ ok: boolean; via?: string; erro?: string }>;
  expandeHome: (p: string, home: string) => string;
  tentativas: (e: string, p: string) => { via: string; cmd: string; args: string[] }[];
  prepararArtifact: (t: unknown, h: unknown) => { ok: boolean; nome?: string; html?: string; erro?: string };
  navegacaoDeSubframeNegada: (principal: boolean, url?: string, permitidas?: Set<string>) => boolean;
  origemDaPreviaApp: (url: unknown) => string;
};

const previa = createRequire(import.meta.url)("../../electron/previa.cjs") as {
  CSP_ARTIFACT: string;
  lerUrlDaPrevia: (u: string) => { sessionId: string; artifactId: string; path: string; versao: number | null } | null;
  urlDoDaemon: (addr: string, p: { sessionId: string; artifactId: string; path: string; versao: number | null }) => string;
  cabecalhosDaPrevia: () => Record<string, string>;
};

describe("urlDePRValida", () => {
  it("aceita só PR do github.com em https", () => {
    expect(urlDePRValida("https://github.com/GabrielGertrudes07/podium/pull/37")).toBe("https://github.com/GabrielGertrudes07/podium/pull/37");
    expect(urlDePRValida("https://github.com/a/b/pull/1/")).toBe("https://github.com/a/b/pull/1");
  });

  it.each([
    ["", "vazia"],
    ["http://github.com/a/b/pull/1", "http"],
    ["https://github.com.evil.com/a/b/pull/1", "domínio parecido"],
    ["https://evil.com/github.com/a/b/pull/1", "github no caminho"],
    ["https://user:senha@github.com/a/b/pull/1", "credencial na URL"],
    ["https://github.com:8443/a/b/pull/1", "porta"],
    ["https://github.com/a/b", "sem /pull/"],
    ["https://github.com/a/b/pull/abc", "número inválido"],
    ["https://github.com/a/b/issues/1", "não é PR"],
    ["javascript:alert(1)", "javascript:"],
    ["file:///etc/passwd", "file:"],
  ])("recusa %s (%s)", (url, motivo) => {
    expect(urlDePRValida(url), motivo).toBe("");
  });

  it("só o caminho vale: a consulta e o fragmento são descartados", () => {
    expect(urlDePRValida("https://github.com/a/b/pull/1?x=<script>#y")).toBe("https://github.com/a/b/pull/1");
  });

  it("recusa o que não é texto", () => {
    expect(urlDePRValida(undefined)).toBe("");
    expect(urlDePRValida({ href: "https://github.com/a/b/pull/1" })).toBe("");
    expect(urlDePRValida("https://github.com/a/b/pull/1" + "1".repeat(400))).toBe("");
  });
});

describe("abrirNoEditor", () => {
  const ok = () => true;

  it("usa a CLI do editor primeiro, com a pasta como argumento (sem shell)", async () => {
    const executar = vi.fn().mockResolvedValue(undefined);
    const r = await abrirNoEditor({ editor: "code", pasta: "/Users/x/Projetos/api", existe: ok, executar });
    expect(r).toEqual({ ok: true, via: "code" });
    expect(executar).toHaveBeenCalledTimes(1);
    expect(executar).toHaveBeenCalledWith("code", ["/Users/x/Projetos/api"]);
  });

  it("sem a CLI no PATH cai no open -a com o nome do app", async () => {
    const executar = vi.fn().mockRejectedValueOnce(new Error("ENOENT")).mockResolvedValueOnce(undefined);
    const r = await abrirNoEditor({ editor: "cursor", pasta: "/p/a", existe: ok, executar });
    expect(r).toEqual({ ok: true, via: "open -a Cursor" });
    expect(executar).toHaveBeenNthCalledWith(2, "open", ["-a", "Cursor", "/p/a"]);
  });

  it("padrão é o VS Code quando o editor não vem", async () => {
    const executar = vi.fn().mockResolvedValue(undefined);
    await abrirNoEditor({ pasta: "/p/a", existe: ok, executar });
    expect(executar).toHaveBeenCalledWith("code", ["/p/a"]);
  });

  it("pasta inexistente: erro com o caminho e nada é executado", async () => {
    const executar = vi.fn();
    const r = await abrirNoEditor({ editor: "code", pasta: "/some/aqui", existe: () => false, executar });
    expect(r).toEqual({ ok: false, erro: "A pasta /some/aqui não existe mais." });
    expect(executar).not.toHaveBeenCalled();
  });

  it.each([["relativa", "projetos/api"], ["opção disfarçada", "--folder-uri=x"], ["vazia", ""], ["não é texto", 42]])("pasta %s é recusada sem executar", async (_n, pasta) => {
    const executar = vi.fn();
    const r = await abrirNoEditor({ editor: "code", pasta, existe: ok, executar });
    expect(r.ok).toBe(false);
    expect(executar).not.toHaveBeenCalled();
  });

  it.each([["rm", "comando livre"], ["code; rm -rf ~", "injeção"], ["__proto__", "chave herdada"], ["constructor", "chave herdada"]])("editor %s (%s) é recusado sem executar", async (editor) => {
    const executar = vi.fn();
    const r = await abrirNoEditor({ editor, pasta: "/p/a", existe: ok, executar });
    expect(r).toEqual({ ok: false, erro: "Editor desconhecido. Escolha outro nas configurações." });
    expect(executar).not.toHaveBeenCalled();
  });

  it("as duas tentativas falham: erro que nomeia o editor", async () => {
    const executar = vi.fn().mockRejectedValue(new Error("falhou"));
    const r = await abrirNoEditor({ editor: "zed", pasta: "/p/a", existe: ok, executar });
    expect(r.ok).toBe(false);
    expect(r.erro).toContain("Zed");
    expect(executar).toHaveBeenCalledTimes(2);
  });
});

describe("auxiliares", () => {
  it("expandeHome só mexe em ~ e ~/", () => {
    expect(expandeHome("~", "/Users/x")).toBe("/Users/x");
    expect(expandeHome("~/Projetos/a", "/Users/x")).toBe("/Users/x/Projetos/a");
    expect(expandeHome("~outro/a", "/Users/x")).toBe("~outro/a");
    expect(expandeHome("/abs/a", "/Users/x")).toBe("/abs/a");
  });
  it("tentativas: CLI e depois open -a", () => {
    expect(tentativas("subl", "/p").map((t) => t.cmd)).toEqual(["subl", "open"]);
  });
});

describe("urlAjusteValida (plano 56)", () => {
  it("aceita só os endereços da lista fechada", () => {
    for (const u of [
      "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles",
      "x-apple.systempreferences:com.apple.LoginItems-Settings.extension",
      "https://docs.claude.com/en/docs/claude-code/setup",
      "https://github.com/openai/codex",
    ])
      expect(urlAjusteValida(u)).toBe(u);
  });
  it.each(["", "file:///etc/passwd", "javascript:alert(1)", "https://evil.com", "x-apple.systempreferences:com.apple.preference.security?Privacy_Camera", "https://github.com/openai/codex/evil", 42, null])(
    "recusa %s",
    (u) => expect(urlAjusteValida(u)).toBe(""),
  );
});

describe("urlLoginValida (plano 26: login de conector)", () => {
  it("aceita https com caminho e consulta (OAuth)", () => {
    expect(urlLoginValida("https://claude.ai/oauth/authorize?client_id=x&state=y")).toBe("https://claude.ai/oauth/authorize?client_id=x&state=y");
  });
  it.each(["", "http://claude.ai/login", "file:///etc/passwd", "javascript:alert(1)", "https://user:senha@claude.ai/", "https://claude.ai:8443/x", "x-apple.systempreferences:com.apple.preference.security", "nao e url", 42, null])(
    "recusa %s",
    (u) => expect(urlLoginValida(u)).toBe(""),
  );
});

describe("prepararArtifact (plano 67d: abrir prévia no navegador)", () => {
  it.each([
    ["../../etc/passwd", "etc-passwd.html"],
    ["Relatório de vendas.html", "Relatorio-de-vendas.html"],
    ["a/b\\c:d?.svg", "a-b-c-d.html"],
    ["", "previa.html"],
    ["   ", "previa.html"],
  ])("nome seguro para %j", (titulo, esperado) => {
    const r = prepararArtifact(titulo, "<p>oi</p>");
    expect(r.ok).toBe(true);
    expect(r.nome).toBe(esperado);
    expect(r.nome).toMatch(/^[A-Za-z0-9_-]+\.html$/);
  });

  it("título que não é texto cai no nome padrão e conteúdo vazio ou que não é texto é recusado", () => {
    expect(prepararArtifact(42, "x").nome).toBe("previa.html");
    expect(prepararArtifact("a", "").ok).toBe(false);
    expect(prepararArtifact("a", { toString: () => "x" }).ok).toBe(false);
  });

  it("recusa conteúdo acima do limite", () => {
    expect(prepararArtifact("a", "x".repeat(16 * 1024 * 1024 + 1)).ok).toBe(false);
  });
});

describe("navegacaoDeSubframeNegada (plano 67d)", () => {
  it("o iframe do artifact só carrega a própria prévia; link, formulário e location= são cancelados", () => {
    expect(navegacaoDeSubframeNegada(false, "podium-previa://sess/art_aaaaaaaaaaaa?path=%2Fp")).toBe(false);
    expect(navegacaoDeSubframeNegada(false, "about:srcdoc")).toBe(false);
    expect(navegacaoDeSubframeNegada(false, "https://evil.example/")).toBe(true);
    expect(navegacaoDeSubframeNegada(false, "app://podium/index.html")).toBe(true);
    expect(navegacaoDeSubframeNegada(false, "file:///etc/passwd")).toBe(true);
    expect(navegacaoDeSubframeNegada(false, "javascript:alert(1)")).toBe(true);
    expect(navegacaoDeSubframeNegada(false, "podium-previa.evil.com")).toBe(true);
  });

  it("o frame principal segue com a trava isTrusted (não é decidido aqui)", () => {
    expect(navegacaoDeSubframeNegada(true, "https://evil.example/")).toBe(false);
  });
});

describe("prévia HTML por protocolo próprio (plano 67d)", () => {
  const ID = "019357a0-0000-7000-8000-000000000c01";
  const base = `podium-previa://${ID}/art_0123456789ab`;

  it("lê o pedido exato e devolve a rota do daemon sem o token", () => {
    const p = previa.lerUrlDaPrevia(`${base}?path=${encodeURIComponent("/Users/x/p 1/tela.html")}&v=2`);
    expect(p).toEqual({ sessionId: ID, artifactId: "art_0123456789ab", path: "/Users/x/p 1/tela.html", versao: 2 });
    const url = previa.urlDoDaemon("http://127.0.0.1:7420/", p!);
    expect(url).toBe(`http://127.0.0.1:7420/v1/sessions/${ID}/artifacts/art_0123456789ab?path=%2FUsers%2Fx%2Fp+1%2Ftela.html&v=2`);
  });

  it.each([
    ["https://x/art_0123456789ab?path=/a", "outro esquema"],
    [`${base}`, "sem caminho"],
    [`${base}?path=`, "caminho vazio"],
    [`${base}?path=/a&v=0`, "versão zero"],
    [`${base}?path=/a&v=abc`, "versão que não é número"],
    [`${base}?path=/a&v=-1`, "versão negativa"],
    [`podium-previa://${ID}/art_zzz?path=/a`, "id de artifact fora do padrão"],
    [`podium-previa://${ID}/art_0123456789ab/extra?path=/a`, "caminho a mais"],
    [`podium-previa://usuario:senha@${ID}/art_0123456789ab?path=/a`, "credencial na URL"],
    [`podium-previa://${ID}/art_0123456789ab?path=${"a".repeat(4097)}`, "caminho enorme"],
    ["", "vazio"],
  ])("recusa %s (%s)", (url) => {
    expect(previa.lerUrlDaPrevia(url)).toBeNull();
  });

  it("responde com a CSP da prévia (sem rede, sem formulário) e sem cache", () => {
    const h = previa.cabecalhosDaPrevia();
    expect(h["Content-Security-Policy"]).toContain("connect-src 'none'");
    expect(h["Content-Security-Policy"]).toContain("form-action 'none'");
    expect(h["Content-Security-Policy"]).toContain("default-src 'none'");
    expect(h["Content-Security-Policy"]).toContain("sandbox allow-scripts"); // origem opaca mesmo fora do iframe
    expect(h["Content-Security-Policy"]).not.toContain("allow-same-origin");
    expect(h["Cache-Control"]).toBe("no-store");
    expect(h["X-Content-Type-Options"]).toBe("nosniff");
  });

  it("a CSP do protocolo é a MESMA do srcdoc (uma política só para o iframe isolado)", () => {
    expect(previa.CSP_ARTIFACT).toBe(CSP_ARTIFACT);
  });
});

describe("prévia do app do worktree (plano 180)", () => {
  it("só aceita http://127.0.0.1:porta; qualquer outra origem é recusada", () => {
    expect(origemDaPreviaApp("http://127.0.0.1:5173/")).toBe("http://127.0.0.1:5173");
    expect(origemDaPreviaApp("http://127.0.0.1:41234/x?y=1")).toBe("http://127.0.0.1:41234");
    for (const ruim of ["http://localhost:5173/", "http://0.0.0.0:5173/", "https://127.0.0.1:5173/", "http://127.0.0.1:99999/", "http://127.0.0.1:80/", "http://127.0.0.1:5173.evil.com/", "http://127.0.0.1.evil.com:5173/", "", 42, null]) {
      expect(origemDaPreviaApp(ruim)).toBe("");
    }
  });

  it("o subframe só navega para a origem registrada; outra porta continua negada", () => {
    const permitidas = new Set(["http://127.0.0.1:5173"]);
    expect(navegacaoDeSubframeNegada(false, "http://127.0.0.1:5173/pagina", permitidas)).toBe(false);
    expect(navegacaoDeSubframeNegada(false, "http://127.0.0.1:5174/", permitidas)).toBe(true);
    expect(navegacaoDeSubframeNegada(false, "http://127.0.0.1:5173/", undefined)).toBe(true);
    expect(navegacaoDeSubframeNegada(false, "https://evil.example/", permitidas)).toBe(true);
  });
});
