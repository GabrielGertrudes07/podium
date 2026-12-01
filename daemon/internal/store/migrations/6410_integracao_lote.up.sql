-- 6410 (plano 73): lote numerado da integradora contínua. Um esforço tem vários lotes (n sequencial por esforço, UNIQUE pela chave);
-- cada um guarda os PRs (JSON), a sessão integradora, o resultado e o sha final do preflight. Aditiva: nada existente muda.
CREATE TABLE integracao_lote (
    effort_id       TEXT    NOT NULL,
    n               INTEGER NOT NULL,
    prs             TEXT    NOT NULL DEFAULT '[]',
    sessao_id       TEXT    NOT NULL DEFAULT '',
    aberto_em       TEXT    NOT NULL,
    fechado_em      TEXT,
    resultado       TEXT    CHECK (resultado IS NULL OR resultado IN ('mergeado','falhou','cancelado')),
    sha_final       TEXT    NOT NULL DEFAULT '',
    merge_pedido_em TEXT,
    PRIMARY KEY (effort_id, n)
);
-- A integradora do lote n (0 = sessão que não é integradora de lote).
ALTER TABLE effort_session ADD COLUMN lote_n INTEGER NOT NULL DEFAULT 0;
