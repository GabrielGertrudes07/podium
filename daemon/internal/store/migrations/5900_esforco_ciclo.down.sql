-- 5900 down: some o esforço e o ciclo (as sessões não são tocadas) e os avisos child_effort (são só avisos já entregues à mãe).
DROP TABLE effort_session;
DROP TABLE effort_approval;
DROP TABLE effort_proposal;
DROP TABLE effort;
CREATE TABLE child_event_antigo (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  parent_id TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  child_id  TEXT NOT NULL,
  kind      TEXT NOT NULL CHECK (kind IN ('child_state','child_stalled','child_report','child_signal','child_permission')),
  key       TEXT NOT NULL,
  at        TEXT NOT NULL,
  data      TEXT NOT NULL DEFAULT '{}',
  UNIQUE (parent_id, key)
);
INSERT INTO child_event_antigo(id, parent_id, child_id, kind, key, at, data) SELECT id, parent_id, child_id, kind, key, at, data FROM child_event WHERE kind <> 'child_effort';
DROP TABLE child_event;
ALTER TABLE child_event_antigo RENAME TO child_event;
CREATE INDEX idx_child_event_parent ON child_event(parent_id, id);
