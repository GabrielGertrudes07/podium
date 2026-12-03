-- 9980 down (plano 210): apaga só as duas tabelas novas e a marca de versão. A meta não é tocada: ela está intacta e atualizada
-- pela gravação dupla do daemon, então nada se perde.
DROP INDEX IF EXISTS ajuste_evento_em;
DROP TABLE IF EXISTS ajuste_evento;
DROP TABLE IF EXISTS ajuste;
DELETE FROM meta WHERE key = 'ajuste_versao';
