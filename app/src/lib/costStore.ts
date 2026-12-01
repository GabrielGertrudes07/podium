// Cache e revalidação dos dados de custo. Regras (plano 11, item D):
// - um GET por tela: pedido em andamento é compartilhado, dado fresco não é pedido de novo;
// - sem polling: o evento cost.updated só marca o dado como velho e revalida (com atraso agrupado)
//   o que alguma tela está olhando agora;
// - o app mostra exatamente o que a API devolve; nada é recalculado aqui.
import type { CostSummary, PodiumEvent, SessionCost } from "@contrato/types";
import type { Api } from "./api";

export interface Entry<T> {
  data?: T;
  error?: { status: number; message: string };
  loading: boolean;
  stale: boolean;
}

const VAZIO: Entry<never> = { loading: false, stale: true };

type CostApi = Pick<Api, "getCostSummary" | "getSessionCost">;

export interface StoreOptions {
  /** Atraso para agrupar vários cost.updated numa só revalidação. */
  debounceMs?: number;
  /** Espera antes de pedir de novo um resumo parcial (importing). */
  importRetryMs?: number;
}

function summaryOk(x: unknown): x is CostSummary {
  const s = x as CostSummary | null;
  return !!s && typeof s === "object" && !!s.totals && Array.isArray(s.by_day) && Array.isArray(s.by_session) && Array.isArray(s.alerts);
}
function sessionCostOk(x: unknown): x is SessionCost {
  const s = x as SessionCost | null;
  return !!s && typeof s === "object" && typeof s.total_usd === "number" && Array.isArray(s.by_model) && Array.isArray(s.by_executor);
}

/** Chave do resumo: período e conta ("" = todas, que mantém a chave `s:<dias>` de antes do plano 66). */
export function summaryKey(days: number, account = ""): string {
  return account ? `s:${days}:${account}` : `s:${days}`;
}
function parseSummaryKey(key: string): { days: number; account: string } {
  const [d, ...rest] = key.slice(2).split(":");
  return { days: Number(d), account: rest.join(":") };
}

export class CostStore {
  private entries = new Map<string, Entry<unknown>>();
  private inflight = new Set<string>();
  private watchers = new Map<string, number>();
  private listeners = new Set<() => void>();
  private timer: ReturnType<typeof setTimeout> | undefined;
  private _today: number | null = null;
  /** Sobe a cada evento/reconexão: resposta que começou antes não pode se passar por dado fresco. */
  private version = 0;

  constructor(
    private api: CostApi,
    private opts: StoreOptions = {},
  ) {}

  // ---- leitura (useSyncExternalStore)
  subscribe = (l: () => void) => {
    this.listeners.add(l);
    return () => void this.listeners.delete(l);
  };
  private emit() {
    for (const l of [...this.listeners]) l();
  }
  summary(days: number, account = ""): Entry<CostSummary> {
    return (this.entries.get(summaryKey(days, account)) as Entry<CostSummary> | undefined) ?? VAZIO;
  }
  sessionCost(id: string): Entry<SessionCost> {
    return (this.entries.get(`c:${id}`) as Entry<SessionCost> | undefined) ?? VAZIO;
  }
  /** Gasto de hoje: o último valor visto (resumo ou evento); null antes do primeiro. */
  get today(): number | null {
    return this._today;
  }
  /** Quantas vezes cada chave foi pedida à API (para teste e diagnóstico). */
  requests = new Map<string, number>();

  // ---- carga
  private set(key: string, e: Entry<unknown>) {
    this.entries.set(key, e);
    this.emit();
  }
  private async load<T>(key: string, force: boolean, fetcher: () => Promise<unknown>, valid: (x: unknown) => x is T) {
    const cur = (this.entries.get(key) as Entry<T> | undefined) ?? VAZIO;
    if (this.inflight.has(key)) return;
    if (cur.data !== undefined && !cur.stale && !force) return;
    this.inflight.add(key);
    const v0 = this.version;
    this.requests.set(key, (this.requests.get(key) ?? 0) + 1);
    this.set(key, { ...cur, loading: true });
    try {
      const data = await fetcher();
      if (!valid(data)) throw Object.assign(new Error("O daemon devolveu uma resposta de custo inesperada."), { status: 0 });
      const velho = this.version !== v0; // chegou evento durante o pedido: este dado já nasceu velho
      this.set(key, { data, loading: false, stale: velho });
      // o gasto de hoje do evento é mais novo que um resumo pedido antes dele
      // (só o resumo de todas as contas: o de uma conta não é o gasto de hoje do app inteiro)
      if (key.startsWith("s:") && !parseSummaryKey(key).account && !velho) this._today = (data as unknown as CostSummary).totals.today_usd;
      this.emit();
      if (velho) this.scheduleRevalidate();
      // Resposta parcial (o daemon ainda importa o histórico): pede de novo até vir completa, só se alguém olha.
      else if (key.startsWith("s:") && (data as unknown as CostSummary).importing) this.scheduleImportRetry(key);
    } catch (e) {
      const err = e as { status?: number; message?: string };
      // Mantém o último dado bom (se houver) e mostra o erro; o próximo pedido tenta de novo.
      this.set(key, {
        data: cur.data,
        error: { status: err.status ?? 0, message: err.message ?? "Não consegui carregar o custo." },
        loading: false,
        stale: true,
      });
    } finally {
      this.inflight.delete(key);
    }
  }

  loadSummary(days: number, force = false, account = "") {
    return this.load(summaryKey(days, account), force, () => (account ? this.api.getCostSummary(days, account) : this.api.getCostSummary(days)), summaryOk);
  }
  loadSessionCost(id: string, force = false) {
    return this.load(`c:${id}`, force, () => this.api.getSessionCost(id), sessionCostOk);
  }

  // ---- quem está olhando (só o que alguém vê é revalidado)
  watch(key: string): () => void {
    this.watchers.set(key, (this.watchers.get(key) ?? 0) + 1);
    return () => {
      const n = (this.watchers.get(key) ?? 1) - 1;
      if (n <= 0) this.watchers.delete(key);
      else this.watchers.set(key, n);
    };
  }

  // ---- eventos
  /** cost.updated: atualiza o gasto de hoje na hora, marca tudo como velho e agenda uma revalidação. */
  onEvent(ev: PodiumEvent) {
    if (ev.type !== "cost.updated") return;
    this.version++;
    if (typeof ev.data.today_usd === "number") {
      this._today = ev.data.today_usd;
      this.emit();
    }
    this.markStale();
    this.scheduleRevalidate();
  }
  /** Reconexão do WebSocket (não a primeira): os eventos perdidos não voltam, então revalida. */
  onReconnect() {
    this.version++;
    this.markStale();
    this.scheduleRevalidate(0);
  }
  private markStale() {
    for (const [k, e] of this.entries) this.entries.set(k, { ...e, stale: true });
    this.emit();
  }
  private scheduleRevalidate(ms = this.opts.debounceMs ?? 5000) {
    // Agrupa sem adiar para sempre: o primeiro evento arma o relógio e os seguintes entram na mesma
    // revalidação (com eventos a cada poucos segundos, um debounce que reinicia nunca dispararia).
    if (this.timer && ms > 0) return;
    if (this.timer) clearTimeout(this.timer);
    this.timer = setTimeout(() => {
      this.timer = undefined;
      for (const key of this.watchers.keys()) {
        if (key.startsWith("s:")) {
          const k = parseSummaryKey(key);
          void this.loadSummary(k.days, false, k.account);
        }
        else if (key.startsWith("c:")) void this.loadSessionCost(key.slice(2));
      }
    }, ms);
  }
  private retryTimers = new Map<string, ReturnType<typeof setTimeout>>();
  private scheduleImportRetry(key: string) {
    if (this.retryTimers.has(key)) return;
    this.retryTimers.set(
      key,
      setTimeout(() => {
        this.retryTimers.delete(key);
        if (this.watchers.has(key)) {
          const k = parseSummaryKey(key);
          void this.loadSummary(k.days, true, k.account);
        }
      }, this.opts.importRetryMs ?? 3000),
    );
  }
  dispose() {
    for (const t of this.retryTimers.values()) clearTimeout(t);
    this.retryTimers.clear();
    if (this.timer) clearTimeout(this.timer);
    this.listeners.clear();
  }
}
