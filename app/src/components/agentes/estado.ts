import type { Funcionario, FuncionarioExecucao } from "@contrato/types";
import { atrasado, horaSP, quandoSP, ROTULO_EXEC, tomExec } from "@/lib/funcionarios";
import type { FiltroAgente } from "./tipos";

export type TomEstado = "run" | "wait" | "err" | "idle";
export type ChaveEstado = "rodando" | "rascunho" | "pausado" | "atrasado" | "nunca" | "falhou" | "alerta" | "entregue" | "sem_novidade" | "aviso";

export interface EstadoVivo {
  chave: ChaveEstado;
  /** Sempre em palavras: a cor do ponto só reforça. */
  rotulo: string;
  tom: TomEstado;
  /** Complemento curto ao lado do rótulo ("desde 08:58", "2 seguidas"). */
  detalhe?: string;
  /** Uma linha de contexto (alerta, motivo da falha ou da pausa). */
  linha?: string;
}

export type UltimasExecucoes = Record<string, FuncionarioExecucao | null | undefined>;

/** Estado que o cartão mostra, derivado do agente e da execução mais recente. Prioridade: rascunho, pausado, rodando, atrasado, resultado da última. */
export function estadoVivo(f: Funcionario, ult: FuncionarioExecucao | null | undefined, agora: Date = new Date()): EstadoVivo {
  if (f.estado === "rascunho") return { chave: "rascunho", rotulo: "rascunho", tom: "idle", detalhe: "só roda em teste" };
  if (f.estado === "pausado") return { chave: "pausado", rotulo: "pausado", tom: "idle", linha: f.motivo_pausa || undefined };
  if (ult?.estado === "rodando") return { chave: "rodando", rotulo: "rodando", tom: "run", detalhe: ult.iniciou_em ? `desde ${horaSP(ult.iniciou_em)}` : undefined };
  if (atrasado(f, agora)) return { chave: "atrasado", rotulo: "atrasado", tom: "wait", detalhe: f.proxima_execucao ? `previsto ${quandoSP(f.proxima_execucao, agora)}` : undefined };
  if (!ult) return { chave: "nunca", rotulo: "ainda não rodou", tom: "idle" };
  const tom = tomExec(ult.estado);
  if (tom === "erro")
    return {
      chave: "falhou",
      rotulo: ult.estado === "falhou_definitiva" ? "falhou" : ROTULO_EXEC[ult.estado],
      tom: "err",
      detalhe: f.falhas_seguidas > 0 ? `${f.falhas_seguidas} seguidas` : undefined,
      linha: ult.motivo || undefined,
    };
  const quando = quandoSP(ult.terminou_em ?? ult.iniciou_em, agora) || undefined;
  if (ult.estado === "entregue" && ult.alertas) return { chave: "alerta", rotulo: "entregue com alerta", tom: "wait", detalhe: quando, linha: ult.alertas };
  if (ult.estado === "entregue") return { chave: "entregue", rotulo: "entregue", tom: "run", detalhe: quando };
  if (ult.estado === "sem_novidade") return { chave: "sem_novidade", rotulo: "sem novidade", tom: "idle", detalhe: quando };
  return { chave: "aviso", rotulo: ROTULO_EXEC[ult.estado], tom: tom === "aviso" ? "wait" : "idle", detalhe: quando, linha: ult.motivo || undefined };
}

/** "Precisam de mim": atrasado, falhou, entregue com alerta e pausa automática (a pausa que o dono pediu não conta). */
export function precisaDeMim(f: Funcionario, ult: FuncionarioExecucao | null | undefined, agora: Date = new Date()): boolean {
  const e = estadoVivo(f, ult, agora);
  return e.chave === "atrasado" || e.chave === "falhou" || e.chave === "alerta" || (e.chave === "pausado" && !!f.motivo_pausa);
}

const NOS_FILTROS: Record<FiltroAgente, (f: Funcionario, ult: FuncionarioExecucao | null | undefined, agora: Date) => boolean> = {
  todos: () => true,
  precisam: precisaDeMim,
  rodando: (f, ult, agora) => estadoVivo(f, ult, agora).chave === "rodando",
  pausados: (f) => f.estado === "pausado",
  rascunhos: (f) => f.estado === "rascunho",
  falharam: (f, ult, agora) => estadoVivo(f, ult, agora).chave === "falhou",
};

export function aplicarFiltro(lista: Funcionario[], ultimas: UltimasExecucoes, filtro: FiltroAgente, agora: Date = new Date()): Funcionario[] {
  return lista.filter((f) => f.estado !== "aposentado" && NOS_FILTROS[filtro](f, ultimas[f.id], agora));
}

export type ContagemFiltros = Record<FiltroAgente, number>;

export function contarFiltros(lista: Funcionario[], ultimas: UltimasExecucoes, agora: Date = new Date()): ContagemFiltros {
  const vivos = lista.filter((f) => f.estado !== "aposentado");
  const n = (fl: FiltroAgente) => vivos.filter((f) => NOS_FILTROS[fl](f, ultimas[f.id], agora)).length;
  return {
    todos: n("todos"),
    precisam: n("precisam"),
    rodando: n("rodando"),
    pausados: n("pausados"),
    rascunhos: n("rascunhos"),
    falharam: n("falharam"),
  };
}
