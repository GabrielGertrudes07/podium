import type { Session } from "@contrato/types";

/** Prefixo do título das sessões de login do plano 64 (antes do login pelo daemon, plano 72). */
export const PREFIXO_LOGIN = "Login — ";

/**
 * Sessão de login antiga: viva, solta e com o título do login. Desde o plano 72 o login é feito pelo daemon (`/v1/accounts/{id}/login`) e
 * nenhuma sessão nova é aberta; isto só reconhece as que ainda estejam vivas de antes, para encerrá-las quando o login terminar.
 */
export function ehSessaoDeLogin(s: Session): boolean {
  return s.title.startsWith(PREFIXO_LOGIN) && s.parent_id === null && s.status !== "encerrada";
}
