-- 9910 (plano 23): opção por sessão "laboratório de economia de tokens" (desligada por padrão). Tabela à parte, aditiva: a sessão sem linha
-- aqui abre como sempre. O resume e a rotação leem esta tabela, então o laboratório se repete.
CREATE TABLE session_lab (
  session_id TEXT PRIMARY KEY REFERENCES session(id) ON DELETE CASCADE,
  created_at TEXT NOT NULL
);
