-- 9971 (plano 190): o plano em arquivo declara arquivos, recursos compartilhados e dependências. Aditiva: quatro colunas com padrão.
-- arquivos/recursos: JSON de lista de textos; '' = não declarado (sem a seção no .md), '[]' = lista vazia explícita (vale como declarado).
-- depende_de: JSON de lista de números de plano do mesmo esforço ('' = não declarado).
-- campos: 1 = o .md é do formato novo (tem a seção "Recursos"); 0 = plano antigo, que segue abrindo como sempre (só com aviso).
ALTER TABLE effort_plano ADD COLUMN arquivos   TEXT NOT NULL DEFAULT '';
ALTER TABLE effort_plano ADD COLUMN recursos   TEXT NOT NULL DEFAULT '';
ALTER TABLE effort_plano ADD COLUMN depende_de TEXT NOT NULL DEFAULT '';
ALTER TABLE effort_plano ADD COLUMN campos     INTEGER NOT NULL DEFAULT 0;
