-- Reversão do plano 44: recria cost_calib_sample VAZIA, idêntica à da 2200 (os dados apagados não voltam; só o backup os tem).
CREATE TABLE IF NOT EXISTS cost_calib_sample (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  account   TEXT NOT NULL,
  win       TEXT NOT NULL CHECK (win IN ('5h','7d')),
  taken_at  TEXT NOT NULL,   -- UTC, RFC 3339
  resets_at TEXT NOT NULL,   -- fim da janela informado pelo provedor (separa uma janela da outra)
  used_pct  REAL NOT NULL,
  cost_usd  REAL NOT NULL    -- custo das sessões do Podium dessa conta de (resets_at - janela) até taken_at
);
CREATE INDEX IF NOT EXISTS ix_cost_calib_sample ON cost_calib_sample(account, win, taken_at);
