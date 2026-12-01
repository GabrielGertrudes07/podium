import { useCallback, useEffect, useRef, useState } from "react";
import type { HistoryItem } from "@contrato/types";
import type { Api } from "@/lib/api";
import { juntaPagina } from "@/lib/historico";

export type HistoricoCarga = "carregando" | "ok" | "erro";

const PAGINA = 20;

type Fonte = Pick<Api, "listHistory">;

/**
 * Histórico paginado por cursor. Mudar a busca recomeça do zero; resposta de uma busca antiga que chega depois
 * da nova é descartada (a tela nunca mostra o resultado de "câm" depois de o dono ter digitado "câmeras").
 */
export function useHistorico(api: Fonte, q: string) {
  const [itens, setItens] = useState<HistoryItem[]>([]);
  const [carga, setCarga] = useState<HistoricoCarga>("carregando");
  const [mensagem, setMensagem] = useState("");
  const [proximo, setProximo] = useState<string | null>(null);
  const [maisCarregando, setMaisCarregando] = useState(false);
  const [erroMais, setErroMais] = useState("");
  const geracao = useRef(0);
  const apiRef = useRef(api);
  apiRef.current = api;

  const carregar = useCallback(async () => {
    const g = ++geracao.current;
    setCarga("carregando");
    setMaisCarregando(false);
    setErroMais("");
    try {
      const r = await apiRef.current.listHistory({ q: q.trim() || undefined, limit: PAGINA });
      if (g !== geracao.current) return;
      setItens(r.items);
      setProximo(r.next_cursor);
      setCarga("ok");
    } catch (e) {
      if (g !== geracao.current) return;
      setItens([]);
      setProximo(null);
      setMensagem((e as Error).message || "Não consegui carregar o histórico.");
      setCarga("erro");
    }
  }, [q]);

  useEffect(() => {
    void carregar();
    return () => {
      geracao.current++; // desmontou ou a busca mudou: o que estiver no ar não vale mais
    };
  }, [carregar]);

  const mais = useCallback(async () => {
    if (!proximo || maisCarregando) return;
    const g = geracao.current;
    setMaisCarregando(true);
    setErroMais("");
    try {
      const r = await apiRef.current.listHistory({ q: q.trim() || undefined, limit: PAGINA, cursor: proximo });
      if (g !== geracao.current) return;
      setItens((atual) => juntaPagina(atual, r.items, (i) => i.session_id));
      setProximo(r.next_cursor);
    } catch (e) {
      if (g !== geracao.current) return;
      setErroMais((e as Error).message || "Não consegui carregar mais.");
    } finally {
      if (g === geracao.current) setMaisCarregando(false);
    }
  }, [proximo, maisCarregando, q]);

  return { itens, carga, mensagem, temMais: proximo !== null, maisCarregando, erroMais, mais, recarregar: carregar };
}
