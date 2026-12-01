-- 6700 (plano 67a): modo da sessão. 'terminal' (PTY, o de sempre) ou 'chat' (claude -p em stream-json, atrás de PODIUM_CHAT=1).
-- Aditiva: toda sessão existente fica 'terminal'. Trocar de modo só com a sessão parada (retoma com --resume no outro modo).
ALTER TABLE session ADD COLUMN mode TEXT NOT NULL DEFAULT 'terminal' CHECK (mode IN ('terminal','chat'));
