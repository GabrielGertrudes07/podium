import { useEffect, useRef } from "react";
import type { Account, Session } from "@contrato/types";
import type { DaemonConfig } from "@/lib/api";
import { atualizarContas, lerContas } from "@/lib/accountsCache";
import { ehSessaoDeLogin } from "@/lib/loginConta";
import { useIntervaloVisivel } from "./useIntervaloVisivel";

interface Opcoes {
  cfg: DaemonConfig;
  sessoes: Session[];
  /** Encerra a sessão de login (o App usa o mesmo DELETE do botão Encerrar, sem cascata). */
  encerrar: (id: string) => Promise<unknown>;
  /** Chamado uma vez por login concluído, com o nome da conta. */
  aoConcluir: (nomeDaConta: string) => void;
  intervaloMs?: number;
  fetcher?: (cfg: DaemonConfig) => Promise<Account[]>;
}

/**
 * Plano 64: terminado o login, a sessão de login se encerra sozinha e o cartão da conta atualiza. Enquanto houver sessão de login viva, lê as
 * contas a cada poucos segundos; a conta que estava sem login quando a sessão apareceu e passa a ter login encerra a sessão. Conta que já
 * tinha login (refazer o login) não é detectável: a sessão fica para o dono encerrar.
 */
export function useLoginConcluido({ cfg, sessoes, encerrar, aoConcluir, intervaloMs = 4000, fetcher }: Opcoes) {
  const vivas = sessoes.filter(ehSessaoDeLogin);
  const temLogin = vivas.length > 0;
  const base = useRef(new Map<string, Account["login"]>()); // id da sessão -> login da conta quando a sessão apareceu
  const feitos = useRef(new Set<string>());
  const tickRef = useRef<() => void>(() => {});
  const atual = useRef({ vivas, encerrar, aoConcluir });
  atual.current = { vivas, encerrar, aoConcluir };

  useEffect(() => {
    if (!temLogin) {
      base.current.clear();
      return;
    }
    let ativo = true;
    // A base já vem do cache (o estado visto na tela quando a sessão apareceu), para um login muito rápido não escapar.
    for (const s of atual.current.vivas) {
      const c = lerContas(cfg)?.items.find((x) => x.id === s.account);
      if (c && !base.current.has(s.id)) base.current.set(s.id, c.login);
    }
    async function tick() {
      let contas: Account[];
      try {
        contas = await atualizarContas(cfg, { forcar: true, fetcher });
      } catch {
        return; // daemon fora do ar: tenta no próximo ciclo
      }
      if (!ativo) return;
      for (const s of atual.current.vivas) {
        const c = contas.find((x) => x.id === s.account);
        if (!c || feitos.current.has(s.id)) continue;
        if (!base.current.has(s.id)) {
          base.current.set(s.id, c.login);
          continue;
        }
        if (base.current.get(s.id) !== "logged_in" && c.login === "logged_in") {
          feitos.current.add(s.id);
          try {
            await atual.current.encerrar(s.id);
            atual.current.aoConcluir(c.name);
          } catch {
            feitos.current.delete(s.id); // não conseguiu encerrar: tenta de novo no próximo ciclo
          }
        }
      }
    }
    tickRef.current = () => void tick();
    return () => {
      ativo = false;
      tickRef.current = () => {};
    };
  }, [temLogin, cfg, fetcher]);
  useIntervaloVisivel(() => tickRef.current(), intervaloMs, temLogin);
}
