-- Plano 66: uso por conta. A conta de uma mensagem nunca é gravada nela: é derivada na consulta, nesta ordem,
-- 1) cost_link.account (vínculo do Podium) 2) cost_file.account (conta cuja pasta de transcrições contém o arquivo
-- de origem da mensagem, cost_message.src) 3) sem conta. cost_file.account é recalculada a cada passada do coletor
-- quando as contas cadastradas mudam (cadastrar, renomear ou remover recalcula o histórico sem reler nada).
-- Faixa 6600-6699.
ALTER TABLE cost_message ADD COLUMN src TEXT;      -- caminho da transcrição que trouxe a mensagem (NULL = import do monitor)
ALTER TABLE cost_file ADD COLUMN account TEXT;     -- conta dona da pasta do arquivo (NULL = nenhuma conta cadastrada)
-- As transcrições já lidas voltam ao começo UMA vez para gravar a origem de cada mensagem (reler é seguro: a
-- mensagem é chave por id; a origem só é preenchida quando falta).
UPDATE cost_file SET offset = 0, head = NULL;
