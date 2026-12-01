// Onde o app está rodando (plano 09): casca Electron no Mac, ou cliente web (PWA) no celular, pareado por token de dispositivo.
import { useEffect, useState } from "react";

/** Electron expõe `window.podium` pelo preload; o PWA e o navegador comum não. */
export function ehElectron(): boolean {
  return typeof window !== "undefined" && !!window.podium;
}

const LOOPBACK = new Set(["127.0.0.1", "localhost", "::1", "[::1]"]);

/** Aberto de outro aparelho (endereço do Tailscale), não pelo próprio Mac: aí o token só vem do pareamento. */
export function ehAcessoRemoto(host: string = typeof location === "undefined" ? "" : location.hostname): boolean {
  return host !== "" && !LOOPBACK.has(host.toLowerCase());
}

/** Largura de celular. 700 px cobre o celular em pé e deita em paisagem pequena; acima disso a tela cheia cabe. */
export const LARGURA_CELULAR = 700;

/**
 * Layout do celular (MobileShell): só no cliente web, e só em tela estreita ou com toque como ponteiro principal.
 * O Electron nunca entra aqui (o plano 46 cuida do cabeçalho dele).
 */
export function useLayoutCelular(): boolean {
  const consulta = () => {
    if (ehElectron() || typeof window.matchMedia !== "function") return false;
    return window.matchMedia(`(max-width: ${LARGURA_CELULAR}px), (pointer: coarse) and (max-width: 1000px)`).matches;
  };
  const [celular, setCelular] = useState(consulta);
  useEffect(() => {
    if (ehElectron() || typeof window.matchMedia !== "function") return;
    const mq = window.matchMedia(`(max-width: ${LARGURA_CELULAR}px), (pointer: coarse) and (max-width: 1000px)`);
    const f = () => setCelular(mq.matches);
    f();
    mq.addEventListener("change", f);
    return () => mq.removeEventListener("change", f);
  }, []);
  return celular;
}
