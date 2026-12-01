-- 0001 núcleo: sessões, eventos de sessão e meta. Tempo em RFC 3339 UTC.
CREATE TABLE session (
  id               TEXT PRIMARY KEY,
  title            TEXT NOT NULL,
  subtitle         TEXT NOT NULL DEFAULT '',
  area             TEXT NOT NULL CHECK (area IN ('pessoal','trabalho')),
  agent            TEXT NOT NULL CHECK (agent IN ('claude','codex')),
  model            TEXT NOT NULL,
  effort           TEXT NOT NULL CHECK (effort IN ('low','medium','high','xhigh')),
  account          TEXT NOT NULL,
  folder           TEXT NOT NULL,
  status           TEXT NOT NULL CHECK (status IN ('ativa','precisa_voce','parada','encerrada')),
  orchestrator     INTEGER NOT NULL DEFAULT 0,
  parent_id        TEXT REFERENCES session(id),
  agent_session_id TEXT,
  context_tokens   INTEGER NOT NULL DEFAULT 0,
  cost_usd         REAL NOT NULL DEFAULT 0,
  created_at       TEXT NOT NULL,
  updated_at       TEXT NOT NULL,
  ended_at         TEXT,
  end_reason       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_session_ended ON session(ended_at);
CREATE INDEX idx_session_parent ON session(parent_id);

CREATE TABLE session_event (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  at         TEXT NOT NULL,
  type       TEXT NOT NULL,
  data       TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_session_event_session ON session_event(session_id, id);

CREATE TABLE meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
