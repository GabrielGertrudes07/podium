DROP TABLE IF EXISTS funcionario_caderno;
DROP TABLE IF EXISTS funcionario_estado;
DROP TABLE IF EXISTS funcionario_execucao;
DROP TABLE IF EXISTS funcionario;
DELETE FROM meta WHERE key IN ('funcionario:teto_global_mes_usd', 'funcionario:pausa_global');
