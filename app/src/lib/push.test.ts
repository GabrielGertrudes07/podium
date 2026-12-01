import { afterEach, describe, expect, it, vi } from "vitest";
import { ativarPush, chaveParaBytes, desativarPush, estadoPush } from "./push";

function ambiente(opts: { permissao: NotificationPermission; assinatura?: { endpoint: string; unsubscribe: () => Promise<boolean>; toJSON: () => unknown } | null; pedir?: NotificationPermission }) {
  const pushManager = {
    getSubscription: vi.fn(async () => opts.assinatura ?? null),
    subscribe: vi.fn(async () => opts.assinatura ?? { endpoint: "https://push.example/e", unsubscribe: vi.fn(async () => true), toJSON: () => ({ endpoint: "https://push.example/e", keys: { p256dh: "p", auth: "a" } }) }),
  };
  const reg = { pushManager };
  vi.stubGlobal("Notification", Object.assign(vi.fn(), { permission: opts.permissao, requestPermission: vi.fn(async () => opts.pedir ?? opts.permissao) }));
  vi.stubGlobal("PushManager", function () {});
  (window as unknown as { PushManager: unknown }).PushManager = function () {};
  Object.defineProperty(navigator, "serviceWorker", { configurable: true, value: { getRegistration: vi.fn(async () => reg), ready: Promise.resolve(reg) } });
  return { reg, pushManager };
}

afterEach(() => {
  vi.unstubAllGlobals();
  delete (window as unknown as { PushManager?: unknown }).PushManager;
  Reflect.deleteProperty(navigator, "serviceWorker");
});

describe("push: estado", () => {
  it("sem service worker/Push: indisponível", async () => {
    expect(await estadoPush()).toBe("indisponivel");
  });
  it("permissão negada: bloqueado; concedida com assinatura: ligado; sem assinatura: desligado", async () => {
    ambiente({ permissao: "denied" });
    expect(await estadoPush()).toBe("bloqueado");
    ambiente({ permissao: "granted", assinatura: { endpoint: "e", unsubscribe: vi.fn(), toJSON: () => ({}) } });
    expect(await estadoPush()).toBe("ligado");
    ambiente({ permissao: "default" });
    expect(await estadoPush()).toBe("desligado");
  });
});

describe("push: chave e ativação", () => {
  it("chaveParaBytes decodifica base64url com e sem preenchimento", () => {
    expect(Array.from(chaveParaBytes("AQID"))).toEqual([1, 2, 3]);
    expect(Array.from(chaveParaBytes("-_8"))).toEqual([251, 255]);
  });

  it("permissão negada no pedido: bloqueado e nada é enviado ao daemon", async () => {
    ambiente({ permissao: "default", pedir: "denied" });
    const api = { vapidKey: vi.fn(), pushSubscribe: vi.fn() };
    expect(await ativarPush(api as never)).toBe("bloqueado");
    expect(api.pushSubscribe).not.toHaveBeenCalled();
    expect(api.vapidKey).not.toHaveBeenCalled();
  });

  it("fechar o pedido sem escolher mantém desligado", async () => {
    ambiente({ permissao: "default", pedir: "default" });
    expect(await ativarPush({ vapidKey: vi.fn(), pushSubscribe: vi.fn() } as never)).toBe("desligado");
  });

  it("falha do daemon desfaz a assinatura do navegador e propaga o erro", async () => {
    const unsubscribe = vi.fn(async () => true);
    ambiente({ permissao: "granted", pedir: "granted", assinatura: { endpoint: "https://push.example/e", unsubscribe, toJSON: () => ({ endpoint: "https://push.example/e", keys: { p256dh: "p", auth: "a" } }) } });
    // getSubscription devolveria a assinatura: o fluxo real usa subscribe(); o que importa é desfazer
    const api = { vapidKey: vi.fn(async () => ({ public_key: "AQID" })), pushSubscribe: vi.fn(async () => { throw new Error("daemon fora"); }) };
    await expect(ativarPush(api as never)).rejects.toThrow("daemon fora");
    expect(unsubscribe).toHaveBeenCalled();
  });

  it("ativar com sucesso envia a assinatura ao daemon e fica ligado", async () => {
    ambiente({ permissao: "granted", pedir: "granted" });
    const api = { vapidKey: vi.fn(async () => ({ public_key: "AQID" })), pushSubscribe: vi.fn(async () => {}) };
    await ativarPush(api as never);
    expect(api.pushSubscribe).toHaveBeenCalledTimes(1);
    expect(JSON.stringify(api.pushSubscribe.mock.calls[0])).toContain("https://push.example/e");
  });

  it("desativar avisa o daemon e cancela a assinatura; daemon fora do ar não impede", async () => {
    const unsubscribe = vi.fn(async () => true);
    ambiente({ permissao: "granted", assinatura: { endpoint: "https://push.example/e", unsubscribe, toJSON: () => ({}) } });
    const api = { pushUnsubscribe: vi.fn(async () => { throw new Error("fora"); }) };
    await desativarPush(api as never);
    expect(api.pushUnsubscribe).toHaveBeenCalledWith("https://push.example/e");
    expect(unsubscribe).toHaveBeenCalled();
  });
});
