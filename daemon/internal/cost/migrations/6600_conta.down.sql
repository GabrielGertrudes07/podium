-- Reversão do plano 66: some a origem das mensagens e a conta dos arquivos (a fonte são as transcrições e o
-- accounts.json). O offset dos arquivos não volta.
ALTER TABLE cost_file DROP COLUMN account;
ALTER TABLE cost_message DROP COLUMN src;
DELETE FROM cost_meta WHERE k = 'account_roots';
