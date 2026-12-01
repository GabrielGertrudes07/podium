// Plano 77: o app percebe que há um cliente novo instalado (dist/version.json diferente da build carregada) e oferece recarregar.
import { useCallback, useEffect, useState } from "react";
import { ehElectron } from "./ambiente";

export const BUILD_ATUAL: string = typeof __PODIUM_BUILD__ === "string" ? __PODIUM_BUILD__ : "dev";
export const INTERVALO_VERSAO_MS = 5 * 60 * 1000;
/** O compositor escuta este evento e grava o rascunho na hora (sem esperar o debounce). */
export const EVENTO_SALVAR_RASCUNHOS = "podium:salvar-rascunhos";
const PREFIXO_RASCUNHO = "podium:rascunho:";

/**
 * Build publicada agora, ou null em qualquer falha (rede, 404, JSON ruim): erro nunca vira faixa falsa.
 * Desktop: `app://podium/version.json` (o protocolo lê do disco a cada pedido). PWA: o mesmo caminho relativo da página.
 */
export async function consultarVersao(f: typeof fetch = fetch): Promise<string | null> {
  try {
    const r = await f(`./version.json?t=${Date.now()}`, { cache: "no-store" });
    if (!r.ok) return null;
    const v = (await r.json()) as { build?: unknown };
    return typeof v.build === "string" && v.build !== "" ? v.build : null;
  } catch {
    return null;
  }
}

/** Salva os rascunhos agora e diz se algum tem texto (o localStorage é onde o compositor os guarda, por sessão). */
export function salvarRascunhosETemTexto(): boolean {
  try {
    window.dispatchEvent(new Event(EVENTO_SALVAR_RASCUNHOS));
    for (let i = 0; i < localStorage.length; i++) {
      const k = localStorage.key(i);
      if (!k?.startsWith(PREFIXO_RASCUNHO)) continue;
      try {
        const v = JSON.parse(localStorage.getItem(k) ?? "") as { texto?: unknown };
        if (typeof v.texto === "string" && v.texto.trim() !== "") return true;
      } catch {
        /* estragado: não conta */
      }
    }
  } catch {
    /* sem localStorage */
  }
  return false;
}

/** Recarrega o cliente: desktop reabre o app (IPC); PWA recarrega a página. */
export async function recarregarCliente(): Promise<void> {
  if (ehElectron() && window.podium?.relaunch) {
    await window.podium.relaunch();
    return;
  }
  location.reload();
}

/** `true` quando a build publicada difere da carregada. Consulta a cada 5 min e ao ganhar foco. */
export function useVersaoNova(construcao: string = BUILD_ATUAL, f: typeof fetch = fetch): boolean {
  const [nova, setNova] = useState(false);
  const checar = useCallback(async () => {
    const publicada = await consultarVersao(f);
    if (publicada !== null && publicada !== construcao) setNova(true);
  }, [construcao, f]);
  useEffect(() => {
    void checar();
    const t = setInterval(() => void checar(), INTERVALO_VERSAO_MS);
    const foco = () => void checar();
    const visivel = () => {
      if (document.visibilityState === "visible") void checar();
    };
    window.addEventListener("focus", foco);
    document.addEventListener("visibilitychange", visivel);
    return () => {
      clearInterval(t);
      window.removeEventListener("focus", foco);
      document.removeEventListener("visibilitychange", visivel);
    };
  }, [checar]);
  return nova;
}
