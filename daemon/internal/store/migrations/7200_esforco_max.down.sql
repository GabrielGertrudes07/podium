-- 7200 down: sessões com max voltam para xhigh (o maior nível aceito antes) e o CHECK antigo volta.
UPDATE session SET effort = 'xhigh' WHERE effort = 'max';
PRAGMA writable_schema = ON;
UPDATE sqlite_master
   SET sql = replace(sql, 'CHECK (effort IN (''low'',''medium'',''high'',''xhigh'',''max''))', 'CHECK (effort IN (''low'',''medium'',''high'',''xhigh''))')
 WHERE type = 'table' AND name = 'session';
PRAGMA writable_schema = OFF;
