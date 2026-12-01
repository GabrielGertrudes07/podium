-- 5000 (plano 52): o esforço único no banco. Os planos que existem como arquivo NN-*.md na pasta do esforço passam a ser registrados no
-- banco (a pasta é artefato; o banco é a fonte). Aditiva: só uma tabela nova, nenhuma linha existente é tocada.
-- effort_plano: um plano em arquivo do esforço (n = número do arquivo; path = caminho do .md; done = a seção "Pronto quando", que
-- o daemon confere quando a executora conclui). Registrado por criar_plano e pela adoção da pasta; nunca vincula executora antiga.
CREATE TABLE effort_plano (
    effort_id  TEXT NOT NULL,
    n          INTEGER NOT NULL,
    title      TEXT NOT NULL,
    done       TEXT NOT NULL DEFAULT '',
    path       TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (effort_id, n)
);
