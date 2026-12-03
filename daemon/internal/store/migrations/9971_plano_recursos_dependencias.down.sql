-- 9971 down: tira só as quatro colunas; os planos (linhas e arquivos .md) ficam, e a adoção os relê.
ALTER TABLE effort_plano DROP COLUMN campos;
ALTER TABLE effort_plano DROP COLUMN depende_de;
ALTER TABLE effort_plano DROP COLUMN recursos;
ALTER TABLE effort_plano DROP COLUMN arquivos;
