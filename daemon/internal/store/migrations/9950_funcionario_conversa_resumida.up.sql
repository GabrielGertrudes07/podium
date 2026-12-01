-- 9950 (plano 69b): marca no banco que a conversa de uma execução já foi tratada (resumida no caderno, sem o que resumir ou desistida).
-- Antes isso vivia só em memória e o reinício do daemon (ou o dono encerrando a conversa) fazia o resumo se perder ou repetir.
ALTER TABLE funcionario_execucao ADD COLUMN conversa_resumida_em TEXT;
-- Plano 69c: marca permanente de "esta sessão é conversa de funcionário" (perfil somente leitura). Antes valia sessao_conversa_id, que muda ao
-- reabrir a conversa (a antiga perdia o perfil no resume) e não passava para o fork (que subia com Bash/Write/Edit). A marca nunca é apagada.
CREATE TABLE funcionario_conversa_marca (
  sessao_id TEXT PRIMARY KEY,
  execucao_id TEXT NOT NULL
);
INSERT OR IGNORE INTO funcionario_conversa_marca (sessao_id, execucao_id) SELECT sessao_conversa_id, id FROM funcionario_execucao WHERE sessao_conversa_id IS NOT NULL;
