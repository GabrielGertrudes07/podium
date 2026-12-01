import { useCallback, useEffect, useRef, useState } from "react";
import type { Funcionario, FuncionariosResumo, PodiumEvent } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";

export type FuncionariosCarga = "carregando" | "ok" | "erro";

/** Funcionários: GET ao abrir e a cada reconexão; qualquer evento `funcionario.*` refaz a lista e o resumo e soma em `tick` (o histórico aberto se atualiza por ele). */
export function useFuncionarios(cfg: DaemonConfig) {
  const [lista, setLista] = useState<Funcionario[]>([]);
  const [resumo, setResumo] = useState<FuncionariosResumo | null>(null);
  const [carga, setCarga] = useState<FuncionariosCarga>("carregando");
  const [message, setMessage] = useState("");
  const [tick, setTick] = useState(0);
  const alive = useRef(true);

  const load = useCallback(async () => {
    try {
      const api = new Api(cfg);
      const [l, r] = await Promise.all([api.listarFuncionarios(), api.resumoFuncionarios()]);
      if (!alive.current) return;
      setLista(l);
      setResumo(r);
      setCarga("ok");
    } catch (e) {
      if (!alive.current) return;
      setMessage((e as Error).message || "Não consegui carregar os funcionários.");
      setCarga("erro");
    }
  }, [cfg]);

  useEffect(() => {
    alive.current = true;
    void load();
    return () => {
      alive.current = false;
    };
  }, [load]);

  const onEvent = useCallback(
    (ev: PodiumEvent) => {
      if (!ev.type.startsWith("funcionario.")) return;
      setTick((t) => t + 1);
      void load();
    },
    [load],
  );

  /** Resposta de um PATCH/estado: a tela se atualiza sem esperar o evento. */
  const atualizado = useCallback((f: Funcionario) => setLista((l) => l.map((x) => (x.id === f.id ? f : x))), []);

  return { lista, resumo, carga, message, tick, reload: load, onEvent, atualizado };
}
