-- 9953 (plano 178): "Meus pedidos". Duas tabelas NOVAS e aditivas (nada existente muda); não confundir com pedido_dono (9940), que é a caixa
-- de entrega do dono à orquestradora.
-- pedidos: o que o dono pediu, nas palavras dele, registrado pela orquestradora (registrar_pedido). mae_id é quem registrou (informativo: a
--   lista é do dono e sobrevive à rotação da mãe). estado/estado_em guardam o último estado calculado pelo daemon (sem LLM) e QUANDO ele
--   mudou: é o que dá o "parado há mais de 12 h". estado: anotado | em_plano | pr_aberto | mergeado | no_app.
-- pedido_plano: o vínculo pedido x plano (criar_plano pedidos=[ids]). pr_url, pr_estado e merge_sha são o cache do que o gh disse
--   (a executora e o worktree somem; o cache mantém o estado). pasta é o repositório onde o commit é conferido contra a versão rodando.
CREATE TABLE pedidos (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  mae_id    TEXT NOT NULL,
  texto     TEXT NOT NULL,
  criado_em TEXT NOT NULL,
  estado    TEXT NOT NULL DEFAULT 'anotado' CHECK (estado IN ('anotado','em_plano','pr_aberto','mergeado','no_app')),
  estado_em TEXT NOT NULL
);
CREATE INDEX idx_pedidos_estado ON pedidos(estado, id);
CREATE TABLE pedido_plano (
  pedido_id    INTEGER NOT NULL REFERENCES pedidos(id) ON DELETE CASCADE,
  effort_id    TEXT NOT NULL,
  plan_n       INTEGER NOT NULL,
  pasta        TEXT NOT NULL DEFAULT '',
  pr_url       TEXT NOT NULL DEFAULT '',
  pr_estado    TEXT NOT NULL DEFAULT '',
  merge_sha    TEXT NOT NULL DEFAULT '',
  vinculado_em TEXT NOT NULL,
  PRIMARY KEY (pedido_id, effort_id, plan_n)
);
CREATE INDEX idx_pedido_plano_plano ON pedido_plano(effort_id, plan_n);
