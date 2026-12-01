-- 1800 down: remove só a coluna do motivo (dado derivado; nada além dele se perde).
ALTER TABLE session DROP COLUMN stopped_reason;
