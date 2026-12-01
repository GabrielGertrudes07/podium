-- 5900 (plano 59B): entidade esforço e o ciclo planejar → aprovar → cortar orçamento → executar. Aditiva.
-- effort: o esforço de uma orquestradora (slug único por orquestradora). state é gravado só pelo daemon.
--   version = versão da proposta vigente; pending_kind = o que o dono decide quando aguardando_aprovacao ('plano' ou 'corte');
--   critico_ok = o dono confirmou, ao aprovar, que planos de risco Crítico podem tocar produção.
-- effort_proposal: cada proposta entregue (planejadora = 'plano', cortadora = 'corte'), em JSON, por versão.
-- effort_approval: cada decisão do dono (quem, quando, qual versão).
-- effort_session: quais sessões pertencem ao esforço, com o papel e (executora) o número do plano; o custo real sai daqui.
CREATE TABLE effort (
    id                TEXT PRIMARY KEY,
    orchestrator_id   TEXT NOT NULL,
    slug              TEXT NOT NULL,
    title             TEXT NOT NULL,
    state             TEXT NOT NULL,
    version           INTEGER NOT NULL DEFAULT 0,
    pending_kind      TEXT NOT NULL DEFAULT '',
    critico_ok        INTEGER NOT NULL DEFAULT 0,
    budget_before_usd REAL NOT NULL DEFAULT 0,
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL,
    UNIQUE (orchestrator_id, slug)
);
CREATE TABLE effort_proposal (
    effort_id  TEXT NOT NULL,
    version    INTEGER NOT NULL,
    kind       TEXT NOT NULL,
    body       TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (effort_id, version)
);
CREATE TABLE effort_approval (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    effort_id  TEXT NOT NULL,
    version    INTEGER NOT NULL,
    decision   TEXT NOT NULL,
    decided_by TEXT NOT NULL,
    note       TEXT NOT NULL DEFAULT '',
    at         TEXT NOT NULL
);
CREATE INDEX effort_approval_effort ON effort_approval(effort_id);
CREATE TABLE effort_session (
    session_id TEXT PRIMARY KEY,
    effort_id  TEXT NOT NULL,
    papel      TEXT NOT NULL,
    plan_n     INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);
CREATE INDEX effort_session_effort ON effort_session(effort_id);

-- child_event ganha o tipo child_effort (o esforço mudou de estado: plano entregue, aprovado, ajustado, recusado…). O SQLite não
-- altera CHECK, então a tabela é recriada com os dados (mesmo padrão da 5700).
CREATE TABLE child_event_novo (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  parent_id TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  child_id  TEXT NOT NULL,
  kind      TEXT NOT NULL CHECK (kind IN ('child_state','child_stalled','child_report','child_signal','child_permission','child_effort')),
  key       TEXT NOT NULL,
  at        TEXT NOT NULL,
  data      TEXT NOT NULL DEFAULT '{}',
  UNIQUE (parent_id, key)
);
INSERT INTO child_event_novo(id, parent_id, child_id, kind, key, at, data) SELECT id, parent_id, child_id, kind, key, at, data FROM child_event;
DROP TABLE child_event;
ALTER TABLE child_event_novo RENAME TO child_event;
CREATE INDEX idx_child_event_parent ON child_event(parent_id, id);
