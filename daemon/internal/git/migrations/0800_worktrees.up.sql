-- 0800 (plano 08): worktree criado pelo Podium para a sessão. A sessão abre em `path` (session.folder).
CREATE TABLE session_worktree (
  session_id TEXT PRIMARY KEY REFERENCES session(id) ON DELETE CASCADE,
  repo       TEXT NOT NULL,
  path       TEXT NOT NULL,
  branch     TEXT NOT NULL,
  base_ref   TEXT NOT NULL,
  base_sha   TEXT NOT NULL,
  created_at TEXT NOT NULL,
  removed_at TEXT
);
