import { describe, expect, it } from "vitest";
import { Api, ApiError, parear } from "./api";

const cfg = { addr: "https://mac.tail1234.ts.net/", token: "tok-dispositivo" };
type Chamada = { url: string; init?: RequestInit };
const mock = (status: number, body: unknown, calls: Chamada[] = []) =>
  (async (url: string, init?: RequestInit) => {
    calls.push({ url, init });
    return new Response(body === undefined ? null : JSON.stringify(body), { status });
  }) as unknown as typeof fetch;

describe("Api: dispositivos e push", () => {
  it("createDevice / listDevices / revokeDevice usam as rotas certas com Bearer", async () => {
    const calls: Chamada[] = [];
    await new Api(cfg, mock(201, { device: {}, pair_url: "u", pair_code: "c", expires_at: "x" }, calls)).createDevice("Pixel");
    expect(calls[0].url).toBe("https://mac.tail1234.ts.net/v1/devices");
    expect(calls[0].init?.method).toBe("POST");
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ name: "Pixel" });
    const lista = await new Api(cfg, mock(200, { items: [{ id: "a" }] }, calls)).listDevices();
    expect(lista).toEqual([{ id: "a" }]);
    await new Api(cfg, mock(204, undefined, calls)).revokeDevice("a/b");
    expect(calls[2].url).toBe("https://mac.tail1234.ts.net/v1/devices/a%2Fb");
    expect(calls[2].init?.method).toBe("DELETE");
    expect((calls[2].init?.headers as Record<string, string>).Authorization).toBe("Bearer tok-dispositivo");
  });

  it("pushSubscribe e pushUnsubscribe", async () => {
    const calls: Chamada[] = [];
    await new Api(cfg, mock(204, undefined, calls)).pushSubscribe({ endpoint: "https://push.example/x", keys: { p256dh: "p", auth: "a" } } as never);
    await new Api(cfg, mock(204, undefined, calls)).pushUnsubscribe("https://push.example/x");
    expect(calls[0].url).toBe("https://mac.tail1234.ts.net/v1/push/subscribe");
    expect(calls[1].init?.method).toBe("DELETE");
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({ endpoint: "https://push.example/x" });
  });

  it("getOutput com source=transcript e bytes", async () => {
    const calls: Chamada[] = [];
    await new Api(cfg, mock(200, { text: "" }, calls)).getOutput("s1", 32768, "transcript");
    expect(calls[0].url).toBe("https://mac.tail1234.ts.net/v1/sessions/s1/output?bytes=32768&source=transcript");
  });
});

describe("parear", () => {
  it("manda o código no CORPO, sem Authorization e sem código na URL", async () => {
    const calls: Chamada[] = [];
    const r = await parear("https://mac.tail1234.ts.net", "a".repeat(32), mock(200, { token: "t", device: {} }, calls));
    expect(r.token).toBe("t");
    expect(calls[0].url).toBe("https://mac.tail1234.ts.net/v1/pair");
    expect(calls[0].url).not.toContain("a".repeat(32));
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ code: "a".repeat(32) });
    expect(JSON.stringify(calls[0].init?.headers ?? {}).toLowerCase()).not.toContain("authorization");
  });

  it("410 e 429 viram ApiError com o status; rede caída vira network", async () => {
    await expect(parear("http://x", "c", mock(410, { error: { code: "gone", message: "venceu" } }))).rejects.toMatchObject({ status: 410, code: "gone" });
    await expect(parear("http://x", "c", mock(429, { error: { code: "rate_limited", message: "x" } }))).rejects.toMatchObject({ status: 429 });
    const queda = (async () => {
      throw new TypeError("fail");
    }) as unknown as typeof fetch;
    const e = await parear("http://x", "c", queda).catch((x) => x);
    expect(e).toBeInstanceOf(ApiError);
    expect(e.code).toBe("network");
  });
});
