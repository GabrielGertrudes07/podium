// Notificações push do celular (plano 09). Só o gesto do dono liga: nada de pedir permissão ao abrir.
// O daemon manda mensagens de texto fixo ("Precisa de você", "Sessão terminou"); o service worker mostra e abre o app.
import type { Api } from "./api";
import { suportaServiceWorker } from "./pwa";

export type EstadoPush =
  | "indisponivel" // navegador sem Push/Notification ou sem service worker (ex.: HTTP, iOS fora da tela inicial)
  | "bloqueado" // o dono negou a permissão no navegador: só ele desbloqueia, nas configurações do site
  | "desligado"
  | "ligado";

export function suportaPush(): boolean {
  return suportaServiceWorker() && typeof Notification !== "undefined" && typeof window !== "undefined" && "PushManager" in window;
}

/** base64url → bytes (applicationServerKey do PushManager.subscribe). */
export function chaveParaBytes(b64: string): Uint8Array<ArrayBuffer> {
  const pad = "=".repeat((4 - (b64.length % 4)) % 4);
  const bin = atob((b64 + pad).replace(/-/g, "+").replace(/_/g, "/"));
  const out = new Uint8Array(new ArrayBuffer(bin.length));
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

async function registro(): Promise<ServiceWorkerRegistration | null> {
  try {
    return (await navigator.serviceWorker.getRegistration()) ?? null;
  } catch {
    return null;
  }
}

export async function estadoPush(): Promise<EstadoPush> {
  if (!suportaPush()) return "indisponivel";
  if (Notification.permission === "denied") return "bloqueado";
  const reg = await registro();
  if (!reg) return "desligado";
  try {
    return (await reg.pushManager.getSubscription()) && Notification.permission === "granted" ? "ligado" : "desligado";
  } catch {
    return "desligado";
  }
}

/** Texto do estado, para a tela dizer o que fazer (nunca só "erro"). */
export const TEXTO_PUSH: Record<EstadoPush, string> = {
  indisponivel: "Este navegador não oferece notificações aqui. Instale o Podium na tela inicial (Chrome → Instalar app).",
  bloqueado: "As notificações estão bloqueadas. Libere em Configurações do Android → Apps → Chrome → Notificações (ou no cadeado do site).",
  desligado: "Receba um aviso quando uma sessão precisar de você ou terminar.",
  ligado: "Avisos ligados neste aparelho.",
};

/** Chame num clique. Pede permissão, assina no navegador e entrega a assinatura ao daemon. */
export async function ativarPush(api: Pick<Api, "vapidKey" | "pushSubscribe">): Promise<EstadoPush> {
  if (!suportaPush()) return "indisponivel";
  const permissao = await Notification.requestPermission();
  if (permissao === "denied") return "bloqueado";
  if (permissao !== "granted") return "desligado"; // fechou o pedido sem escolher
  const reg = await navigator.serviceWorker.ready;
  const { public_key } = await api.vapidKey();
  const sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: chaveParaBytes(public_key) });
  const j = sub.toJSON();
  if (!j.endpoint || !j.keys?.p256dh || !j.keys?.auth) {
    await sub.unsubscribe();
    throw new Error("O navegador devolveu uma assinatura incompleta.");
  }
  try {
    await api.pushSubscribe({ endpoint: j.endpoint, keys: { p256dh: j.keys.p256dh, auth: j.keys.auth } });
  } catch (e) {
    await sub.unsubscribe(); // sem o daemon saber, a assinatura só gastaria a do navegador
    throw e;
  }
  return "ligado";
}

export async function desativarPush(api: Pick<Api, "pushUnsubscribe">): Promise<EstadoPush> {
  const reg = await registro();
  const sub = await reg?.pushManager.getSubscription();
  if (sub) {
    try {
      await api.pushUnsubscribe(sub.endpoint);
    } catch {
      /* daemon fora do ar: a assinatura some do navegador de qualquer jeito; o daemon apaga no próximo 404/410 */
    }
    await sub.unsubscribe();
  }
  return estadoPush();
}
