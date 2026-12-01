// Service worker do PWA (plano 09): só no cliente web, só em build de produção e só depois do pareamento.
// O arquivo (public/sw.js) guarda apenas o casco do app; nada de /v1 passa por ele.
import { ehElectron } from "./ambiente";

export function suportaServiceWorker(): boolean {
  return typeof navigator !== "undefined" && "serviceWorker" in navigator && !ehElectron();
}

/** Registra o service worker. Falha (HTTP puro, navegador antigo, modo privado) não é erro do app: devolve null. */
export async function registrarServiceWorker(): Promise<ServiceWorkerRegistration | null> {
  if (!suportaServiceWorker() || !import.meta.env.PROD) return null;
  try {
    return await navigator.serviceWorker.register("./sw.js", { scope: "./" });
  } catch {
    return null;
  }
}
