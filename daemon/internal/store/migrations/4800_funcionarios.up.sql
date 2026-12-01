-- Plano 63: funcionários (núcleo). Só o daemon escreve. Tipos analista/leitor existem no esquema, mas são recusados pelo Service até os planos 70/72.
CREATE TABLE funcionario (
  id                     TEXT PRIMARY KEY,
  nome                   TEXT NOT NULL UNIQUE,
  papel                  TEXT NOT NULL DEFAULT '',
  instrucoes             TEXT NOT NULL DEFAULT '' CHECK (length(CAST(instrucoes AS BLOB)) <= 8192),
  tipo                   TEXT NOT NULL CHECK (tipo IN ('script','analista','leitor')),
  comando_coleta         TEXT NOT NULL DEFAULT '',
  modelo                 TEXT NOT NULL DEFAULT '',
  esforco                TEXT NOT NULL DEFAULT '',
  conta                  TEXT NOT NULL DEFAULT '',
  pasta                  TEXT NOT NULL DEFAULT '',
  perfil_leitura         TEXT CHECK (perfil_leitura IS NULL OR perfil_leitura IN ('web','local')),
  pastas_leitura         TEXT NOT NULL DEFAULT '[]',
  agenda_cron            TEXT,
  fuso                   TEXT NOT NULL DEFAULT 'America/Sao_Paulo',
  politica_perdida       TEXT NOT NULL DEFAULT 'recuperar_uma' CHECK (politica_perdida IN ('recuperar_uma','pular')),
  janela_recuperacao_s   INTEGER NOT NULL DEFAULT 0,
  prazo_s                INTEGER NOT NULL DEFAULT 300,
  teto_execucao_usd      REAL NOT NULL DEFAULT 0,
  teto_dia_usd           REAL NOT NULL DEFAULT 0,
  teto_mes_usd           REAL NOT NULL DEFAULT 0,
  aviso                  TEXT NOT NULL DEFAULT 'so_alerta' CHECK (aviso IN ('sempre','so_alerta','nunca')),
  conversa_inatividade_s INTEGER NOT NULL DEFAULT 10800,
  estado                 TEXT NOT NULL DEFAULT 'rascunho' CHECK (estado IN ('rascunho','ativo','pausado','aposentado')),
  motivo_pausa           TEXT NOT NULL DEFAULT '',
  versao                 INTEGER NOT NULL DEFAULT 1,
  falhas_seguidas        INTEGER NOT NULL DEFAULT 0,
  proxima_execucao       TEXT,
  criado_em              TEXT NOT NULL,
  atualizado_em          TEXT NOT NULL,
  CHECK (tipo = 'script' OR teto_execucao_usd > 0)
);

CREATE TABLE funcionario_execucao (
  id                 TEXT PRIMARY KEY,
  funcionario_id     TEXT NOT NULL REFERENCES funcionario(id) ON DELETE CASCADE,
  versao             INTEGER NOT NULL,
  chave              TEXT NOT NULL UNIQUE,
  gatilho            TEXT NOT NULL CHECK (gatilho IN ('agenda','manual','teste','recuperacao','evento')),
  agendada_para      TEXT,
  iniciou_em         TEXT,
  terminou_em        TEXT,
  estado             TEXT NOT NULL CHECK (estado IN ('agendada','rodando','entregue','sem_novidade','falhou_temporaria','falhou_definitiva','teto_estourado','prazo_estourado','pulada_sobreposicao','pulada_cota','adiada_reinicio','interrompida_reinicio','perdida','cancelada')),
  classe_falha       TEXT NOT NULL DEFAULT '',
  motivo             TEXT NOT NULL DEFAULT '',
  custo_usd          REAL NOT NULL DEFAULT 0,
  tokens_in          INTEGER NOT NULL DEFAULT 0,
  tokens_out         INTEGER NOT NULL DEFAULT 0,
  conta              TEXT NOT NULL DEFAULT '',
  entrega_path       TEXT NOT NULL DEFAULT '',
  entrega_hash       TEXT NOT NULL DEFAULT '',
  alertas            TEXT NOT NULL DEFAULT '',
  aviso_falhou       INTEGER NOT NULL DEFAULT 0,
  sessao_conversa_id TEXT,
  agente_sessao_id   TEXT
);
CREATE INDEX idx_funcionario_execucao_func ON funcionario_execucao(funcionario_id, agendada_para DESC);
CREATE INDEX idx_funcionario_execucao_estado ON funcionario_execucao(estado);

CREATE TABLE funcionario_estado (
  funcionario_id TEXT PRIMARY KEY REFERENCES funcionario(id) ON DELETE CASCADE,
  cursor         TEXT NOT NULL DEFAULT '' CHECK (length(CAST(cursor AS BLOB)) <= 4096),
  notas          TEXT NOT NULL DEFAULT '' CHECK (length(CAST(notas AS BLOB)) <= 2048),
  atualizado_em  TEXT NOT NULL
);

CREATE TABLE funcionario_caderno (
  id             TEXT PRIMARY KEY,
  funcionario_id TEXT NOT NULL REFERENCES funcionario(id) ON DELETE CASCADE,
  criado_em      TEXT NOT NULL,
  origem         TEXT NOT NULL CHECK (origem IN ('execucao','conversa','dono')),
  execucao_id    TEXT,
  texto          TEXT NOT NULL CHECK (length(CAST(texto AS BLOB)) <= 2048)
);
CREATE INDEX idx_funcionario_caderno_func ON funcionario_caderno(funcionario_id, criado_em);

INSERT OR IGNORE INTO meta(key, value) VALUES ('funcionario:teto_global_mes_usd', '15');
