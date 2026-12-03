import { ApiError } from "@/lib/api";
import type { Funcionario, FuncionarioExecEstado, FuncionarioEstado } from "@contrato/types";

const FUSO = "America/Sao_Paulo";

function partes(iso: string): { dia: string; hm: string } | null {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return null;
  const f = (o: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat("pt-BR", { timeZone: FUSO, ...o }).format(d);
  return { dia: f({ day: "2-digit", month: "2-digit" }), hm: f({ hour: "2-digit", minute: "2-digit", hour12: false }) };
}

/** "08:00" em São Paulo (o banco guarda UTC). */
export function horaSP(iso: string | undefined): string {
  return (iso && partes(iso)?.hm) || "";
}

/** "hoje 08:00" / "02/12 08:00", sempre em São Paulo. */
export function quandoSP(iso: string | undefined, agora: Date = new Date()): string {
  if (!iso) return "";
  const p = partes(iso);
  if (!p) return "";
  const hoje = partes(agora.toISOString())!.dia;
  return p.dia === hoje ? `hoje ${p.hm}` : `${p.dia} ${p.hm}`;
}

export const ROTULO_ESTADO_FUNC: Record<FuncionarioEstado, string> = { rascunho: "rascunho", ativo: "ativo", pausado: "pausado", aposentado: "aposentado" };

export const ROTULO_EXEC: Record<FuncionarioExecEstado, string> = {
  agendada: "agendada",
  rodando: "rodando",
  entregue: "entregue",
  sem_novidade: "sem novidade",
  falhou_temporaria: "falha temporária",
  falhou_definitiva: "falhou",
  teto_estourado: "teto estourado",
  prazo_estourado: "prazo estourado",
  pulada_sobreposicao: "pulada (já rodando)",
  pulada_cota: "pulada (sem cota)",
  adiada_reinicio: "adiada (reinício)",
  interrompida_reinicio: "interrompida (reinício)",
  perdida: "perdida",
  cancelada: "cancelada",
  aguardando_aprovacao: "aguardando aprovação",
};

export type TomExec = "ok" | "neutro" | "aviso" | "erro";
export function tomExec(e: FuncionarioExecEstado): TomExec {
  if (e === "entregue") return "ok";
  if (e === "falhou_definitiva" || e === "falhou_temporaria" || e === "teto_estourado" || e === "prazo_estourado") return "erro";
  if (e === "rodando" || e === "agendada" || e === "sem_novidade") return "neutro";
  return "aviso";
}

/** Ativo com próxima execução já no passado: o agendador ainda não pegou (ou está parado). */
export function atrasado(f: Funcionario, agora: Date = new Date()): boolean {
  return f.estado === "ativo" && !!f.proxima_execucao && new Date(f.proxima_execucao).getTime() < agora.getTime() - 60_000;
}

/** Mensagem de erro de executar: 409 mostra desde quando está rodando (hora de São Paulo). */
export function erroDeExecutar(e: unknown): string {
  if (e instanceof ApiError && e.code === "rodando") return e.desde ? `Já está rodando desde ${horaSP(e.desde)}.` : "Já está rodando.";
  return (e as Error)?.message || "Não consegui executar agora.";
}

