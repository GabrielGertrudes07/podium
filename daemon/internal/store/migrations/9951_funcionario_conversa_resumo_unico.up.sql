-- 9951 (plano 69f): o resumo de cada conversa entra no caderno uma vez só. resumido_em fica na marca da SESSÃO (não da execução, que é
-- zerada ao reabrir): quem grava o resumo reivindica a marca na mesma transação do caderno e, se ela já está preenchida, não grava.
ALTER TABLE funcionario_conversa_marca ADD COLUMN resumido_em TEXT;
UPDATE funcionario_conversa_marca SET resumido_em = (SELECT x.conversa_resumida_em FROM funcionario_execucao x WHERE x.id = funcionario_conversa_marca.execucao_id AND x.sessao_conversa_id = funcionario_conversa_marca.sessao_id AND x.conversa_resumida_em IS NOT NULL);
