import type { Account } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";

/** Até aqui a lista em cache vale como fresca e o diálogo não consulta de novo (o daemon já guarda a cota por 5 min). */
export const ACCOUNTS_TTL_MS = 30_000;

interface Entry {
  items: Account[];
  at: number;
}

type Fetcher = (cfg: DaemonConfig) => Promise<Account[]>;
const padrao: Fetcher = (cfg) => new Api(cfg).listAccounts();

const cache = new Map<string, Entry>();
const voando = new Map<string, Promise<Account[]>>();
/** Geração por conexão: uma consulta só grava no cache se ainda for a mais recente que começou (a velha não pisa na nova). */
const geracao = new Map<string, number>();
const ouvintes = new Set<() => void>();

const chave = (cfg: DaemonConfig) => `${cfg.addr}|${cfg.token}`;

/** Última lista boa desta conexão (ou `undefined` se ainda não veio nenhuma). */
export function lerContas(cfg: DaemonConfig): Entry | undefined {
  return cache.get(chave(cfg));
}

/** Avisa quando uma consulta termina e o cache muda. Devolve a função que cancela. */
export function ouvirContas(fn: () => void): () => void {
  ouvintes.add(fn);
  return () => ouvintes.delete(fn);
}

/**
 * Stale-while-revalidate: devolve a lista em cache na hora e, se ela passou de ACCOUNTS_TTL_MS (ou `forcar`), consulta
 * o daemon em segundo plano. Consultas simultâneas viram uma só, exceto `forcar`: ele sempre consulta de novo (quem acabou
 * de criar/editar/apagar uma conta não pode receber a resposta de uma consulta que começou antes), e a resposta da
 * consulta antiga, chegando depois, não sobrescreve a nova. Falha mantém a lista antiga e rejeita só quem esperou.
 */
export function atualizarContas(
  cfg: DaemonConfig,
  opts: { forcar?: boolean; agora?: () => number; fetcher?: Fetcher } = {},
): Promise<Account[]> {
  const k = chave(cfg);
  const agora = (opts.agora ?? Date.now)();
  const atual = cache.get(k);
  if (atual && !opts.forcar && agora - atual.at < ACCOUNTS_TTL_MS) return Promise.resolve(atual.items);
  const em = voando.get(k);
  if (em && !opts.forcar) return em;
  const minha = (geracao.get(k) ?? 0) + 1;
  geracao.set(k, minha);
  const p: Promise<Account[]> = (opts.fetcher ?? padrao)(cfg)
    .then((items) => {
      if (geracao.get(k) === minha) {
        cache.set(k, { items, at: agora });
        ouvintes.forEach((f) => f());
      }
      return items;
    })
    .finally(() => {
      if (voando.get(k) === p) voando.delete(k);
    });
  voando.set(k, p);
  return p;
}

/** Só para testes: esvazia tudo. */
export function limparContas() {
  cache.clear();
  voando.clear();
  geracao.clear();
}
