-- 9980 (plano 210, Configurações v2 A): tabelas ajuste e ajuste_evento. Faixa 9980-9989. ADITIVA: só cria tabelas e COPIA (não move) as
-- chaves de configuração da meta; a meta continua intacta e atualizada pela gravação dupla do daemon (uma versão), então um binário
-- anterior depois de um rollback enxerga o valor atual. Valor ilegível na meta não é copiado (o daemon já o trata como padrão).
CREATE TABLE ajuste (
  escopo        TEXT NOT NULL,            -- 'instalacao' | 'projeto:<raiz do git>'
  chave         TEXT NOT NULL,            -- só chaves do catálogo (validação em Go: sem CHECK, chave nova não exige migration)
  valor         TEXT NOT NULL,            -- JSON validado pelo catálogo
  atualizado_em TEXT NOT NULL,            -- UTC RFC3339
  PRIMARY KEY (escopo, chave)
);

CREATE TABLE ajuste_evento (              -- histórico e desfazer
  id     INTEGER PRIMARY KEY AUTOINCREMENT,
  em     TEXT NOT NULL,                   -- UTC
  escopo TEXT NOT NULL,
  chave  TEXT NOT NULL,
  antes  TEXT,                            -- NULL = era o padrão
  depois TEXT,                            -- NULL = voltou ao padrão
  origem TEXT NOT NULL,                   -- 'tela' | 'import' | 'predefinicao' | 'migracao' | 'desfazer'
  lote   TEXT NOT NULL                    -- uuid v7: um PATCH, um import ou uma predefinição = um lote (desfazer por lote)
);
CREATE INDEX ajuste_evento_em ON ajuste_evento(em);

-- Cópia da meta (escopo 'instalacao'). Uma linha por chave; o JSON do valor é montado aqui só para os formatos seguros.
CREATE TEMP TABLE ajuste_copia (chave TEXT PRIMARY KEY, valor TEXT NOT NULL);

-- 11 ações automáticas (automacao:<tipo> = perguntar|sempre|nunca; dreno só em reiniciar_ocioso)
INSERT INTO ajuste_copia(chave, valor)
SELECT 'automacao.' || substr(key, 11), json_quote(value) FROM meta
WHERE key IN ('automacao:encerrar_concluida','automacao:rotacionar','automacao:abrir_planos','automacao:integradora','automacao:trocar_orquestradora',
              'automacao:continuar_sessao','automacao:trocar_conta','automacao:revisar_pr','automacao:reiniciar_ocioso','automacao:mergear_lote','automacao:via_rapida')
  AND (value IN ('perguntar','sempre','nunca') OR (key = 'automacao:reiniciar_ocioso' AND value = 'dreno'));

INSERT INTO ajuste_copia SELECT 'sessoes.orquestracao_auto', json_quote(value) FROM meta
 WHERE key = 'orquestracao_auto' AND value IN ('ligada','perguntar','desligada');

INSERT INTO ajuste_copia SELECT 'sessoes.retomada_auto', CASE WHEN value = '0' THEN 'false' ELSE 'true' END FROM meta
 WHERE key = 'retomada_auto' AND value IN ('0','1');

INSERT INTO ajuste_copia SELECT 'sessoes.tolerancia_orcamento', CAST(value AS REAL) FROM meta
 WHERE key = 'consumo_tolerancia' AND value != '' AND value NOT GLOB '*[^0-9.]*' AND value NOT GLOB '*.*.*'
   AND CAST(value AS REAL) BETWEEN 1 AND 1.5;

INSERT INTO ajuste_copia SELECT 'sessoes.teto_contexto', CAST(value AS INTEGER) FROM meta
 WHERE key = 'consumo_teto_contexto' AND value != '' AND length(value) <= 9 AND value NOT GLOB '*[^0-9]*'
   AND CAST(value AS INTEGER) BETWEEN 100000 AND 1000000;

INSERT INTO ajuste_copia SELECT 'sessoes.teto_executora', CAST(value AS INTEGER) FROM meta
 WHERE key = 'consumo_teto_executora' AND value != '' AND length(value) <= 9 AND value NOT GLOB '*[^0-9]*'
   AND CAST(value AS INTEGER) BETWEEN 100000 AND 1000000;

-- busca de ferramentas por papel: "nenhum" = lista vazia; senão papéis em minúsculas separados por vírgula
INSERT INTO ajuste_copia SELECT 'sessoes.busca_ferramentas_papeis', CASE WHEN value = 'nenhum' THEN '[]' ELSE '["' || replace(value, ',', '","') || '"]' END FROM meta
 WHERE key = 'tool_search_papeis' AND (value = 'nenhum' OR (value != '' AND value NOT GLOB '*[^a-z,]*' AND value NOT GLOB ',*' AND value NOT GLOB '*,' AND value NOT GLOB '*,,*'));

INSERT INTO ajuste_copia SELECT 'notificacoes.janela_aviso_s', CAST(value AS INTEGER) FROM meta
 WHERE key = 'aviso_janela_s' AND value != '' AND length(value) <= 6 AND value NOT GLOB '*[^0-9]*' AND CAST(value AS INTEGER) BETWEEN 1 AND 3600;

INSERT INTO ajuste_copia SELECT 'notificacoes.aviso_urgente_s', CAST(value AS INTEGER) FROM meta
 WHERE key = 'aviso_urgente_s' AND value != '' AND length(value) <= 6 AND value NOT GLOB '*[^0-9]*' AND CAST(value AS INTEGER) BETWEEN 1 AND 3600;

INSERT INTO ajuste_copia SELECT 'custo.funcionarios_teto_global_mes_usd', CAST(value AS REAL) FROM meta
 WHERE key = 'funcionario:teto_global_mes_usd' AND value != '' AND length(value) <= 12 AND value NOT GLOB '*[^0-9.]*' AND value NOT GLOB '*.*.*'
   AND value NOT GLOB '.' ;

INSERT INTO ajuste(escopo, chave, valor, atualizado_em)
SELECT 'instalacao', chave, valor, strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM ajuste_copia;

INSERT INTO ajuste_evento(em, escopo, chave, antes, depois, origem, lote)
SELECT strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), 'instalacao', chave, NULL, valor, 'migracao', 'migracao-9980' FROM ajuste_copia;

DROP TABLE ajuste_copia;
