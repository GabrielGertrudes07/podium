-- Plano 44: apaga cost_calib_sample (criada pela 2200, plano 22). A calibração do "% do plano" saiu no plano 34 e nenhum
-- código lê ou escreve a tabela. Dado derivado, nunca fonte de verdade. Faixa 4400-4499. Backup do mesa.db antes do reinício.
DROP INDEX IF EXISTS ix_cost_calib_sample;
DROP TABLE IF EXISTS cost_calib_sample;
