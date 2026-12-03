-- 9964 (plano 157): histórico de versões da configuração do funcionário. Uma linha por edição que mudou algo; numero sequencial por funcionário.
-- snapshot = JSON dos campos de configuração (sem segredo, sem estado de execução). Sem backfill aqui: o serviço grava a versão 1
-- (configuração atual) na primeira leitura ou edição de quem não tem versão.
CREATE TABLE funcionario_versao (
  funcionario_id TEXT NOT NULL REFERENCES funcionario(id) ON DELETE CASCADE,
  numero         INTEGER NOT NULL CHECK (numero >= 1),
  snapshot       TEXT NOT NULL,
  origem         TEXT NOT NULL,
  criado_em      TEXT NOT NULL,
  PRIMARY KEY (funcionario_id, numero)
);
