-- 0700 (plano 07): Renovar, Histórico e busca global. Faixa 0700-0799.
-- Aditiva: três colunas em session, o cache do preview do Renovar e o índice FTS5 (recriável).
ALTER TABLE session ADD COLUMN renewed_from TEXT; -- sem REFERENCES: o SQLite não deixa DROP COLUMN em coluna com chave estrangeira (o down remove)
ALTER TABLE session ADD COLUMN summary TEXT;
ALTER TABLE session ADD COLUMN first_prompt TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_session_renewed ON session(renewed_from);

-- Preview do Renovar por sessão: repetir com a mesma conversa não gasta agente de novo.
CREATE TABLE renew_preview (
  session_id TEXT PRIMARY KEY REFERENCES session(id) ON DELETE CASCADE,
  input_hash TEXT NOT NULL,
  summary    TEXT NOT NULL,
  source     TEXT NOT NULL CHECK (source IN ('agent','mechanical')),
  cost_usd   REAL NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL
);

-- Busca global: título, resumo, pasta e primeiro pedido. Nunca o conteúdo completo da conversa.
CREATE VIRTUAL TABLE session_search USING fts5(
  session_id UNINDEXED, title, summary, folder, first_prompt,
  tokenize = 'unicode61 remove_diacritics 2'
);
INSERT INTO session_search(session_id, title, summary, folder, first_prompt)
  SELECT id, title, COALESCE(summary, ''), folder, first_prompt FROM session;

CREATE TRIGGER session_search_ai AFTER INSERT ON session BEGIN
  INSERT INTO session_search(session_id, title, summary, folder, first_prompt)
  VALUES (new.id, new.title, COALESCE(new.summary, ''), new.folder, new.first_prompt);
END;
CREATE TRIGGER session_search_au AFTER UPDATE OF title, summary, folder, first_prompt ON session BEGIN
  DELETE FROM session_search WHERE session_id = old.id;
  INSERT INTO session_search(session_id, title, summary, folder, first_prompt)
  VALUES (new.id, new.title, COALESCE(new.summary, ''), new.folder, new.first_prompt);
END;
CREATE TRIGGER session_search_ad AFTER DELETE ON session BEGIN
  DELETE FROM session_search WHERE session_id = old.id;
END;
