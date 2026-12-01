-- 5950 (plano 59A): orçamento por sessão e marcas de aviso (orçamento e rotação por contexto). Aditiva.
-- session_budget: orçamento em US$ de UMA sessão (só o custo próprio, sem executoras). base_usd é o valor que o
-- dono definiu; a orquestradora só pode subir até base_usd × tolerância sem pedir ao dono.
-- session_guard_flag: cada aviso/ordem do daemon é gravado ao ser ENTREGUE, para nunca repetir (sem laço) nem se
-- perder num reinício. Trocar o orçamento (ou o contexto cair) apaga as marcas do tipo para rearmar.
CREATE TABLE session_budget (
    session_id TEXT PRIMARY KEY,
    budget_usd REAL NOT NULL CHECK (budget_usd > 0),
    base_usd   REAL NOT NULL CHECK (base_usd > 0),
    updated_at TEXT NOT NULL
);
CREATE TABLE session_guard_flag (
    session_id TEXT NOT NULL,
    kind       TEXT NOT NULL,
    at         TEXT NOT NULL,
    PRIMARY KEY (session_id, kind)
);
