import { beforeEach, describe, expect, it, vi } from "vitest";
import { conta } from "@/test/fixtures";
import { ACCOUNTS_TTL_MS, atualizarContas, lerContas, limparContas } from "./accountsCache";
import { Api, ACCOUNTS_TIMEOUT_MS } from "./api";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };
const a1 = [conta({ id: "a" })];
const a2 = [conta({ id: "a" }), conta({ id: "b" })];

beforeEach(() => limparContas());

describe("cache de contas (stale-while-revalidate)", () => {
  it("dentro do TTL devolve o cache sem consultar; depois dele consulta de novo", async () => {
    const f = vi.fn().mockResolvedValueOnce(a1).mockResolvedValueOnce(a2);
    expect(await atualizarContas(cfg, { fetcher: f, agora: () => 1_000 })).toEqual(a1);
    expect(await atualizarContas(cfg, { fetcher: f, agora: () => 1_000 + ACCOUNTS_TTL_MS - 1 })).toEqual(a1);
    expect(f).toHaveBeenCalledTimes(1);
    expect(await atualizarContas(cfg, { fetcher: f, agora: () => 1_000 + ACCOUNTS_TTL_MS })).toEqual(a2);
    expect(f).toHaveBeenCalledTimes(2);
  });

  it("consultas simultâneas sem forçar viram uma só", async () => {
    let fim!: (v: typeof a1) => void;
    const f = vi.fn(() => new Promise<typeof a1>((r) => (fim = r)));
    const p1 = atualizarContas(cfg, { fetcher: f });
    const p2 = atualizarContas(cfg, { fetcher: f });
    fim(a1);
    expect(await p1).toEqual(a1);
    expect(await p2).toEqual(a1);
    expect(f).toHaveBeenCalledTimes(1);
  });

  // Plano 64 (B): criar uma conta chama forcar; se a leitura periódica de 30 s já estava no ar (iniciada ANTES de criar), o
  // forçar colava nela e devolvia a lista sem a conta nova: "criei e não apareceu".
  it("forçar com uma consulta já no ar faz outra consulta, e a resposta velha, chegando depois, não sobrescreve a nova", async () => {
    const respostas: Array<(v: typeof a1) => void> = [];
    const f = vi.fn(() => new Promise<typeof a1>((r) => respostas.push(r)));
    const velha = atualizarContas(cfg, { fetcher: f }); // a leitura periódica, antes de criar a conta
    const nova = atualizarContas(cfg, { fetcher: f, forcar: true }); // depois de criar
    expect(f).toHaveBeenCalledTimes(2);
    respostas[1](a2); // a nova chega primeiro
    expect(await nova).toEqual(a2);
    respostas[0](a1); // a velha chega atrasada
    await velha;
    expect(lerContas(cfg)?.items).toEqual(a2);
  });

  it("falha mantém a lista antiga no cache e rejeita só quem esperou", async () => {
    await atualizarContas(cfg, { fetcher: async () => a1 });
    await expect(atualizarContas(cfg, { forcar: true, fetcher: async () => Promise.reject(new Error("fora")) })).rejects.toThrow("fora");
    expect(lerContas(cfg)?.items).toEqual(a1);
  });

  it("cada conexão (endereço + token) tem o seu cache", async () => {
    await atualizarContas(cfg, { fetcher: async () => a1 });
    expect(lerContas({ addr: cfg.addr, token: "outro" })).toBeUndefined();
  });
});

describe("timeout de 5 s nas contas", () => {
  it("a consulta que não responde vira erro com mensagem clara em 5 s", async () => {
    vi.useFakeTimers();
    try {
      const fetchImpl = (_u: string, init?: RequestInit) =>
        new Promise<Response>((_, rej) => init?.signal?.addEventListener("abort", () => rej(new DOMException("abort", "AbortError"))));
      const p = new Api(cfg, fetchImpl as never).listAccounts();
      const checa = expect(p).rejects.toThrow("mais de 5 s");
      await vi.advanceTimersByTimeAsync(ACCOUNTS_TIMEOUT_MS);
      await checa;
    } finally {
      vi.useRealTimers();
    }
  });
});
