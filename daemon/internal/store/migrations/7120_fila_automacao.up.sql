-- 7120 (plano 91.1): a fila ganha o tipo 'automacao' (o daemon pergunta ao dono na 1ª vez de cada ação automática). Depois da 7110 de propósito:
-- recria o CHECK de queue_item e tem de conhecer os tipos das anteriores. O SQLite não altera CHECK: a tabela é recriada com os dados.
CREATE TABLE queue_item_novo (
  id            TEXT PRIMARY KEY,
  session_id    TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  kind          TEXT NOT NULL CHECK (kind IN ('aprovacao','pergunta','pedido_orquestradora','virar_orquestradora','plano','automacao')),
  command       TEXT NOT NULL,
  risk          TEXT NOT NULL CHECK (risk IN ('baixo','medio','alto')),
  preview       TEXT NOT NULL DEFAULT '',
  status        TEXT NOT NULL CHECK (status IN ('pendente','aprovado','negado')),
  reason        TEXT NOT NULL DEFAULT '',
  dedupe_key    TEXT NOT NULL,
  created_at    TEXT NOT NULL,
  expires_at    TEXT,
  decided_at    TEXT,
  decided_by    TEXT NOT NULL DEFAULT '',
  decision_note TEXT NOT NULL DEFAULT ''
);
INSERT INTO queue_item_novo(id, session_id, kind, command, risk, preview, status, reason, dedupe_key, created_at, expires_at, decided_at, decided_by, decision_note) SELECT id, session_id, kind, command, risk, preview, status, reason, dedupe_key, created_at, expires_at, decided_at, decided_by, decision_note FROM queue_item;
DROP TABLE queue_item;
ALTER TABLE queue_item_novo RENAME TO queue_item;
CREATE INDEX idx_queue_status ON queue_item(status, created_at);
CREATE INDEX idx_queue_session ON queue_item(session_id, status);
CREATE UNIQUE INDEX idx_queue_pending_dedupe ON queue_item(session_id, dedupe_key) WHERE status = 'pendente';
