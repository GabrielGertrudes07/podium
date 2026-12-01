import { useCallback, useEffect, useRef, useState } from "react";
import type { Account } from "@contrato/types";
import type { DaemonConfig } from "@/lib/api";
import { atualizarContas, lerContas, ouvirContas } from "@/lib/accountsCache";

export type AccountsState = "carregando" | "ok" | "erro";

/**
 * Contas (com cota) em stale-while-revalidate: com lista em cache o estado já nasce "ok" (os cartões aparecem na hora)
 * e a revalidação roda em segundo plano; sem cache, "carregando" até a primeira resposta. Falha com cache mantém a
 * lista; sem cache vira "erro" (o diálogo oferece "Tentar de novo"). O Shell esquenta o cache ao abrir o app.
 */
export function useAccounts(cfg: DaemonConfig, enabled: boolean) {
  const [items, setItems] = useState<Account[]>(() => lerContas(cfg)?.items ?? []);
  const [state, setState] = useState<AccountsState>(() => (lerContas(cfg) ? "ok" : "carregando"));
  const [message, setMessage] = useState("");
  const alive = useRef(true);

  const load = useCallback(
    async (forcar = false) => {
      if (!lerContas(cfg)) setState("carregando");
      try {
        const r = await atualizarContas(cfg, { forcar });
        if (!alive.current) return;
        setItems(r);
        setState("ok");
      } catch (e) {
        if (!alive.current) return;
        if (lerContas(cfg)) return; // há lista antiga: segue mostrando os cartões
        setMessage((e as Error).message || "Não consegui carregar as contas.");
        setState("erro");
      }
    },
    [cfg],
  );

  useEffect(() => {
    alive.current = true;
    const parar = ouvirContas(() => {
      const c = lerContas(cfg);
      if (alive.current && c) {
        setItems(c.items);
        setState("ok");
      }
    });
    if (enabled) void load();
    return () => {
      alive.current = false;
      parar();
    };
  }, [enabled, load, cfg]);

  return { items, state, message, reload: () => load(true) };
}

/** Esquenta o cache (ao abrir o app) sem mostrar nada: erro aqui é ignorado, o diálogo tenta de novo ao abrir. */
export function esquentarContas(cfg: DaemonConfig) {
  void atualizarContas(cfg).catch(() => undefined);
}
