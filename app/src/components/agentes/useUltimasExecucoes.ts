import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Funcionario } from "@contrato/types";
import type { Api } from "@/lib/api";
import type { UltimasExecucoes } from "./estado";
import type { MetricaAgente, MetricasFuncionarios } from "./tipos";

/**
 * Execução mais recente de cada agente (a lista não traz). Cada agente tem a própria chave de atualização: `ticks[id]` quando a tela
 * recebe (o evento trouxe `funcionario_id`) ou o `tick` global (celular, sem `ticks`). Só quem mudou de chave busca de novo.
 */
export function useUltimasExecucoes(api: Pick<Api, "execucoesFuncionario">, lista: Funcionario[], ticks: Record<string, number> | undefined, tick: number) {
  const [ultimas, setUltimas] = useState<UltimasExecucoes>({});
  const feito = useRef<Record<string, number>>({});
  const vivo = useRef(true);

  const refazer = useCallback(
    (id: string) => {
      api
        .execucoesFuncionario(id, undefined, 1)
        .then((r) => vivo.current && setUltimas((u) => ({ ...u, [id]: r.execucoes[0] ?? null })))
        .catch(() => {
          delete feito.current[id]; // a próxima passada tenta de novo
        });
    },
    [api],
  );

  useEffect(() => {
    vivo.current = true;
    return () => {
      vivo.current = false;
    };
  }, []);

  useEffect(() => {
    for (const f of lista) {
      const chave = ticks ? (ticks[f.id] ?? 0) : tick;
      if (feito.current[f.id] === chave) continue;
      feito.current[f.id] = chave;
      refazer(f.id);
    }
  }, [lista, ticks, tick, refazer]);

  return { ultimas, refazer };
}

/** Métricas por agente com identidade estável: depois de refazer tudo, só muda o objeto de quem mudou de verdade (os outros cartões não renderizam). */
export function useMetricasPorAgente(metricas: MetricasFuncionarios | null | undefined): Record<string, MetricaAgente> {
  const cache = useRef<Record<string, { texto: string; m: MetricaAgente }>>({});
  return useMemo(() => {
    const novo: Record<string, MetricaAgente> = {};
    const c: Record<string, { texto: string; m: MetricaAgente }> = {};
    for (const m of metricas?.funcionarios ?? []) {
      const texto = JSON.stringify(m);
      const antigo = cache.current[m.funcionario_id];
      const guardado = antigo && antigo.texto === texto ? antigo : { texto, m };
      c[m.funcionario_id] = guardado;
      novo[m.funcionario_id] = guardado.m;
    }
    cache.current = c;
    return novo;
  }, [metricas]);
}
