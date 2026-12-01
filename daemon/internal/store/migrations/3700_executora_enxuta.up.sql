-- 3700 (plano 37): modos de abertura da sessão, registrados para o resume repetir. Aditiva; o padrão (0) é o comportamento de antes.
-- lean: só o MCP do Podium (--strict-mcp-config), sem os MCP do usuário. no_skills: --disable-slash-commands. chrome: --chrome.
ALTER TABLE session ADD COLUMN lean INTEGER NOT NULL DEFAULT 0;
ALTER TABLE session ADD COLUMN no_skills INTEGER NOT NULL DEFAULT 0;
ALTER TABLE session ADD COLUMN chrome INTEGER NOT NULL DEFAULT 0;
