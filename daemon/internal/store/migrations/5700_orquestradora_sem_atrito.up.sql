-- 5700 (plano 57): orquestradora sem atrito.
-- 1) child_event ganha os tipos child_signal (filha morta por sinal externo) e child_permission (filha pediu permissão):
--    o SQLite não altera CHECK, então a tabela é recriada com os dados.
-- 2) session.child_approval: política da orquestradora para aprovar pedidos de permissão das filhas
--    ('' = padrão: aprova baixo e médio, alto vai ao dono; 'so_baixo' = só baixo; 'so_dono' = nunca aprova; só nega ou encaminha).
-- 3) queue_item.decided_by / decision_note: quem decidiu (dono ou orquestradora:<id>) e o motivo escrito.
CREATE TABLE child_event_novo (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  parent_id TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  child_id  TEXT NOT NULL,
  kind      TEXT NOT NULL CHECK (kind IN ('child_state','child_stalled','child_report','child_signal','child_permission')),
  key       TEXT NOT NULL,
  at        TEXT NOT NULL,
  data      TEXT NOT NULL DEFAULT '{}',
  UNIQUE (parent_id, key)
);
INSERT INTO child_event_novo(id, parent_id, child_id, kind, key, at, data) SELECT id, parent_id, child_id, kind, key, at, data FROM child_event;
DROP TABLE child_event;
ALTER TABLE child_event_novo RENAME TO child_event;
CREATE INDEX idx_child_event_parent ON child_event(parent_id, id);

ALTER TABLE session ADD COLUMN child_approval TEXT NOT NULL DEFAULT '';

ALTER TABLE queue_item ADD COLUMN decided_by TEXT NOT NULL DEFAULT '';
ALTER TABLE queue_item ADD COLUMN decision_note TEXT NOT NULL DEFAULT '';
