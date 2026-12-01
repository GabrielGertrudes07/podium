-- 7300 (segredos no Podium): a fila ganha o tipo 'credencial' (o agente pede uma senha ou chave; o dono digita no cartão e o daemon grava
-- direto em ~/.config/credenciais/<servico>.env). O item guarda só serviço, nomes das variáveis e motivo, NUNCA o valor. Recria o CHECK como a 7120.
CREATE TABLE queue_item_novo (
  id            TEXT PRIMARY KEY,
  session_id    TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  kind          TEXT NOT NULL CHECK (kind IN ('aprovacao','pergunta','pedido_orquestradora','virar_orquestradora','plano','automacao','credencial')),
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
