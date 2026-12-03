-- 9970 down: remove só o índice de conteúdo e o cursor (ambos recriáveis dos jsonl). Nenhuma sessão nem conversa é apagada.
DROP TRIGGER IF EXISTS conteudo_search_ad;
DROP TABLE IF EXISTS conteudo_cursor;
DROP TABLE IF EXISTS conteudo_search;
