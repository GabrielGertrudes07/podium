import { useEffect, useSyncExternalStore } from "react";
import type { CostSummary, SessionCost } from "@contrato/types";
import { summaryKey, type CostStore, type Entry } from "@/lib/costStore";

/** Resumo de custo de N dias: um GET ao abrir (ou nenhum, se o dado ainda está fresco); depois só por cost.updated. */
export function useSummary(store: CostStore, days: number, account = ""): Entry<CostSummary> {
  useEffect(() => {
    void store.loadSummary(days, false, account);
    return store.watch(summaryKey(days, account));
  }, [store, days, account]);
  return useSyncExternalStore(store.subscribe, () => store.summary(days, account));
}

export function useSessionCost(store: CostStore, id: string): Entry<SessionCost> {
  useEffect(() => {
    void store.loadSessionCost(id);
    return store.watch(`c:${id}`);
  }, [store, id]);
  return useSyncExternalStore(store.subscribe, () => store.sessionCost(id));
}

/** Gasto de hoje (resumo ou evento mais recente); null antes do primeiro dado. */
export function useToday(store: CostStore): number | null {
  return useSyncExternalStore(store.subscribe, () => store.today);
}
