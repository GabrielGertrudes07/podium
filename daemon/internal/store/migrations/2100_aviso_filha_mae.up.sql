-- 2100 (plano 21): a mãe descobre quando a filha para. Aditiva: duas colunas novas em session e duas tabelas novas.
-- stopped_at: quando a sessão entrou em "parada" (relógio do aviso de parada sem CONCLUIDO). concluded: a filha
-- reportou concluida=true (cancela o aviso; volta a 0 quando a filha volta a trabalhar).
ALTER TABLE session ADD COLUMN stopped_at TEXT NOT NULL DEFAULT '';
ALTER TABLE session ADD COLUMN concluded INTEGER NOT NULL DEFAULT 0;
UPDATE session SET stopped_at = updated_at WHERE status = 'parada' AND ended_at IS NULL;

-- Eventos das filhas para a mãe. key é a chave de idempotência (a mesma transição/parada/relato não duplica).
CREATE TABLE child_event (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  parent_id TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  child_id  TEXT NOT NULL,
  kind      TEXT NOT NULL CHECK (kind IN ('child_state','child_stalled','child_report')),
  key       TEXT NOT NULL,
  at        TEXT NOT NULL,
  data      TEXT NOT NULL DEFAULT '{}',
  UNIQUE (parent_id, key)
);
CREATE INDEX idx_child_event_parent ON child_event(parent_id, id);

-- Cursor do esperar_filhas por orquestradora: último child_event.id já entregue.
CREATE TABLE child_cursor (
  parent_id TEXT PRIMARY KEY REFERENCES session(id) ON DELETE CASCADE,
  last_id   INTEGER NOT NULL DEFAULT 0
);
