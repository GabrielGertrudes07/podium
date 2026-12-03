-- 9962 (plano 142): aprovação humana dos agentes (funcionários).
-- 1) funcionario_execucao ganha o estado 'aguardando_aprovacao'. O SQLite não altera CHECK, então a tabela é recriada com os dados
--    ATENÇÃO (integração lote 8b): a 9960 (plano 139) criou funcionario_execucao_passo com FK ON DELETE CASCADE para funcionario_execucao, e o
--    DROP TABLE com foreign_keys=ON apaga em cascata os passos. Por isso os passos são copiados para uma tabela de apoio antes do DROP e
--    devolvidos depois do RENAME (a transação da migration não deixa desligar foreign_keys).
--    A ordem das colunas e os índices são os de hoje: 4800 + conversa_resumida_em (9950).
-- 2) funcionario_aprovacao: pedidos do dono. tipo estimativa_teto (a execução fica aguardando; execucao_id preenchido) ou
--    retomar_pausa (o agente foi pausado por teto; execucao_id vazio). Só um pedido pendente por (funcionario, tipo).
CREATE TABLE _passo_bak AS SELECT * FROM funcionario_execucao_passo;
CREATE TABLE funcionario_execucao_novo (
  id                   TEXT PRIMARY KEY,
  funcionario_id       TEXT NOT NULL REFERENCES funcionario(id) ON DELETE CASCADE,
  versao               INTEGER NOT NULL,
  chave                TEXT NOT NULL UNIQUE,
  gatilho              TEXT NOT NULL CHECK (gatilho IN ('agenda','manual','teste','recuperacao','evento')),
  agendada_para        TEXT,
  iniciou_em           TEXT,
  terminou_em          TEXT,
  estado               TEXT NOT NULL CHECK (estado IN ('agendada','rodando','entregue','sem_novidade','falhou_temporaria','falhou_definitiva','teto_estourado','prazo_estourado','pulada_sobreposicao','pulada_cota','adiada_reinicio','interrompida_reinicio','perdida','cancelada','aguardando_aprovacao')),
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
INSERT INTO funcionario_execucao_novo(id, funcionario_id, versao, chave, gatilho, agendada_para, iniciou_em, terminou_em, estado, classe_falha, motivo,
    custo_usd, tokens_in, tokens_out, conta, entrega_path, entrega_hash, alertas, aviso_falhou, sessao_conversa_id, agente_sessao_id, conversa_resumida_em)
  SELECT id, funcionario_id, versao, chave, gatilho, agendada_para, iniciou_em, terminou_em, estado, classe_falha, motivo,
    custo_usd, tokens_in, tokens_out, conta, entrega_path, entrega_hash, alertas, aviso_falhou, sessao_conversa_id, agente_sessao_id, conversa_resumida_em
  FROM funcionario_execucao;
DROP TABLE funcionario_execucao;
ALTER TABLE funcionario_execucao_novo RENAME TO funcionario_execucao;
CREATE INDEX idx_funcionario_execucao_func ON funcionario_execucao(funcionario_id, agendada_para DESC);
CREATE INDEX idx_funcionario_execucao_estado ON funcionario_execucao(estado);
INSERT INTO funcionario_execucao_passo SELECT * FROM _passo_bak;
DROP TABLE _passo_bak;

CREATE TABLE funcionario_aprovacao (
  id             TEXT PRIMARY KEY,
  tipo           TEXT NOT NULL CHECK (tipo IN ('estimativa_teto','retomar_pausa')),
  funcionario_id TEXT NOT NULL REFERENCES funcionario(id) ON DELETE CASCADE,
  execucao_id    TEXT REFERENCES funcionario_execucao(id) ON DELETE CASCADE,
  motivo         TEXT NOT NULL DEFAULT '',
  estado         TEXT NOT NULL DEFAULT 'pendente' CHECK (estado IN ('pendente','aprovado','recusado','expirado')),
  estimativa_usd REAL NOT NULL DEFAULT 0,
  teto_usd       REAL NOT NULL DEFAULT 0,
  criado_em      TEXT NOT NULL,
  expira_em      TEXT NOT NULL,
  decidido_em    TEXT
);
CREATE UNIQUE INDEX idx_funcionario_aprovacao_pendente ON funcionario_aprovacao(funcionario_id, tipo) WHERE estado = 'pendente';
CREATE INDEX idx_funcionario_aprovacao_estado ON funcionario_aprovacao(estado, expira_em);
