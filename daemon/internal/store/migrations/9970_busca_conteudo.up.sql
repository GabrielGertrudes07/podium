-- 9970 (plano 147): busca no conteúdo das conversas. Faixa 9970-9979. Aditiva e recriável a partir dos jsonl.
-- Índice FTS5 só com o texto do dono e a resposta final do agente (nunca saída de ferramenta); o texto entra já mascarado.
-- O próprio FTS guarda o texto (sem tabela duplicada); as colunas UNINDEXED só viajam com a linha.
CREATE VIRTUAL TABLE conteudo_search USING fts5(
  session_id UNINDEXED, ord UNINDEXED, role UNINDEXED, msg_uuid UNINDEXED, texto,
  tokenize = 'unicode61 remove_diacritics 2'
);

-- Cursor do indexador incremental: até onde do jsonl já foi lido e quantas mensagens já entraram (ord).
CREATE TABLE conteudo_cursor (
  session_id TEXT PRIMARY KEY REFERENCES session(id) ON DELETE CASCADE,
  path       TEXT NOT NULL,
  offset     INTEGER NOT NULL,
  ord        INTEGER NOT NULL,
  updated_at TEXT NOT NULL
);

-- Apagou a sessão: some o índice dela (o cursor sai pelo ON DELETE CASCADE).
CREATE TRIGGER conteudo_search_ad AFTER DELETE ON session BEGIN
  DELETE FROM conteudo_search WHERE session_id = old.id;
END;
