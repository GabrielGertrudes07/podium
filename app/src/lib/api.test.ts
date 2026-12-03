import { describe, expect, it, vi } from "vitest";
import { Api, ApiError, streamUrl, wsProtocols } from "./api";

const cfg = { addr: "http://127.0.0.1:7420/", token: "segredo-abc" };

function fetchMock(status: number, body: unknown, calls: { url: string; init?: RequestInit }[] = []) {
  return (async (url: string, init?: RequestInit) => {
    calls.push({ url, init });
    return new Response(body === undefined ? null : JSON.stringify(body), { status });
  }) as unknown as typeof fetch;
}

describe("Api", () => {
  it("avisosDeFilhas (plano 84): lê com peek=1 (não consome o cursor da mãe), a partir de N, até 200", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const api = new Api(cfg, fetchMock(200, { events: [], cursor: 7 }, calls));
    expect(await api.avisosDeFilhas("mae-1", 7)).toEqual({ events: [], cursor: 7 });
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/sessions/mae-1/child-events?peek=1&after=7&limit=200");
  });

  it("getCostSummary: filtro por conta vai como ?account= (codificado); sem conta, só ?days=", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const api = new Api(cfg, fetchMock(200, {}, calls));
    await api.getCostSummary(30);
    await api.getCostSummary(7, "conta de trabalho/1");
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/cost/summary?days=30");
    expect(calls[1].url).toBe("http://127.0.0.1:7420/v1/cost/summary?days=7&account=conta%20de%20trabalho%2F1");
  });

  it("manda Bearer em toda rota de /v1 e normaliza a barra final do endereço", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const api = new Api(cfg, fetchMock(200, { items: [] }, calls));
    expect(await api.listSessions()).toEqual([]);
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/sessions");
    expect((calls[0].init?.headers as Record<string, string>).Authorization).toBe("Bearer segredo-abc");
  });

  it("createSession manda a Idempotency-Key e o corpo JSON em POST /v1/sessions", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const api = new Api(cfg, fetchMock(201, { id: "x" }, calls));
    await api.createSession({ title: "", area: "pessoal", agent: "claude", model: "m", effort: "low", account: "a", folder: "/tmp", orchestrator: false, parent_id: null, worktree: false }, "chave-1");
    const h = calls[0].init?.headers as Record<string, string>;
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/sessions");
    expect(calls[0].init?.method).toBe("POST");
    expect(h["Idempotency-Key"]).toBe("chave-1");
    expect(h.Authorization).toBe("Bearer segredo-abc");
    expect(JSON.parse(String(calls[0].init?.body)).account).toBe("a");
  });

  it("completePath escapa o caminho na query e só liga hidden quando pedido", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const api = new Api(cfg, fetchMock(200, { dir: "/h", prefix: "", items: [], truncated: false, valid: true, resolved: "/h" }, calls));
    await api.completePath("~/Meus Projetos/a&b/");
    await api.completePath("~/.co", true);
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/fs/complete?path=~%2FMeus%20Projetos%2Fa%26b%2F");
    expect(calls[1].url).toBe("http://127.0.0.1:7420/v1/fs/complete?path=~%2F.co&hidden=true");
    expect((calls[0].init?.headers as Record<string, string>).Authorization).toBe("Bearer segredo-abc");
  });

  it("/healthz vai sem token", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    await new Api(cfg, fetchMock(200, { status: "ok", version: "x" }, calls)).health();
    expect(calls[0].init).toBeUndefined();
  });

  it("traduz o envelope de erro em ApiError com código e mensagem em português", async () => {
    const api = new Api(cfg, fetchMock(401, { error: { code: "unauthorized", message: "Token inválido." } }));
    await expect(api.listSessions()).rejects.toMatchObject({ status: 401, code: "unauthorized", message: "Token inválido." });
  });

  it("daemon fora do ar vira ApiError status 0 'network'", async () => {
    const api = new Api(cfg, (async () => {
      throw new TypeError("fetch failed");
    }) as unknown as typeof fetch);
    const err = await api.listSessions().catch((e) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 0, code: "network" });
  });

  it("filtros viram query string", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    await new Api(cfg, fetchMock(200, { items: [] }, calls)).listSessions({ area: "pessoal", orchestrator: "true" });
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/sessions?area=pessoal&orchestrator=true");
  });
});

describe("WebSocket", () => {
  it("o token vai no subprotocolo, nunca na URL", () => {
    expect(wsProtocols(cfg)).toEqual(["podium.v1", "podium.token.segredo-abc"]);
    const url = streamUrl(cfg, "abc");
    expect(url).toBe("ws://127.0.0.1:7420/v1/sessions/abc/stream");
    expect(url).not.toContain("segredo");
  });
  it("o tamanho do terminal vai na URL do stream (plano 35): o daemon o aplica ao PTY antes do primeiro byte", () => {
    expect(streamUrl(cfg, "abc", { cols: 100, rows: 30 })).toBe("ws://127.0.0.1:7420/v1/sessions/abc/stream?cols=100&rows=30");
    expect(streamUrl(cfg, "abc", null)).toBe("ws://127.0.0.1:7420/v1/sessions/abc/stream");
  });
  it("https vira wss", () => {
    expect(streamUrl({ addr: "https://mac.tail.ts.net", token: "t" }, "x")).toBe("wss://mac.tail.ts.net/v1/sessions/x/stream");
  });
});

describe("normalizeAddr", () => {
  it("acrescenta http:// quando falta o esquema e tira a barra final", async () => {
    const { normalizeAddr } = await import("./api");
    expect(normalizeAddr(" 127.0.0.1:7420/ ")).toBe("http://127.0.0.1:7420");
    expect(normalizeAddr("https://x.ts.net/")).toBe("https://x.ts.net");
  });
});

describe("orquestradora", () => {
  it("setOrchestrator faz POST /orchestrator com o booleano", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const api = new Api(cfg, fetchMock(200, { id: "s1", orchestrator: true }, calls));
    await api.setOrchestrator("s1", true);
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/sessions/s1/orchestrator");
    expect(calls[0].init?.method).toBe("POST");
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ orchestrator: true });
  });

  it("setOrchestrator manda interrupt só quando pedido (plano 57); children saiu no plano 71", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const api = new Api(cfg, fetchMock(200, { id: "s1", orchestrator: true }, calls));
    await api.setOrchestrator("s1", true, { interrupt: true });
    await api.setOrchestrator("s1", false);
    expect(calls.map((c) => JSON.parse(String(c.init?.body)))).toEqual([
      { orchestrator: true, interrupt: true },
      { orchestrator: false },
    ]);
  });

  it("409 orchestrator_has_children chega como ApiError com o código do daemon", async () => {
    const api = new Api(cfg, fetchMock(409, { error: { code: "orchestrator_has_children", message: "tem executoras vivas" } }));
    await expect(api.setOrchestrator("s1", false)).rejects.toMatchObject({ status: 409, code: "orchestrator_has_children" });
    await expect(api.setOrchestrator("s1", false)).rejects.toBeInstanceOf(ApiError);
  });

  it("renameSession manda POST /rename com {title} e devolve a sessão", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const api = new Api(cfg, fetchMock(200, { id: "s1", title: "Novo nome" }, calls));
    const r = await api.renameSession("s 1", "Novo nome");
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/sessions/s%201/rename");
    expect(calls[0].init?.method).toBe("POST");
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ title: "Novo nome" });
    expect(r.title).toBe("Novo nome");
  });

  it("endSession só usa cascade quando pedido; getOutput leva ?bytes", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const api = new Api(cfg, fetchMock(204, undefined, calls));
    await api.endSession("s1");
    await api.endSession("s1", true);
    expect(calls.map((c) => c.url)).toEqual([
      "http://127.0.0.1:7420/v1/sessions/s1",
      "http://127.0.0.1:7420/v1/sessions/s1?cascade=true",
    ]);
    expect(calls.every((c) => c.init?.method === "DELETE")).toBe(true);
    const c2: { url: string; init?: RequestInit }[] = [];
    await new Api(cfg, fetchMock(200, { session_id: "s1", status: "ativa", text: "", truncated: false }, c2)).getOutput("s1", 2048);
    expect(c2[0].url).toBe("http://127.0.0.1:7420/v1/sessions/s1/output?bytes=2048");
  });
});

describe("Api (plano 07)", () => {
  type Call = { url: string; init?: RequestInit };
  const base = "http://127.0.0.1:7420";

  it("listHistory e search codificam o texto digitado como parâmetro (entrada hostil não vira caminho)", async () => {
    const calls: Call[] = [];
    const api = new Api(cfg, fetchMock(200, { items: [], next_cursor: null }, calls));
    await api.listHistory({ q: 'a&b=c "x" /../', limit: 20, cursor: "c 1" });
    await api.search('x" OR 1=1 --', 5);
    expect(calls[0].url).toBe(`${base}/v1/history?q=a%26b%3Dc+%22x%22+%2F..%2F&limit=20&cursor=c+1`);
    expect(calls[1].url).toBe(`${base}/v1/search?q=x%22+OR+1%3D1+--&limit=5`);
    expect(calls.every((c) => c.init?.method === "GET")).toBe(true);
  });

  it("listHistory sem opções não manda query string", async () => {
    const calls: Call[] = [];
    await new Api(cfg, fetchMock(200, { items: [], next_cursor: null }, calls)).listHistory();
    expect(calls[0].url).toBe(`${base}/v1/history`);
  });

  it("search devolve só os itens", async () => {
    const api = new Api(cfg, fetchMock(200, { items: [{ session_id: "s" }] }));
    expect(await api.search("ab")).toEqual([{ session_id: "s" }]);
  });

  it("renewPreview é POST sem corpo; renew leva Idempotency-Key e o corpo", async () => {
    const calls: Call[] = [];
    const api = new Api(cfg, fetchMock(200, { id: "n" }, calls));
    await api.renewPreview("a/b");
    await api.renew("old", { summary: "texto", account: "g", reparent_children: true }, "k-1");
    expect(calls[0].url).toBe(`${base}/v1/sessions/a%2Fb/renew/preview`);
    expect(calls[0].init?.method).toBe("POST");
    expect(calls[1].url).toBe(`${base}/v1/sessions/old/renew`);
    expect((calls[1].init?.headers as Record<string, string>)["Idempotency-Key"]).toBe("k-1");
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ summary: "texto", account: "g", reparent_children: true });
  });

  it("resumeSession sem conta não manda corpo; com conta manda {account}", async () => {
    const calls: Call[] = [];
    const api = new Api(cfg, fetchMock(200, { id: "n" }, calls));
    await api.resumeSession("s1");
    await api.resumeSession("s1", "trabalho");
    expect(calls[0].init?.body).toBeUndefined();
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ account: "trabalho" });
  });

  it("forkSession: POST /fork com o id escapado; sem opções não manda corpo, com worktree manda {worktree:true}", async () => {
    const calls: Call[] = [];
    const api = new Api(cfg, fetchMock(201, { id: "novo" }, calls));
    await api.forkSession("a/b");
    await api.forkSession("s1", { worktree: true });
    expect(calls[0].url).toBe(`${base}/v1/sessions/a%2Fb/fork`);
    expect(calls[0].init?.method).toBe("POST");
    expect(calls[0].init?.body).toBeUndefined();
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ worktree: true });
  });

  it("getTimeline leva limit e cursor; 409 session_busy vira ApiError com o código", async () => {
    const calls: Call[] = [];
    await new Api(cfg, fetchMock(200, { items: [], next_cursor: null }, calls)).getTimeline("orq", { limit: 50, cursor: "x" });
    expect(calls[0].url).toBe(`${base}/v1/sessions/orq/timeline?limit=50&cursor=x`);
    const erro = await new Api(cfg, fetchMock(409, { error: { code: "session_busy", message: "ocupada" } })).renewPreview("s").catch((e) => e);
    expect(erro).toBeInstanceOf(ApiError);
    expect(erro).toMatchObject({ status: 409, code: "session_busy" });
  });

  it("daemon que não responde vira erro de tempo esgotado (não fica carregando para sempre)", async () => {
    vi.useFakeTimers();
    try {
      // fetch que só termina quando o AbortSignal dispara, como o de verdade
      const preso = ((_url: string, init?: RequestInit) =>
        new Promise((_res, rej) => init?.signal?.addEventListener("abort", () => rej(new DOMException("abortado", "AbortError"))))) as unknown as typeof fetch;
      const p = new Api(cfg, preso).getCostSummary(30).catch((e) => e);
      await vi.advanceTimersByTimeAsync(30_000);
      const erro = await p;
      expect(erro).toBeInstanceOf(ApiError);
      expect(erro).toMatchObject({ status: 0, code: "timeout" });
      expect(erro.message).toMatch(/demorou/);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("Api.anexar (plano 27)", () => {
  it("manda os BYTES crus em POST /v1/sessions/{id}/anexos?name=, com Bearer e sem JSON", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const api = new Api(cfg, fetchMock(201, { path: "/p/a.png", name: "a.png", bytes: 1, type: "image/png" }, calls));
    const f = new File(["x"], "Captura de Tela 1.png", { type: "image/png" });
    const r = await api.anexar("s 1", f);
    expect(r.path).toBe("/p/a.png");
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/sessions/s%201/anexos?name=Captura%20de%20Tela%201.png");
    expect(calls[0].init?.method).toBe("POST");
    expect(calls[0].init?.body).toBe(f);
    const h = calls[0].init?.headers as Record<string, string>;
    expect(h["Content-Type"]).toBe("application/octet-stream");
    expect(h.Authorization).toBe("Bearer segredo-abc");
  });

  it("erro do daemon vira ApiError com a mensagem em português do envelope", async () => {
    const api = new Api(cfg, fetchMock(413, { error: { code: "payload_too_large", message: "o arquivo passa de 20 MB" } }));
    await expect(api.anexar("s1", new File(["x"], "a.png"))).rejects.toMatchObject({ status: 413, code: "payload_too_large", message: "o arquivo passa de 20 MB" });
  });
});


describe("Api: conectores e skills (plano 26, contrato do plano 25)", () => {
  it("getConectores e getSkills leem as rotas da sessão", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const api = new Api(cfg, fetchMock(200, [], calls));
    await api.getConectores("s 1");
    await api.getSkills("s 1");
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/sessions/s%201/connectors");
    expect(calls[1].url).toBe("http://127.0.0.1:7420/v1/skills?session=s%201");
  });

  it("setConector faz PUT com {ligado} e devolve aplica_em", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const api = new Api(cfg, fetchMock(200, { aplica_em: "proximo_turno" }, calls));
    expect(await api.setConector("s1", "claude.ai/Gmail", true)).toEqual({ aplica_em: "proximo_turno" });
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/sessions/s1/connectors/claude.ai%2FGmail");
    expect(calls[0].init?.method).toBe("PUT");
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ ligado: true });
  });

  it("autenticarConector faz POST em /autenticar e devolve url e instrução", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const api = new Api(cfg, fetchMock(200, { url: "https://x.example/login", instrucao: "Entre." }, calls));
    expect(await api.autenticarConector("s1", "gmail")).toEqual({ url: "https://x.example/login", instrucao: "Entre." });
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/sessions/s1/connectors/gmail/autenticar");
    expect(calls[0].init?.method).toBe("POST");
  });
});

describe("Api: ícone do conector (plano 43)", () => {
  const resp = (status: number, body: BodyInit | null, tipo?: string) => async () =>
    new Response(body, { status, headers: tipo ? { "Content-Type": tipo } : {} });

  it("devolve data URL com o tipo do daemon e manda o token", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const api = new Api(cfg, async (url, init) => {
      calls.push({ url: String(url), init });
      return new Response(new Uint8Array([0x89, 0x50, 0x4e, 0x47]), { status: 200, headers: { "Content-Type": "image/png" } });
    });
    expect(await api.iconeConector("s 1", "claude.ai-hubspot-abc")).toBe("data:image/png;base64,iVBORw==");
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/sessions/s%201/connectors/claude.ai-hubspot-abc/icon");
    expect((calls[0].init?.headers as Record<string, string>).Authorization).toBe("Bearer segredo-abc");
  });

  it("404 = sem ícone (null); tipo fora da lista também; outro erro lança", async () => {
    expect(await new Api(cfg, resp(404, '{"error":{"code":"not_found","message":"x"}}', "application/json")).iconeConector("s1", "c")).toBeNull();
    expect(await new Api(cfg, resp(200, "<html></html>", "text/html")).iconeConector("s1", "c")).toBeNull();
    await expect(new Api(cfg, resp(500, null)).iconeConector("s1", "c")).rejects.toMatchObject({ status: 500 });
  });
});

describe("Api: agentes (painel, plano 141)", () => {
  it("metricasFuncionarios pede ?dias= e devolve o corpo", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const corpo = { dias: 14, agentes: [] };
    const api = new Api(cfg, fetchMock(200, corpo, calls));
    expect(await api.metricasFuncionarios(14)).toEqual(corpo);
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/funcionarios/metricas?dias=14");
  });

  it("metricasFuncionarios: 404 de daemon sem a rota vira null (sem erro); outro erro continua erro", async () => {
    expect(await new Api(cfg, fetchMock(404, { error: { code: "not_found", message: "x" } })).metricasFuncionarios()).toBeNull();
    await expect(new Api(cfg, fetchMock(500, { error: { code: "internal", message: "x" } })).metricasFuncionarios()).rejects.toMatchObject({ status: 500 });
  });

  it("funcionario(id) busca só um agente", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    await new Api(cfg, fetchMock(200, { id: "a/b" }, calls)).funcionario("a/b");
    expect(calls[0].url).toBe("http://127.0.0.1:7420/v1/funcionarios/a%2Fb");
  });
});
