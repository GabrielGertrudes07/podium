-- 0700 down: remove só o que o plano 07 criou (índice, cache e vínculo, todos recriáveis).
-- Nenhuma conversa nem sessão é apagada; o resumo (summary) e o primeiro pedido saem junto com as colunas.
DROP TRIGGER IF EXISTS session_search_ai;
DROP TRIGGER IF EXISTS session_search_au;
DROP TRIGGER IF EXISTS session_search_ad;
DROP TABLE IF EXISTS session_search;
DROP TABLE IF EXISTS renew_preview;
DROP INDEX IF EXISTS idx_session_renewed;
ALTER TABLE session DROP COLUMN renewed_from;
ALTER TABLE session DROP COLUMN summary;
ALTER TABLE session DROP COLUMN first_prompt;
