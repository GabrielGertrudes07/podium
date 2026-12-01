-- 9950 down: tira a marca; a próxima rodada de fechamento pode resumir de novo conversas já resumidas (o caderno não é tocado).
DROP TABLE funcionario_conversa_marca;
ALTER TABLE funcionario_execucao DROP COLUMN conversa_resumida_em;
