// Plano 237: estado "sem conexão com o daemon" visto pelos botões que agem (Aprovar, Enviar, Nova sessão). Contexto para não
// passar a prop por cada componente; sem provedor = conectado (testes e telas isoladas seguem como antes).
import { createContext, useContext } from "react";

export interface Conexao {
  semConexao: boolean;
  /** Hora (HH:MM, America/Sao_Paulo) da última leitura boa; vazio se ainda não houve. */
  ultimaAtualizacao: string;
}

export const MOTIVO_SEM_CONEXAO = "Sem conexão com o Podium: espere voltar para agir.";

export const ConexaoContext = createContext<Conexao>({ semConexao: false, ultimaAtualizacao: "" });

export function useConexao(): Conexao {
  return useContext(ConexaoContext);
}

/** Motivo para o `title` do botão desabilitado; undefined com conexão. */
export function motivoSemConexao(c: Conexao): string | undefined {
  return c.semConexao ? MOTIVO_SEM_CONEXAO : undefined;
}

export function horaCurta(d: Date): string {
  return new Intl.DateTimeFormat("pt-BR", { hour: "2-digit", minute: "2-digit", timeZone: "America/Sao_Paulo" }).format(d);
}
