-- Plano 60: nome de verdade das sessões no custo. O coletor lê do jsonl o último customTitle (/rename), o último
-- aiTitle (título que o próprio Claude gera) e o 1º pedido do usuário. Dado derivado das transcrições, nunca fonte
-- de verdade (o título do Podium, em cost_link/cost_title, vale mais). Faixa 6000-6099.
CREATE TABLE IF NOT EXISTS cost_name (
  session_ref TEXT PRIMARY KEY,
  custom      TEXT NOT NULL DEFAULT '',
  ai          TEXT NOT NULL DEFAULT '',
  prompt      TEXT NOT NULL DEFAULT ''
);
-- As transcrições já lidas estão com o offset no fim e não trariam nomes: voltam ao começo UMA vez para ganhá-los.
-- É seguro reler: a mensagem é chave por id e só é regravada se trouxer mais tokens.
UPDATE cost_file SET offset = 0, head = NULL;
