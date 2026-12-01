-- 0002: chaves de idempotência do POST /v1/sessions (mesma chave + mesmo corpo = mesma sessão).
CREATE TABLE idempotency (
  key        TEXT PRIMARY KEY,
  body_hash  TEXT NOT NULL,
  session_id TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  created_at TEXT NOT NULL
);
