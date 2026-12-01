// Liga o chat ao registro de artifacts (plano 67d): cada evento `artifact` que entra na conversa é registrado uma vez.
// "Ao vivo" = chegou depois que o chat conectou (seq maior que o último do histórico): só isso pode abrir o painel sozinho.
import { useEffect, useRef } from "react";
import type { EstadoChat } from "@/lib/chat/estado";
import type { ConexaoChat } from "@/hooks/useChat";
import { useArtifacts } from "./ArtifactsProvider";

export function useAlimentarArtifacts(sessionId: string, estado: EstadoChat, conexao: ConexaoChat): void {
  const arts = useArtifacts();
  const baseline = useRef<number | null>(null);
  const vistas = useRef<Set<string>>(new Set());
  const sessaoRef = useRef(sessionId);
  if (sessaoRef.current !== sessionId) {
    sessaoRef.current = sessionId;
    baseline.current = null;
    vistas.current = new Set();
  }

  useEffect(() => {
    // O histórico já está na tela quando a conexão fecha: o que existe agora é passado, o que vier depois é ao vivo.
    if (baseline.current === null && conexao === "conectado") baseline.current = estado.entradas.reduce((m, e) => Math.max(m, e.seq), 0);
    for (const e of estado.entradas) {
      if (e.tipo !== "artifact" || vistas.current.has(e.key)) continue;
      vistas.current.add(e.key);
      arts.registrar(sessionId, e.artifact, baseline.current !== null && e.seq > baseline.current);
    }
  }, [estado.entradas, conexao, sessionId, arts]);
}
