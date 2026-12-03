// Plano 181: deploy como ação. Tipos que espelham o JSON de daemon/internal/deploy (fora do pacote api, então não entram em docs/types.ts).
import type { GitState } from "@contrato/types";

export type DeployEstado = "rodando" | "ok" | "falhou" | "timeout" | "desconhecido";
export type DeploySaude = "ok" | "falhou" | "nao_configurada" | "";

export interface DeployExecucao {
  id: string;
  sessao: string;
  alvo: string;
  origem: "botao" | "automatico";
  commit?: string;
  estado: DeployEstado;
  codigo?: number;
  saida?: string; // fim da saída, já sem segredo
  saude?: DeploySaude;
  mensagem?: string;
  inicio: string;
  fim?: string;
}

export interface DeployNoAr {
  commit: string;
  em: string;
  saude: DeploySaude;
  sessao: string;
}

export interface DeployAutorizacao {
  alvo: string;
  automatico: boolean;
  desde: string;
}

export interface DeployTrava {
  sessao: string;
  run: string;
  propria: boolean;
}

export interface DeployVisao {
  configurado: boolean;
  erro?: string;
  alvo?: string;
  saude_config?: string;
  autorizacao?: DeployAutorizacao;
  trava?: DeployTrava;
  no_ar?: DeployNoAr;
  ultima?: DeployExecucao;
}

/** O botão só existe com PR mergeado e checks ok (ou sem checks, com aviso), sessão viva e sem trava do alvo. Espelha PR() do daemon; o automático exige checks ok. */
export function mergeVerde(git: GitState | null | undefined): boolean {
  const pr = git?.pr;
  return !!pr && pr.state === "mergeado" && (pr.checks.state === "ok" || pr.checks.state === "nenhum");
}

export function haQuanto(iso: string, agora: number): string {
  const s = Math.max(0, Math.round((agora - Date.parse(iso)) / 1000));
  if (s < 60) return "agora há pouco";
  const m = Math.round(s / 60);
  if (m < 60) return `há ${m} min`;
  const h = Math.round(m / 60);
  if (h < 48) return `há ${h} h`;
  return `há ${Math.round(h / 24)} dias`;
}
