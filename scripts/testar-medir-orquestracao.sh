#!/usr/bin/env bash
# Testa scripts/medir-orquestracao.sh num banco de brinquedo (sem tocar no mesa.db real).
# Defeitos nomeados: somar errado por papel, não fatiar a mensagem pela janela da rodada, contar acordada que não é parada→ativa,
# escrever no banco (tem de ser só leitura), plano encerrado fora da janela contado como entregue.
set -uo pipefail
raiz="$(cd "$(dirname "$0")/.." && pwd -P)"
t="$(mktemp -d)"; trap 'rm -rf "$t"' EXIT
falhas=0
ok()   { echo "  ok: $1"; }
erro() { echo "  FALHOU: $1"; falhas=$((falhas+1)); }
command -v sqlite3 >/dev/null || { echo "sem o sqlite3 na linha de comando: teste pulado"; exit 0; }
db="$t/mesa.db"
sqlite3 "$db" <<'SQL'
CREATE TABLE session (id TEXT PRIMARY KEY, title TEXT, orchestrator INTEGER DEFAULT 0, parent_id TEXT, concluded INTEGER DEFAULT 0, created_at TEXT, ended_at TEXT, cost_usd REAL DEFAULT 0);
CREATE TABLE effort_session (session_id TEXT PRIMARY KEY, effort_id TEXT, papel TEXT, plan_n INTEGER DEFAULT 0, created_at TEXT);
CREATE TABLE effort (id TEXT PRIMARY KEY, orchestrator_id TEXT, slug TEXT, created_at TEXT, updated_at TEXT);
CREATE TABLE cost_link (session_ref TEXT PRIMARY KEY, session_id TEXT, parent_id TEXT, account TEXT, title TEXT);
CREATE TABLE cost_message (id TEXT PRIMARY KEY, session_ref TEXT, ts TEXT, tokens_in INT, tokens_out INT, cache_read INT, cache_write_5m INT, cache_write_1h INT, cost_usd REAL);
CREATE TABLE session_event (id INTEGER PRIMARY KEY AUTOINCREMENT, session_id TEXT, at TEXT, type TEXT, data TEXT);
INSERT INTO session VALUES ('mae','Mãe',1,NULL,0,'2026-01-01T00:00:00Z',NULL,0);
INSERT INTO session VALUES ('i1','PLANO 1 - integração rodada 1',0,'mae',1,'2026-01-01T01:00:00Z','2026-01-01T02:00:00Z',0);
INSERT INTO session VALUES ('i2','PLANO 9 - integração rodada 2',0,'mae',1,'2026-01-01T03:00:00Z','2026-01-01T04:00:00Z',0);
INSERT INTO session VALUES ('p1','PLANO 2 - tela',0,'mae',0,'2026-01-01T00:30:00Z','2026-01-01T01:50:00Z',0);
INSERT INTO session VALUES ('p2','PLANO 3 - api',0,'mae',0,'2026-01-01T02:10:00Z','2026-01-01T03:50:00Z',0);
INSERT INTO session VALUES ('x','Outra coisa',0,'outra-mae',0,'2026-01-01T00:30:00Z',NULL,0);
INSERT INTO cost_link VALUES ('rm','mae','','a','t'),('ri1','i1','mae','a','t'),('ri2','i2','mae','a','t'),('rp1','p1','mae','a','t'),('rp2','p2','mae','a','t'),('rx','x','outra-mae','a','t');
-- mae: 1000 fora de cache + 5000 cache em cada rodada; p1 atravessa as duas rodadas; x é de outra família
INSERT INTO cost_message VALUES ('m1','rm','2026-01-01T01:30:00.000Z',400,600,5000,0,0,1.0),('m2','rm','2026-01-01T03:30:00.000Z',400,600,5000,0,0,2.0);
INSERT INTO cost_message VALUES ('i1a','ri1','2026-01-01T01:30:00.000Z',100,0,0,0,0,0.1);
INSERT INTO cost_message VALUES ('p1a','rp1','2026-01-01T01:40:00.000Z',10,10,0,0,0,0.5),('p1b','rp1','2026-01-01T02:30:00.000Z',10,10,0,0,0,0.7);
INSERT INTO cost_message VALUES ('xa','rx','2026-01-01T01:30:00.000Z',999999,0,0,0,0,99);
-- acordadas: 2 da mãe na rodada 1 (1 do daemon), 1 na rodada 2; uma ativa→parada e uma parada→parada não contam
INSERT INTO session_event(session_id,at,type,data) VALUES
 ('mae','2026-01-01T01:10:00Z','status','{"status":"ativa","previous":"parada","cause":"input_sent"}'),
 ('mae','2026-01-01T01:20:00Z','status','{"status":"ativa","previous":"parada","cause":"user_prompt"}'),
 ('mae','2026-01-01T01:21:00Z','status','{"status":"parada","previous":"ativa","cause":"stop"}'),
 ('mae','2026-01-01T03:10:00Z','status','{"status":"ativa","previous":"parada","cause":"input_sent"}');
SQL
antes="$(cksum < "$db")"
saida="$("$raiz/scripts/medir-orquestracao.sh" --db "$db" --rodadas 1-2 2>&1)"
json="$("$raiz/scripts/medir-orquestracao.sh" --db "$db" --rodadas 1-2 --json 2>/dev/null)"
espera() { if eval "$2"; then ok "$1"; else erro "$1"; echo "$saida" | head -40; fi; }
j() { echo "$json" | python3 -c "import json,sys; d=json.load(sys.stdin); print(eval(sys.argv[1]))" "$1"; }

espera "rodada 1: mãe com 1000 fora de cache e US\$ 1,00" '[ "$(j "d[\"rodada 1\"][\"papeis\"][\"orquestradora\"][\"fora_cache\"]")" = 1000 ] && [ "$(j "d[\"rodada 1\"][\"papeis\"][\"orquestradora\"][\"usd\"]")" = 1.0 ]'
espera "mensagem fora da janela fica fora (rodada 2 só tem a 2ª mensagem da mãe: US\$ 2,00)" '[ "$(j "d[\"rodada 2\"][\"papeis\"][\"orquestradora\"][\"usd\"]")" = 2.0 ]'
espera "executora que atravessa as duas rodadas se divide pela hora da mensagem (p1: 20 tokens e US\$ 0,50 na rodada 1; 20 e US\$ 0,70 na rodada 2)" '[ "$(j "d[\"rodada 1\"][\"papeis\"][\"executar\"][\"fora_cache\"]")" = 20 ] && [ "$(j "d[\"rodada 1\"][\"papeis\"][\"executar\"][\"usd\"]")" = 0.5 ] && [ "$(j "d[\"rodada 2\"][\"papeis\"][\"executar\"][\"usd\"]")" = 0.7 ]'
espera "a família é a da mãe: a sessão de outra mãe não entra" '! echo "$json" | grep -q 999999'
espera "papel integradora reconhecido pelo título" '[ "$(j "d[\"rodada 1\"][\"papeis\"][\"integradora\"][\"fora_cache\"]")" = 100 ]'
espera "acordada = só parada→ativa; 2 na rodada 1, 1 por input do daemon" '[ "$(j "d[\"rodada 1\"][\"papeis\"][\"orquestradora\"][\"acordadas\"]")" = 2 ] && [ "$(j "d[\"rodada 1\"][\"papeis\"][\"orquestradora\"][\"acordadas_input_daemon\"]")" = 1 ]'
espera "plano entregue = plano encerrado na janela (p1 na rodada 1; p2 na rodada 2)" '[ "$(j "d[\"rodada 1\"][\"planos_entregues\"]")" = 1 ] && [ "$(j "d[\"rodada 2\"][\"planos_entregues\"]")" = 1 ]'
espera "custo de orquestração exclui as executoras" '[ "$(j "round(d[\"rodada 1\"][\"usd_orquestracao\"],2)")" = 1.1 ]'
espera "só leitura: o banco não mudou" '[ "$antes" = "$(cksum < "$db")" ]'
# Captura antes do grep: com pipefail, `grep -q` fecha o pipe cedo e o script morre por SIGPIPE (falso vermelho que depende de timing).
espera "rodada sem integradora no banco é pulada com aviso, sem erro" 'sem_integ="$("$raiz/scripts/medir-orquestracao.sh" --db "$db" --rodadas 7 2>&1)" && echo "$sem_integ" | grep -q "sem integradora"'
espera "banco inexistente falha com mensagem" '! "$raiz/scripts/medir-orquestracao.sh" --db "$t/nao-existe.db" 2>&1 | grep -qv "não achei o banco"'
# Plano 67: lote gravado no COORDENACAO vence a inferência por horário; sem ele, a inferência avisa.
espera "sem lote gravado: avisa que a janela foi inferida" 'echo "$saida" | grep -q "rodada 1: sem lote gravado"'
printf '2026-01-01 02:00Z | lote | rodada 1 | inicio=2026-01-01T00:00:00Z fim=2026-01-01T01:20:00Z\n' > "$t/COORD.md"
com_lote="$("$raiz/scripts/medir-orquestracao.sh" --db "$db" --rodadas 1-2 --coordenacao "$t/COORD.md" 2>&1)"
espera "com lote gravado na rodada 1: sem aviso dela, e a rodada 2 (sem lote) ainda avisa" '! echo "$com_lote" | grep -q "rodada 1: sem lote" && echo "$com_lote" | grep -q "rodada 2: sem lote gravado"'
com_json="$("$raiz/scripts/medir-orquestracao.sh" --db "$db" --rodadas 1 --json --coordenacao "$t/COORD.md" 2>/dev/null)"
espera "o lote gravado define a janela (a mensagem das 01:30 sai da rodada 1)" '! echo "$com_json" | grep -q "\"fora_cache\": 1000"'
[ "$falhas" -eq 0 ] && echo "medir-orquestracao: tudo certo" || { echo "$falhas falha(s)"; exit 1; }
