-- 2500 (plano 25): conectores (MCP) ligados por sessão. Desligado é o padrão: só existe linha para o que o dono LIGOU
-- (apagar a linha desliga). nome/origem/tipo/alvo guardam o que o launcher precisa para montar a lista de permitidos sem
-- depender de a descoberta (`claude mcp list`, ~15 s) estar pronta na hora de abrir a sessão. alvo NÃO guarda URL nem comando
-- (podem ter chave): só 16 hex de hash do alvo do servidor remoto (vazio no stdio); o daemon resolve a URL de novo pela descoberta.
CREATE TABLE session_connector (
  session_id TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
  conn_id    TEXT NOT NULL,
  nome       TEXT NOT NULL,
  origem     TEXT NOT NULL CHECK (origem IN ('claude.ai','usuario','projeto','plugin')),
  tipo       TEXT NOT NULL CHECK (tipo IN ('stdio','remoto')),
  alvo       TEXT NOT NULL DEFAULT '' CHECK (alvo = '' OR (length(alvo) = 16 AND alvo NOT GLOB '*[^0-9a-f]*')),
  created_at TEXT NOT NULL,
  PRIMARY KEY (session_id, conn_id)
);
