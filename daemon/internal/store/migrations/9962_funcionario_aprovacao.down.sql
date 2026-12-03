-- 9962 down: some a tabela de pedidos e o estado aguardando_aprovacao. Execução que estava aguardando vira cancelada (o pedido some junto);
-- o resto da tabela é copiado como está.
DROP TABLE funcionario_aprovacao;
UPDATE funcionario_execucao SET estado = 'cancelada', terminou_em = COALESCE(terminou_em, iniciou_em, agendada_para, '1970-01-01T00:00:00Z'),
  motivo = 'aprovação desfeita na reversão da migration 9962' WHERE estado = 'aguardando_aprovacao';
-- os passos (9960) apontam para funcionario_execucao com ON DELETE CASCADE: guardados antes do DROP e devolvidos depois (ver o up)
CREATE TABLE _passo_bak AS SELECT * FROM funcionario_execucao_passo;
CREATE TABLE funcionario_execucao_velho (
  id                   TEXT PRIMARY KEY,
  funcionario_id       TEXT NOT NULL REFERENCES funcionario(id) ON DELETE CASCADE,
  versao               INTEGER NOT NULL,
  chave                TEXT NOT NULL UNIQUE,
  gatilho              TEXT NOT NULL CHECK (gatilho IN ('agenda','manual','teste','recuperacao','evento')),
  agendada_para        TEXT,
  iniciou_em           TEXT,
  terminou_em          TEXT,
  estado               TEXT NOT NULL CHECK (estado IN ('agendada','rodando','entregue','sem_novidade','falhou_temporaria','falhou_definitiva','teto_estourado','prazo_estourado','pulada_sobreposicao','pulada_cota','adiada_reinicio','interrompida_reinicio','perdida','cancelada')),
  classe_falha         TEXT NOT NULL DEFAULT '',
  motivo               TEXT NOT NULL DEFAULT '',
  custo_usd            REAL NOT NULL DEFAULT 0,
  tokens_in            INTEGER NOT NULL DEFAULT 0,
  tokens_out           INTEGER NOT NULL DEFAULT 0,
  conta                TEXT NOT NULL DEFAULT '',
  entrega_path         TEXT NOT NULL DEFAULT '',
  entrega_hash         TEXT NOT NULL DEFAULT '',
  alertas              TEXT NOT NULL DEFAULT '',
  aviso_falhou         INTEGER NOT NULL DEFAULT 0,
  sessao_conversa_id   TEXT,
  agente_sessao_id     TEXT,
  conversa_resumida_em TEXT
);
INSERT INTO funcionario_execucao_velho(id, funcionario_id, versao, chave, gatilho, agendada_para, iniciou_em, terminou_em, estado, classe_falha, motivo,
    custo_usd, tokens_in, tokens_out, conta, entrega_path, entrega_hash, alertas, aviso_falhou, sessao_conversa_id, agente_sessao_id, conversa_resumida_em)
  SELECT id, funcionario_id, versao, chave, gatilho, agendada_para, iniciou_em, terminou_em, estado, classe_falha, motivo,
    custo_usd, tokens_in, tokens_out, conta, entrega_path, entrega_hash, alertas, aviso_falhou, sessao_conversa_id, agente_sessao_id, conversa_resumida_em
  FROM funcionario_execucao;
DROP TABLE funcionario_execucao;
ALTER TABLE funcionario_execucao_velho RENAME TO funcionario_execucao;
CREATE INDEX idx_funcionario_execucao_func ON funcionario_execucao(funcionario_id, agendada_para DESC);
CREATE INDEX idx_funcionario_execucao_estado ON funcionario_execucao(estado);
INSERT INTO funcionario_execucao_passo SELECT * FROM _passo_bak;
DROP TABLE _passo_bak;
