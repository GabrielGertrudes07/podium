-- 9940 (plano 94): duas tabelas NOVAS e aditivas (nada existente muda).
-- verificacao_pronto: o resultado da checagem mecânica do "Pronto quando" que o daemon roda quando a executora reporta concluida=true.
--   (session_id, chave) é único: o mesmo relato repetido não roda de novo; um relato novo (commit/PR/testes diferentes) roda outra vez.
-- pedido_dono: caixa de pedidos do dono à orquestradora de um esforço. Fica ligada ao ESFORÇO (que muda de orquestradora na rotação), não à sessão:
--   o pedido feito com a mãe parada ou rotacionando espera na caixa e é entregue uma vez, na próxima linha [Podium] da mãe vigente.
CREATE TABLE verificacao_pronto (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT NOT NULL,
  effort_id  TEXT NOT NULL,
  plan_n     INTEGER NOT NULL DEFAULT 0,
  chave      TEXT NOT NULL,
  status     TEXT NOT NULL,
  data       TEXT NOT NULL,
  at         TEXT NOT NULL,
  UNIQUE (session_id, chave)
);
CREATE INDEX idx_verificacao_effort ON verificacao_pronto(effort_id, plan_n, id);
CREATE TABLE pedido_dono (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  effort_id   TEXT NOT NULL,
  texto       TEXT NOT NULL,
  client_id   TEXT NOT NULL DEFAULT '',
  estado      TEXT NOT NULL DEFAULT 'pendente' CHECK (estado IN ('pendente','entregue')),
  criado_em   TEXT NOT NULL,
  entregue_em TEXT NOT NULL DEFAULT '',
  entregue_a  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_pedido_dono_effort ON pedido_dono(effort_id, estado, id);
CREATE UNIQUE INDEX idx_pedido_dono_client ON pedido_dono(effort_id, client_id) WHERE client_id <> '';
