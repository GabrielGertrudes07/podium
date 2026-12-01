-- 2100 down: some o que o plano 21 criou (eventos e cursores são derivados; o status das sessões não muda).
DROP TABLE child_cursor;
DROP TABLE child_event;
ALTER TABLE session DROP COLUMN concluded;
ALTER TABLE session DROP COLUMN stopped_at;
