-- 5700 down: volta aos três tipos antigos (os avisos child_signal e child_permission somem: são só avisos já lidos ou
-- derivados do banco) e tira a política de aprovação (as orquestradoras voltam ao comportamento sem aprovar filhas).
CREATE TABLE child_event_antigo (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  parent_id TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  child_id  TEXT NOT NULL,
  kind      TEXT NOT NULL CHECK (kind IN ('child_state','child_stalled','child_report')),
  key       TEXT NOT NULL,
  at        TEXT NOT NULL,
  data      TEXT NOT NULL DEFAULT '{}',
  UNIQUE (parent_id, key)
);
INSERT INTO child_event_antigo(id, parent_id, child_id, kind, key, at, data) SELECT id, parent_id, child_id, kind, key, at, data FROM child_event WHERE kind IN ('child_state','child_stalled','child_report');
DROP TABLE child_event;
ALTER TABLE child_event_antigo RENAME TO child_event;
CREATE INDEX idx_child_event_parent ON child_event(parent_id, id);

ALTER TABLE session DROP COLUMN child_approval;
ALTER TABLE queue_item DROP COLUMN decision_note;
ALTER TABLE queue_item DROP COLUMN decided_by;
