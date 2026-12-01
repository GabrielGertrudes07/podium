#!/usr/bin/env bash
# Testa scripts/funcionarios/coleta-dia.sh num banco e num repositório de brinquedo (nunca toca o mesa.db real).
# Defeitos nomeados: escrever no banco (tem de ser só leitura), dia sem nada não sair com código 3, saída passar de 64 KB,
# sessão de outro dia entrar no relatório, fuso errado (sessão às 02:30Z ainda é o dia anterior em São Paulo).
set -uo pipefail
raiz="$(cd "$(dirname "$0")/../.." && pwd -P)"
t="$(mktemp -d)"; trap 'rm -rf "$t"' EXIT
falhas=0
ok()   { echo "  ok: $1"; }
erro() { echo "  FALHOU: $1"; falhas=$((falhas+1)); }
command -v sqlite3 >/dev/null || { echo "sem o sqlite3: teste pulado"; exit 0; }
db="$t/mesa.db"
sqlite3 "$db" <<'SQL'
CREATE TABLE session (id TEXT PRIMARY KEY, title TEXT, agent TEXT, model TEXT, cost_usd REAL, status TEXT, created_at TEXT);
CREATE TABLE cost_message (id TEXT PRIMARY KEY, ts TEXT, cost_usd REAL);
INSERT INTO session VALUES ('a','Sessão do dia 30','claude','m',1.5,'encerrada','2026-11-30T12:00:00Z');
INSERT INTO session VALUES ('b','Sessão do dia 29 (noite SP)','claude','m',9,'encerrada','2026-11-30T02:30:00Z');
INSERT INTO session VALUES ('c','Sessão de 01/12','claude','m',9,'encerrada','2026-12-01T12:00:00Z');
INSERT INTO cost_message VALUES ('m1','2026-11-30T12:00:00.000Z',1.5);
SQL
repo="$t/repo"; git init -q "$repo"
git -C "$repo" -c user.email=a@b -c user.name=t commit -q --allow-empty -m "commit do dia" --date="2026-11-30T12:00:00Z"
GIT_COMMITTER_DATE="2026-11-30T12:00:00Z" git -C "$repo" -c user.email=a@b -c user.name=t commit -q --allow-empty --amend -m "commit do dia" --date="2026-11-30T12:00:00Z"
antes="$(shasum "$db" | cut -d' ' -f1)"
out="$(DIA=2026-11-30 PODIUM_DB="$db" REPO="$repo" "$raiz/scripts/funcionarios/coleta-dia.sh")"; rc=$?
[ "$rc" -eq 0 ] && ok "dia com atividade sai com 0" || erro "dia com atividade saiu com $rc"
case "$out" in *"Sessão do dia 30"*) ok "sessão do dia entra";; *) erro "sessão do dia ausente";; esac
case "$out" in *"Sessão de 01/12"*) erro "sessão de outro dia entrou";; *) ok "sessão de outro dia fica de fora";; esac
case "$out" in *"Sessão do dia 29 (noite SP)"*) erro "fuso: 02:30Z é dia 29 em São Paulo e entrou no dia 30";; *) ok "fuso de São Paulo respeitado";; esac
case "$out" in *"commit do dia"*) ok "commit do dia entra";; *) erro "commit do dia ausente";; esac
[ "$antes" = "$(shasum "$db" | cut -d' ' -f1)" ] && ok "o banco não foi alterado" || erro "o banco foi alterado"
DIA=2026-11-20 PODIUM_DB="$db" REPO="$repo" "$raiz/scripts/funcionarios/coleta-dia.sh" >/dev/null; rc=$?
[ "$rc" -eq 3 ] && ok "dia vazio sai com 3 (sem novidade)" || erro "dia vazio saiu com $rc"
# saída enorme: 3000 sessões com título longo
sqlite3 "$db" "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<3000) INSERT INTO session SELECT 'x'||i, printf('%0200d', i), 'claude','m',1,'encerrada','2026-11-30T13:00:00Z' FROM n;"
n="$(DIA=2026-11-30 PODIUM_DB="$db" REPO="$repo" "$raiz/scripts/funcionarios/coleta-dia.sh" | wc -c | tr -d ' ')"
[ "$n" -le 65700 ] && ok "saída limitada a 64 KB ($n bytes)" || erro "saída passou de 64 KB ($n bytes)"
[ "$falhas" -eq 0 ] && { echo "tudo certo"; exit 0; }
echo "$falhas falha(s)"; exit 1
