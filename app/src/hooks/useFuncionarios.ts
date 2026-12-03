import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Funcionario, FuncionariosResumo, PodiumEvent } from "@contrato/types";
import type { MetricasFuncionarios } from "@/components/agentes/tipos";
import { Api, type DaemonConfig } from "@/lib/api";

export type FuncionariosCarga = "carregando" | "ok" | "erro";

/**
 * Agentes: GET ao abrir e a cada reconexão. Evento `funcionario.*` com `funcionario_id` refaz só aquele agente (GET dele, resumo e,
 * ao terminar uma execução, as métricas) e soma em `ticks[id]`; sem id, ou agente novo, recarrega a lista. `tick` soma a cada evento
 * (o histórico aberto se atualiza por ele).
 */
export function useFuncionarios(cfg: DaemonConfig) {
  const [lista, setLista] = useState<Funcionario[]>([]);
  const [resumo, setResumo] = useState<FuncionariosResumo | null>(null);
  const [metricas, setMetricas] = useState<MetricasFuncionarios | null>(null);
  const [carga, setCarga] = useState<FuncionariosCarga>("carregando");
  const [message, setMessage] = useState("");
  const [tick, setTick] = useState(0);
  const [ticks, setTicks] = useState<Record<string, number>>({});
  const alive = useRef(true);
  const api = useMemo(() => new Api(cfg), [cfg]);

  /** Métricas são enfeite do painel: rota ausente (null) ou falha não derruba a lista; a falha mantém as anteriores. */
  const carregarMetricas = useCallback(async () => {
    try {
      const m = await api.metricasFuncionarios(14);
      if (alive.current) setMetricas(m);
    } catch {
      /* painel segue com o que já tinha */
    }
  }, [api]);

  const load = useCallback(async () => {
    try {
      const [l, r] = await Promise.all([api.listarFuncionarios(), api.resumoFuncionarios()]);
      if (!alive.current) return;
      setLista(l);
      setResumo(r);
      setCarga("ok");
      void carregarMetricas();
    } catch (e) {
      if (!alive.current) return;
      setMessage((e as Error).message || "Não consegui carregar os agentes.");
      setCarga("erro");
    }
  }, [api, carregarMetricas]);

  useEffect(() => {
    alive.current = true;
    void load();
    return () => {
      alive.current = false;
    };
  }, [load]);

  const refazerUm = useCallback(
    async (id: string, terminou: boolean) => {
      try {
        const [f, r] = await Promise.all([api.funcionario(id), api.resumoFuncionarios()]);
        if (!alive.current) return;
        setLista((l) => (l.some((x) => x.id === id) ? l.map((x) => (x.id === id ? f : x)) : l));
        setResumo(r);
        if (terminou) void carregarMetricas();
      } catch {
        void load(); // não deixa o cartão velho: na dúvida, a lista inteira
      }
    },
    [api, carregarMetricas, load],
  );

  const onEvent = useCallback(
    (ev: PodiumEvent) => {
      const tipo: string = ev.type; // o daemon também emite funcionario.criado/editado/estado, fora da união do contrato
      if (!tipo.startsWith("funcionario.")) return;
      setTick((t) => t + 1);
      const id = (ev.data as { funcionario_id?: string } | undefined)?.funcionario_id;
      if (!id || tipo === "funcionario.criado") {
        void load();
        return;
      }
      setTicks((t) => ({ ...t, [id]: (t[id] ?? 0) + 1 }));
      void refazerUm(id, tipo === "funcionario.execucao_terminada");
    },
    [load, refazerUm],
  );

  /** Resposta de um POST/PATCH/estado: a tela se atualiza sem esperar o evento (agente novo entra na lista, em ordem de nome). */
  const atualizado = useCallback(
    (f: Funcionario) =>
      setLista((l) => (l.some((x) => x.id === f.id) ? l.map((x) => (x.id === f.id ? f : x)) : [...l, f].sort((a, b) => a.nome.localeCompare(b.nome, "pt-BR")))),
    [],
  );

  return { lista, resumo, metricas, carga, message, tick, ticks, reload: load, onEvent, atualizado };
}
