import { useEffect, useRef, useState } from "react";
import type { AvisoRetido, Saude } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { useIntervaloVisivel } from "./useIntervaloVisivel";

/** De quanto em quanto tempo o app relê a saúde do daemon (hooks e versão). */
export const SAUDE_POLL_MS = 30_000;

export interface FaixasDaSaude {
  /** Canal de hooks fora do ar: status e avisos não são confiáveis. */
  hooksFora: boolean;
  /** O binário no disco é mais novo que o processo: o dono decide quando reiniciar. */
  versaoAntiga: boolean;
  /** Plano 33: sessão ativa produzindo saída sem hook há muito tempo (o socket atende, os hooks não chegam). */
  hooksSilenciosos: boolean;
  /** Plano 33: avisos à mãe que o daemon não digitou (estado desconhecido); vão por esperar_filhas. */
  avisosRetidos: AvisoRetido[];
  saude: Saude | null;
}

/**
 * Plano 28 (função pura): só afirma problema quando o daemon o afirma (`hooks_ok === false`, `versao_divergente === true`).
 * Daemon antigo (sem a rota), resposta estranha ou falha de rede NÃO viram faixa: "daemon fora do ar" já tem a sua tela.
 */
export function faixasDaSaude(s: Saude | null): FaixasDaSaude {
  return {
    hooksFora: s?.hooks_ok === false,
    versaoAntiga: s?.versao_divergente === true,
    hooksSilenciosos: s?.hooks_silenciosos === true,
    avisosRetidos: Array.isArray(s?.avisos_retidos) ? s.avisos_retidos : [],
    saude: s,
  };
}

export function useSaudeDaemon(cfg: DaemonConfig): FaixasDaSaude {
  const [saude, setSaude] = useState<Saude | null>(null);
  const lerRef = useRef<() => void>(() => {});
  useEffect(() => {
    let vivo = true;
    const ler = async () => {
      try {
        const s = await new Api(cfg).getSaude();
        if (vivo) setSaude(s);
      } catch {
        if (vivo) setSaude(null);
      }
    };
    void ler();
    lerRef.current = () => void ler();
    return () => {
      vivo = false;
      lerRef.current = () => {};
    };
  }, [cfg]);
  useIntervaloVisivel(() => lerRef.current(), SAUDE_POLL_MS);
  return faixasDaSaude(saude);
}
