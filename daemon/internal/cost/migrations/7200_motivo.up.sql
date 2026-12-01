-- Plano 72: por que a última consulta da cota falhou (login_expired, login_invalid, no_login, rate_limited, unavailable).
-- O texto de erro continua em `error`; o motivo é o código estável que a tela traduz em mensagem e ação. Faixa 7200-7299.
ALTER TABLE cost_quota ADD COLUMN reason TEXT;
