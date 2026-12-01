-- 0500 fila "Precisa de você" (plano 05). Tempo em RFC 3339 UTC.
CREATE TABLE queue_item (
  id         TEXT PRIMARY KEY,
  session_id TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  kind       TEXT NOT NULL CHECK (kind IN ('aprovacao','pergunta','pedido_orquestradora')),
  command    TEXT NOT NULL,
  risk       TEXT NOT NULL CHECK (risk IN ('baixo','medio','alto')),
  preview    TEXT NOT NULL DEFAULT '',
  status     TEXT NOT NULL CHECK (status IN ('pendente','aprovado','negado')),
  reason     TEXT NOT NULL DEFAULT '',
  dedupe_key TEXT NOT NULL,
  created_at TEXT NOT NULL,
  expires_at TEXT,
  decided_at TEXT
);
CREATE INDEX idx_queue_status ON queue_item(status, created_at);
CREATE INDEX idx_queue_session ON queue_item(session_id, status);
-- no máximo um pedido PENDENTE igual por sessão: o mesmo pedido repetido não duplica o item
CREATE UNIQUE INDEX idx_queue_pending_dedupe ON queue_item(session_id, dedupe_key) WHERE status = 'pendente';
