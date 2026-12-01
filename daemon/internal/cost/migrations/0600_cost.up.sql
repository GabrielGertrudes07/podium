-- Plano 06: custo. Só o daemon escreve. Faixa 0600-0699.
CREATE TABLE cost_message (
  id             TEXT PRIMARY KEY,               -- uuid da mensagem (Claude) ou response_id (Codex)
  agent          TEXT NOT NULL,                  -- claude | codex
  session_ref    TEXT NOT NULL,                  -- id da sessão dentro da transcrição
  ts             TEXT NOT NULL,                  -- UTC, AAAA-MM-DDTHH:MM:SS.mmmZ (ordena como texto)
  cwd            TEXT,
  model          TEXT NOT NULL,
  tokens_in      INTEGER NOT NULL,               -- entrada sem cache
  tokens_out     INTEGER NOT NULL,
  cache_read     INTEGER NOT NULL,
  cache_write_5m INTEGER NOT NULL,
  cache_write_1h INTEGER NOT NULL,
  cost_usd       REAL NOT NULL,
  priced         INTEGER NOT NULL,               -- 0 = modelo sem preço na tabela (custo 0)
  sidechain      INTEGER NOT NULL DEFAULT 0,     -- 1 = subagente
  origin         TEXT NOT NULL DEFAULT 'transcript' -- transcript | monitor (importado; sem divisão de cache 5m/1h)
);
CREATE INDEX ix_cost_message_ts ON cost_message(ts);
CREATE INDEX ix_cost_message_session ON cost_message(session_ref, ts);

CREATE TABLE cost_file (
  path        TEXT PRIMARY KEY,
  agent       TEXT NOT NULL,
  offset      INTEGER NOT NULL,
  session_ref TEXT,                              -- estado do Codex entre leituras
  model       TEXT,
  cwd         TEXT,
  updated_at  TEXT NOT NULL,
  head        TEXT                               -- SHA-256 dos primeiros bytes já lidos (detecta arquivo reescrito)
);

CREATE TABLE cost_skip (                         -- linhas corrompidas puladas (sem conteúdo do prompt)
  path   TEXT NOT NULL,
  offset INTEGER NOT NULL,
  reason TEXT NOT NULL,
  at     TEXT NOT NULL,
  PRIMARY KEY (path, offset)
);

CREATE TABLE cost_link (                         -- sessão da transcrição -> sessão do Podium, conta e árvore
  session_ref TEXT PRIMARY KEY,
  session_id  TEXT,                              -- id da sessão do Podium (NULL = sessão anterior ao Podium)
  parent_id   TEXT,                              -- id Podium da orquestradora
  account     TEXT,
  title       TEXT
);
CREATE INDEX ix_cost_link_session ON cost_link(session_id);
CREATE INDEX ix_cost_link_parent ON cost_link(parent_id);

CREATE TABLE cost_title (                        -- tarefa = título que a sessão tinha, com a hora
  session_ref TEXT NOT NULL,
  title       TEXT NOT NULL,
  seen_at     TEXT NOT NULL,
  PRIMARY KEY (session_ref, seen_at)
);

CREATE TABLE cost_quota (                        -- cache da cota por conta
  account         TEXT PRIMARY KEY,
  five_hour_pct   REAL,
  seven_day_pct   REAL,
  five_hour_reset TEXT,
  seven_day_reset TEXT,
  fetched_at      TEXT,                          -- última leitura boa
  attempted_at    TEXT,
  status          TEXT NOT NULL,                 -- ok | degradada
  error           TEXT,
  failures        INTEGER NOT NULL DEFAULT 0,
  retry_until     TEXT
);

CREATE TABLE cost_quota_snapshot (               -- histórico importado do monitor
  account         TEXT NOT NULL,
  taken_at        TEXT NOT NULL,
  five_hour_pct   INTEGER,
  seven_day_pct   INTEGER,
  five_hour_reset TEXT,
  seven_day_reset TEXT,
  valid           INTEGER NOT NULL,
  PRIMARY KEY (account, taken_at)
);

CREATE TABLE cost_meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);

-- uuid de cada linha do monitor -> id da linha importada (o monitor grava várias linhas por resposta; aqui vira uma).
-- Serve para o coletor trocar a linha importada pela da transcrição, e para o import não recriá-la depois.
CREATE TABLE cost_alias (
  uuid TEXT PRIMARY KEY,
  id   TEXT NOT NULL
);
