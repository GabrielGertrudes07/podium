-- Plano 22: amostras de calibração do % do plano por sessão. Aditiva; só o daemon escreve. Faixa 2200-2299.
-- Cada leitura boa da cota de uma conta grava (conta, janela, % usado, custo acumulado da conta na janela).
-- A razão US$ por 1% sai da variação entre amostras da mesma janela. Dado derivado, nunca fonte de verdade.
CREATE TABLE cost_calib_sample (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  account   TEXT NOT NULL,
  win       TEXT NOT NULL CHECK (win IN ('5h','7d')),
  taken_at  TEXT NOT NULL,   -- UTC, RFC 3339
  resets_at TEXT NOT NULL,   -- fim da janela informado pelo provedor (separa uma janela da outra)
  used_pct  REAL NOT NULL,
  cost_usd  REAL NOT NULL    -- custo das sessões do Podium dessa conta de (resets_at - janela) até taken_at
);
CREATE INDEX ix_cost_calib_sample ON cost_calib_sample(account, win, taken_at);
