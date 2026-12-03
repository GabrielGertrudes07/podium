// Plano 180: estado da prévia do app do worktree de uma sessão ("Rodar"). Lê o daemon ao trocar de sessão e confere a cada 5 s
// enquanto roda (o processo pode cair sozinho); subir e parar são ações do dono. O painel mostra a URL pelo ArtifactsProvider.
import { useCallback, useEffect, useRef, useState } from "react";
import type { PreviaApp } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { useIntervaloVisivel } from "./useIntervaloVisivel";

export interface UsoPreviaApp {
  /** null = ainda não leu, ou o daemon não conhece a rota (versão antiga): nada a mostrar. */
  previa: PreviaApp | null;
  /** O repositório declara [run]: vale mostrar Rodar / Ver rodando. */
  disponivel: boolean;
  rodando: boolean;
  pendente: "subindo" | "parando" | null;
  erro: string;
  /** Sobe o app e devolve a URL (null se falhou; o motivo fica em `erro`). */
  rodar: () => Promise<string | null>;
  parar: () => Promise<void>;
}

const CONFERE_MS = 5000;

export function usePreviaApp(cfg: DaemonConfig, sessionId: string | null, ativo = true): UsoPreviaApp {
  const [previa, setPrevia] = useState<PreviaApp | null>(null);
  const [pendente, setPendente] = useState<UsoPreviaApp["pendente"]>(null);
  const [erro, setErro] = useState("");
  const sessaoAtual = useRef(sessionId);
  sessaoAtual.current = sessionId;

  const ler = useCallback(async () => {
    if (!sessionId) return;
    try {
      const p = await new Api(cfg).getPreviaApp(sessionId);
      if (sessaoAtual.current === sessionId) setPrevia(p);
    } catch (e) {
      // Daemon antigo (sem a rota) ou sem resposta: não é erro do dono; a prévia só não aparece.
      if (!(e instanceof ApiError) && sessaoAtual.current === sessionId) setPrevia(null);
    }
  }, [cfg, sessionId]);

  useEffect(() => {
    setPrevia(null);
    setErro("");
    if (!sessionId || !ativo) return;
    void ler();
  }, [sessionId, ativo, ler]);

  const estado = previa?.estado;
  useIntervaloVisivel(() => void ler(), CONFERE_MS, !!sessionId && ativo && estado === "rodando");

  const rodar = useCallback(async () => {
    if (!sessionId || pendente) return null;
    setPendente("subindo");
    setErro("");
    try {
      const p = await new Api(cfg).subirPreviaApp(sessionId);
      if (sessaoAtual.current === sessionId) setPrevia(p);
      return p.url || null;
    } catch (e) {
      if (sessaoAtual.current === sessionId) setErro(e instanceof Error ? e.message : "Não consegui rodar o app.");
      return null;
    } finally {
      setPendente(null);
    }
  }, [cfg, sessionId, pendente]);

  const parar = useCallback(async () => {
    if (!sessionId || pendente) return;
    setPendente("parando");
    setErro("");
    try {
      const p = await new Api(cfg).pararPreviaApp(sessionId);
      if (sessaoAtual.current === sessionId) setPrevia(p);
    } catch (e) {
      if (sessaoAtual.current === sessionId) setErro(e instanceof Error ? e.message : "Não consegui parar o app.");
    } finally {
      setPendente(null);
    }
  }, [cfg, sessionId, pendente]);

  return { previa, disponivel: !!previa && previa.estado !== "indisponivel", rodando: previa?.estado === "rodando", pendente, erro, rodar, parar };
}
