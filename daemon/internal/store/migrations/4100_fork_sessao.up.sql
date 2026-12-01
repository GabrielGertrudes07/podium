-- 4100 (plano 41): fork da sessão. forked_from = id da sessão de origem (NULL = não é fork). Aditiva.
-- Serve para relançar o fork se o daemon reiniciar antes de o claude gravar a conversa nova.
ALTER TABLE session ADD COLUMN forked_from TEXT;
