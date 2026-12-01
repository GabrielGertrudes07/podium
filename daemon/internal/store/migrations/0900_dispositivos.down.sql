-- Reverte o plano 09: remove só as tabelas de dispositivos e push. O token local (<data-dir>/token) não depende delas.
DROP TABLE IF EXISTS push_subscription;
DROP TABLE IF EXISTS pair_code;
DROP TABLE IF EXISTS device;
