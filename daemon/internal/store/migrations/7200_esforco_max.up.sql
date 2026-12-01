-- 7200 (plano 14): o esforço "max" passa a ser válido em session.effort (o claude --effort e o codex aceitam max).
-- O SQLite não altera CHECK, e recriar `session` (DROP TABLE com foreign_keys ligado) apagaria em cascata os eventos
-- e filhas. Por isso o texto do CHECK é trocado em sqlite_master, procedimento documentado do SQLite
-- (https://sqlite.org/lang_altertable.html, "otherwise... writable_schema"): só o texto muda, o formato em disco não.
PRAGMA writable_schema = ON;
UPDATE sqlite_master
   SET sql = replace(sql, 'CHECK (effort IN (''low'',''medium'',''high'',''xhigh''))', 'CHECK (effort IN (''low'',''medium'',''high'',''xhigh'',''max''))')
 WHERE type = 'table' AND name = 'session';
PRAGMA writable_schema = OFF;
