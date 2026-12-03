-- 9952 (plano 131): identidade visual do funcionário. avatar = id de uma galeria fixa do app; cor = token da paleta. Vazio = o app escolhe pelo id.
ALTER TABLE funcionario ADD COLUMN avatar TEXT NOT NULL DEFAULT '';
ALTER TABLE funcionario ADD COLUMN cor TEXT NOT NULL DEFAULT '';
