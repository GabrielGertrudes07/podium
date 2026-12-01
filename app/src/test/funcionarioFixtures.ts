import type { Funcionario, FuncionarioExecucao } from "@contrato/types";

export function funcionario(extra: Partial<Funcionario> = {}): Funcionario {
  return {
    id: "f1", nome: "Cobrador", papel: "Cobra boletos", tipo: "script", comando_coleta: "./coleta.sh", pasta: "/tmp/x", agenda_cron: "0 8 * * 1-5",
    fuso: "America/Sao_Paulo", politica_perdida: "recuperar_uma", janela_recuperacao_s: 3600, prazo_s: 600, teto_execucao_usd: 1, teto_dia_usd: 2, teto_mes_usd: 10,
    aviso: "sempre", conversa_inatividade_s: 600, estado: "ativo", versao: 1, falhas_seguidas: 0, proxima_execucao: "2999-01-01T11:00:00Z",
    criado_em: "2026-11-01T00:00:00Z", atualizado_em: "2026-11-01T00:00:00Z", ...extra,
  };
}

export function execucao(extra: Partial<FuncionarioExecucao> = {}): FuncionarioExecucao {
  return { id: "e1", funcionario_id: "f1", versao: 1, gatilho: "agenda", iniciou_em: "2026-11-30T11:00:00Z", estado: "entregue", custo_usd: 0.12, tokens_in: 0, tokens_out: 0, aviso_falhou: false, ...extra };
}
