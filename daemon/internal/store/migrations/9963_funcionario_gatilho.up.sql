-- 9963 (plano 156): gatilho de agente por webhook e encadeamento A→B.
-- funcionario_gatilho: um token por funcionário, guardado SÓ como hash (sha256 hex); o valor aparece uma vez, na criação/rotação.
CREATE TABLE funcionario_gatilho (
  funcionario_id TEXT PRIMARY KEY REFERENCES funcionario(id) ON DELETE CASCADE,
  token_hash     TEXT NOT NULL CHECK (length(token_hash) = 64),
  eventos        TEXT NOT NULL DEFAULT '[]',  -- JSON: nomes de evento aceitos; lista vazia = nenhum evento aceito
  limite_hora    INTEGER NOT NULL DEFAULT 30 CHECK (limite_hora BETWEEN 1 AND 10000),
  criado_em      TEXT NOT NULL,
  rotacionado_em TEXT NOT NULL
);
-- funcionario_disparo: um registro por disparo aceito (webhook ou encadeamento). A chave é a Idempotency-Key (ou a da cadeia) e
-- é única por funcionário: repetida devolve o mesmo resultado sem nova execução. O payload já vem mascarado e cortado.
CREATE TABLE funcionario_disparo (
  id             TEXT PRIMARY KEY,
  funcionario_id TEXT NOT NULL REFERENCES funcionario(id) ON DELETE CASCADE,
  chave          TEXT NOT NULL,
  origem         TEXT NOT NULL CHECK (origem IN ('webhook','cadeia')),
  evento         TEXT NOT NULL DEFAULT '',
  payload        TEXT NOT NULL DEFAULT '' CHECK (length(CAST(payload AS BLOB)) <= 16384),
  criado_em      TEXT NOT NULL,
  UNIQUE (funcionario_id, chave)
);
CREATE INDEX idx_funcionario_disparo_hora ON funcionario_disparo(funcionario_id, origem, criado_em);
-- funcionario_encadeamento: "quando origem entregar, rodar destino". Ciclo é recusado pelo Service na criação (busca em grafo).
CREATE TABLE funcionario_encadeamento (
  origem_id  TEXT NOT NULL REFERENCES funcionario(id) ON DELETE CASCADE,
  destino_id TEXT NOT NULL REFERENCES funcionario(id) ON DELETE CASCADE,
  criado_em  TEXT NOT NULL,
  PRIMARY KEY (origem_id, destino_id),
  CHECK (origem_id <> destino_id)
);
CREATE INDEX idx_funcionario_encadeamento_destino ON funcionario_encadeamento(destino_id);
