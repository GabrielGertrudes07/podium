-- 3700 down: some os modos de abertura (as sessões voltam a abrir com todos os MCP e skills).
ALTER TABLE session DROP COLUMN chrome;
ALTER TABLE session DROP COLUMN no_skills;
ALTER TABLE session DROP COLUMN lean;
