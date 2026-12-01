-- Plano 09: dispositivos (celular), códigos de pareamento e assinaturas de push.
-- O token do dispositivo NUNCA fica aqui: só o hash SHA-256 (token_hash), preenchido quando o código é trocado.
CREATE TABLE IF NOT EXISTS device (
  id           TEXT PRIMARY KEY,
  name         TEXT NOT NULL,
  token_hash   TEXT UNIQUE,
  created_at   TEXT NOT NULL,
  paired_at    TEXT,
  last_seen_at TEXT,
  revoked_at   TEXT
);

CREATE TABLE IF NOT EXISTS pair_code (
  code_hash  TEXT PRIMARY KEY,
  device_id  TEXT NOT NULL REFERENCES device(id) ON DELETE CASCADE,
  expires_at TEXT NOT NULL,
  used_at    TEXT
);
CREATE INDEX IF NOT EXISTS pair_code_device ON pair_code(device_id);

CREATE TABLE IF NOT EXISTS push_subscription (
  id         TEXT PRIMARY KEY,
  device_id  TEXT NOT NULL REFERENCES device(id) ON DELETE CASCADE,
  endpoint   TEXT NOT NULL UNIQUE,
  p256dh     TEXT NOT NULL,
  auth       TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS push_subscription_device ON push_subscription(device_id);
