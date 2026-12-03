-- 9960 (plano 139): passos de uma execução (trace). Uma linha por chamada de ferramenta do `claude -p`, em ordem.
-- `resumo` é curto e já mascarado (nunca o conteúdo bruto da ferramenta); `custo_usd` é estimativa por tokens do turno, rateada
-- para nunca somar mais que funcionario_execucao.custo_usd. Tipo 'aviso' registra o motivo de um fallback de parse (não é ferramenta).
CREATE TABLE funcionario_execucao_passo (
  execucao_id TEXT NOT NULL REFERENCES funcionario_execucao(id) ON DELETE CASCADE,
  ordem       INTEGER NOT NULL CHECK (ordem >= 1),
  tipo        TEXT NOT NULL CHECK (tipo IN ('ferramenta','aviso')),
  nome        TEXT NOT NULL,
  resumo      TEXT NOT NULL DEFAULT '',
  iniciou_em  TEXT NOT NULL,
  duracao_ms  INTEGER NOT NULL DEFAULT 0 CHECK (duracao_ms >= 0),
  custo_usd   REAL NOT NULL DEFAULT 0 CHECK (custo_usd >= 0),
  erro        TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (execucao_id, ordem)
);
