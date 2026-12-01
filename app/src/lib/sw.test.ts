// Executa o public/sw.js de verdade num `self` simulado: o que o service worker faz com a rede, o cache e o push.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { beforeEach, describe, expect, it, vi } from "vitest";

const FONTE = readFileSync(join(__dirname, "../../public/sw.js"), "utf8");
const ORIGEM = "https://mac.tail1234.ts.net";

type Ouvinte = (ev: any) => void;

/** No service worker real, URL relativa resolve contra o endereço do sw.js; o Request do Node exige absoluta. */
class RequestNoSW extends Request {
  constructor(entrada: string | Request, init?: RequestInit) {
    super(typeof entrada === "string" ? new URL(entrada, ORIGEM + "/sw.js").href : entrada, init);
  }
}

function monta(versao = "v1", arquivos: string[] = ["./index.html", "./assets/a.js"]) {
  const ouvintes: Record<string, Ouvinte> = {};
  const caches = new Map<string, Map<string, Response>>();
  const abre = (nome: string) => {
    if (!caches.has(nome)) caches.set(nome, new Map());
    const m = caches.get(nome)!;
    return {
      addAll: async (rs: Request[]) => rs.forEach((r) => m.set(new URL(r.url, ORIGEM).pathname, new Response("casco:" + r.url))),
      match: async (r: Request) => m.get(new URL(r.url, ORIGEM).pathname),
    };
  };
  const cachesApi = {
    open: async (n: string) => abre(n),
    keys: async () => [...caches.keys()],
    delete: async (n: string) => caches.delete(n),
  };
  const notificacoes: { titulo: string; opts: any }[] = [];
  const aberturas: string[] = [];
  const self = {
    location: new URL(ORIGEM + "/sw.js"),
    addEventListener: (t: string, f: Ouvinte) => (ouvintes[t] = f),
    skipWaiting: vi.fn(async () => {}),
    clients: { claim: vi.fn(async () => {}), matchAll: vi.fn(async () => [] as any[]), openWindow: vi.fn(async (u: string) => void aberturas.push(u)) },
    registration: { showNotification: vi.fn(async (titulo: string, opts: any) => void notificacoes.push({ titulo, opts })) },
  };
  const fonte = FONTE.replace("__CASCO_VERSAO__", versao).replace("__CASCO_ARQUIVOS__", JSON.stringify(arquivos));
  new Function("self", "caches", "Request", "Response", "fetch", "URL", fonte)(self, cachesApi, RequestNoSW, Response, rede, URL);
  return { ouvintes, caches, self, notificacoes, aberturas };
}

const rede = vi.fn(async (_r: Request) => new Response("da-rede"));

async function fetchEv(ouvintes: Record<string, Ouvinte>, req: Request) {
  let resposta: Promise<Response> | undefined;
  ouvintes.fetch({ request: req, respondWith: (p: Promise<Response>) => (resposta = p) });
  return resposta ? await resposta : undefined;
}
const waits = (fn: (ev: any) => void, ev: any = {}) => {
  let p: Promise<unknown> = Promise.resolve();
  fn({ ...ev, waitUntil: (x: Promise<unknown>) => (p = x) });
  return p;
};

beforeEach(() => rede.mockClear());

describe("service worker: o que ele NÃO toca", () => {
  it("/v1/*, /healthz, POST, outra origem e qualquer pedido com Authorization passam direto (sem respondWith)", async () => {
    const { ouvintes } = monta();
    const nao = [
      new Request(ORIGEM + "/v1/sessions"),
      new Request(ORIGEM + "/v1/events"),
      new Request(ORIGEM + "/healthz"),
      new Request(ORIGEM + "/assets/a.js", { method: "POST", body: "x" }),
      new Request("https://outro.exemplo/assets/a.js"),
      new Request(ORIGEM + "/assets/a.js", { headers: { Authorization: "Bearer segredo" } }),
    ];
    for (const r of nao) expect(await fetchEv(ouvintes, r)).toBeUndefined();
  });

  it("nunca coloca resposta de /v1 no cache (o cache só recebe o casco na instalação)", async () => {
    const { ouvintes, caches } = monta();
    await waits(ouvintes.install);
    await fetchEv(ouvintes, new Request(ORIGEM + "/v1/sessions"));
    const todas = [...caches.values()].flatMap((m) => [...m.keys()]);
    expect(todas.some((p) => p.startsWith("/v1"))).toBe(false);
  });
});

describe("service worker: casco", () => {
  it("instala só a lista do build e ativa; sem build (marcador) o casco fica vazio", async () => {
    const a = monta("v9", ["./index.html", "./assets/a.js"]);
    await waits(a.ouvintes.install);
    expect([...a.caches.get("podium-casco-v9")!.keys()].sort()).toEqual(["/assets/a.js", "/index.html"]);
    expect(a.self.skipWaiting).toHaveBeenCalled();
  });

  it("sem build (marcadores não trocados) o casco é vazio e a instalação não falha", async () => {
    const semBuild = monta("__CASCO_VERSAO__", []);
    await waits(semBuild.ouvintes.install);
    expect([...semBuild.caches.get("podium-casco-__CASCO_VERSAO__")!.keys()]).toEqual([]);
  });

  it("ativar apaga caches antigos do Podium e não mexe em cache alheio", async () => {
    const { ouvintes, caches, self } = monta("novo");
    caches.set("podium-casco-velho", new Map());
    caches.set("de-outro-app", new Map());
    caches.set("podium-casco-novo", new Map());
    await waits(ouvintes.activate);
    expect([...caches.keys()].sort()).toEqual(["de-outro-app", "podium-casco-novo"]);
    expect(self.clients.claim).toHaveBeenCalled();
  });

  it("arquivo do casco sai do cache; o que não está na lista vai à rede", async () => {
    const { ouvintes } = monta();
    await waits(ouvintes.install);
    const dentro = await fetchEv(ouvintes, new Request(ORIGEM + "/assets/a.js"));
    expect(await dentro!.text()).toContain("casco:");
    expect(rede).not.toHaveBeenCalled();
    const fora = await fetchEv(ouvintes, new Request(ORIGEM + "/assets/b.js"));
    expect(await fora!.text()).toBe("da-rede");
  });

  it("navegação: rede primeiro; sem rede abre o casco guardado", async () => {
    const { ouvintes } = monta();
    await waits(ouvintes.install);
    const nav = () => Object.defineProperty(new Request(ORIGEM + "/"), "mode", { value: "navigate" });
    expect(await (await fetchEv(ouvintes, nav()))!.text()).toBe("da-rede");
    rede.mockRejectedValueOnce(new TypeError("offline"));
    expect(await (await fetchEv(ouvintes, nav()))!.text()).toContain("casco:");
  });
});

describe("service worker: push e clique", () => {
  const push = (ouvintes: Record<string, Ouvinte>, data: unknown) =>
    waits(ouvintes.push, { data: { json: () => (typeof data === "function" ? (data as () => never)() : data) } });

  it("mostra só texto curto vindo do daemon e ignora URL hostil", async () => {
    const { ouvintes, notificacoes } = monta();
    await push(ouvintes, { titulo: "Precisa de você", corpo: "Sessão Projeto exemplo", url: "//evil.example/x" });
    expect(notificacoes[0].titulo).toBe("Precisa de você");
    expect(notificacoes[0].opts.body).toBe("Sessão Projeto exemplo");
    expect(notificacoes[0].opts.data.url).toBe("/");
    await push(ouvintes, { url: "https://evil.example" });
    expect(notificacoes[1].opts.data.url).toBe("/");
    await push(ouvintes, { url: "/\\evil" });
    expect(notificacoes[2].opts.data.url).toBe("/");
  });

  it("corpo inválido ou gigante não quebra: texto padrão e no máximo 80 caracteres", async () => {
    const { ouvintes, notificacoes } = monta();
    await push(ouvintes, () => {
      throw new Error("json ruim");
    });
    expect(notificacoes[0].titulo).toBe("Podium");
    await push(ouvintes, { titulo: "x".repeat(500), corpo: 42 });
    expect(notificacoes[1].titulo).toHaveLength(80);
    expect(notificacoes[1].opts.body).toBe("Tem novidade no Podium");
  });

  it("clique abre a URL segura do mesmo site e fecha o aviso", async () => {
    const { ouvintes, aberturas } = monta();
    const fecha = vi.fn();
    await waits(ouvintes.notificationclick, { notification: { close: fecha, data: { url: "/sessao/1" } } });
    expect(fecha).toHaveBeenCalled();
    expect(aberturas).toEqual([ORIGEM + "/sessao/1"]);
    await waits(ouvintes.notificationclick, { notification: { close: fecha, data: { url: "//evil.example" } } });
    expect(aberturas[1]).toBe(ORIGEM + "/");
  });
});

describe("service worker: Aprovar/Recusar no aviso (plano 105)", () => {
  const dados = { url: "/#fila", queue_id: "q1", token: "tok-de-uso-unico-123" };
  const clique = (ouvintes: Record<string, Ouvinte>, action: string, data: any = dados) =>
    waits(ouvintes.notificationclick, { action, notification: { close: vi.fn(), data } });

  it("o push com ações vira notificação com os botões e guarda id e token (e descarta ação desconhecida)", async () => {
    const { ouvintes, notificacoes } = monta();
    const corpo = { titulo: "Podium", corpo: "Precisa de você", url: "/#fila", queue_id: "q1", token: "tok-de-uso-unico-123", risco: "medio",
      actions: [{ action: "aprovar", title: "x" }, { action: "recusar", title: "y" }, { action: "apagar-tudo", title: "z" }] };
    await waits(ouvintes.push, { data: { json: () => corpo } });
    expect(notificacoes[0].opts.actions).toEqual([{ action: "aprovar", title: "Aprovar" }, { action: "recusar", title: "Recusar" }]);
    expect(notificacoes[0].opts.data).toMatchObject({ queue_id: "q1", token: "tok-de-uso-unico-123" });
  });

  it("push sem token (risco alto) não ganha botões", async () => {
    const { ouvintes, notificacoes } = monta();
    await waits(ouvintes.push, { data: { json: () => ({ corpo: "Precisa de você", queue_id: "q1", actions: [{ action: "aprovar" }] }) } });
    expect(notificacoes[0].opts.actions).toEqual([]);
    expect(notificacoes[0].opts.data.token).toBe("");
  });

  it("Aprovar chama a rota de ação com o token, sem credencial, e mostra a confirmação (sem abrir o app)", async () => {
    const { ouvintes, notificacoes, aberturas } = monta();
    rede.mockResolvedValueOnce(new Response(JSON.stringify({ status: "aprovado" }), { status: 200 }));
    await clique(ouvintes, "aprovar");
    const [url, init] = rede.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe(ORIGEM + "/v1/queue/q1/push-action");
    expect(init.method).toBe("POST");
    expect(init.credentials).toBe("omit");
    expect(JSON.parse(init.body as string)).toEqual({ token: "tok-de-uso-unico-123", decision: "aprovar" });
    expect(JSON.stringify(init.headers)).not.toContain("Authorization");
    expect(notificacoes.at(-1)!.opts.body).toBe("Aprovado");
    expect(aberturas).toEqual([]);
  });

  it("Recusar manda decision=negar e confirma 'Recusado'", async () => {
    const { ouvintes, notificacoes } = monta();
    rede.mockResolvedValueOnce(new Response(JSON.stringify({ status: "negado" }), { status: 200 }));
    await clique(ouvintes, "recusar");
    expect(JSON.parse((rede.mock.calls[0] as any)[1].body).decision).toBe("negar");
    expect(notificacoes.at(-1)!.opts.body).toBe("Recusado");
  });

  it("200 com o item ainda pendente (ou sem status) NÃO diz 'Aprovado': avisa que não deu e abre o app no item", async () => {
    for (const corpo of [{ status: "pendente" }, {}]) {
      const { ouvintes, notificacoes, aberturas } = monta();
      rede.mockResolvedValueOnce(new Response(JSON.stringify(corpo), { status: 200 }));
      await clique(ouvintes, "aprovar");
      expect(notificacoes.map((n) => n.opts.body)).toEqual(["Não deu para decidir daqui: abra o Podium"]);
      expect(aberturas).toEqual([ORIGEM + "/#fila"]);
    }
  });

  it("409 nao_decidido ao tocar Recusar não diz 'Recusado' nem 'Aprovado': avisa e abre o app no item", async () => {
    const { ouvintes, notificacoes, aberturas } = monta();
    rede.mockResolvedValueOnce(new Response(JSON.stringify({ codigo: "nao_decidido", mensagem: "x" }), { status: 409 }));
    await clique(ouvintes, "recusar");
    expect(notificacoes.map((n) => n.opts.body)).toEqual(["Não deu para decidir daqui: abra o Podium"]);
    expect(aberturas).toEqual([ORIGEM + "/#fila"]);
  });

  it("200 com status contrário ao botão (aprovado ao tocar Recusar, e o inverso) não confirma o botão: avisa e abre o app", async () => {
    for (const [botao, status] of [["recusar", "aprovado"], ["aprovar", "negado"]]) {
      const { ouvintes, notificacoes, aberturas } = monta();
      rede.mockResolvedValueOnce(new Response(JSON.stringify({ status }), { status: 200 }));
      await clique(ouvintes, botao);
      expect(notificacoes.map((n) => n.opts.body)).toEqual(["Não deu para decidir daqui: abra o Podium"]);
      expect(aberturas).toEqual([ORIGEM + "/#fila"]);
    }
  });

  it("falha de rede abre o app no item", async () => {
    const { ouvintes, aberturas, notificacoes } = monta();
    rede.mockRejectedValueOnce(new TypeError("offline"));
    await clique(ouvintes, "aprovar");
    expect(aberturas).toEqual([ORIGEM + "/#fila"]);
    expect(notificacoes).toEqual([]);
  });

  it("403 (token gasto, vencido ou risco alto) avisa que não deu e abre o app no item", async () => {
    const { ouvintes, aberturas, notificacoes } = monta();
    rede.mockResolvedValueOnce(new Response("{}", { status: 403 }));
    await clique(ouvintes, "aprovar");
    expect(aberturas).toEqual([ORIGEM + "/#fila"]);
    expect(notificacoes.map((n) => n.opts.body)).toEqual(["Não deu para decidir daqui: abra o Podium"]);
  });

  it("sem token nos dados, o botão não chama a rede: abre o app", async () => {
    const { ouvintes, aberturas } = monta();
    await clique(ouvintes, "aprovar", { url: "/#fila" });
    expect(rede).not.toHaveBeenCalled();
    expect(aberturas).toEqual([ORIGEM + "/#fila"]);
  });

  it("clicar no corpo da notificação (sem botão) só abre o app, sem decidir", async () => {
    const { ouvintes, aberturas } = monta();
    await clique(ouvintes, "");
    expect(rede).not.toHaveBeenCalled();
    expect(aberturas).toEqual([ORIGEM + "/#fila"]);
  });
});
