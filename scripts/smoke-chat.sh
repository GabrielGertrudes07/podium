#!/usr/bin/env bash
# Smoke do modo chat (plano 67a) com o claude REAL: daemon de teste em porta e pasta próprias (nunca a 7420, nunca a pasta
# real do Podium), um turno com Haiku, mensagem repetida por client_id, troca para terminal e volta. Custo: ~US$ 0,01.
#
# Uso: scripts/smoke-chat.sh
# Variáveis: PODIUM_BIN (padrão: compila daemon/cmd/podiumd em pasta temporária), PORTA (padrão 17467),
#            CLAUDE_DIR (pasta de login do claude; padrão $CLAUDE_CONFIG_DIR ou ~/.claude), PASTA (pasta da sessão; padrão pasta temporária)
set -uo pipefail
REPO=$(cd "$(dirname "$0")/.." && pwd)
PORTA=${PORTA:-17467}
CLAUDE_DIR=${CLAUDE_DIR:-${CLAUDE_CONFIG_DIR:-$HOME/.claude}}
T=$(mktemp -d "${TMPDIR:-/tmp}/podium-smoke-chat.XXXXXX")
export PODIUM_DATA_DIR=$T/data
# o CLI de contas procura o daemon em PODIUM_ADDR (padrão 7420 = o REAL): fixa na porta de teste, onde ainda não há nada ouvindo
export PODIUM_ADDR=127.0.0.1:$PORTA
mkdir -p "$PODIUM_DATA_DIR" "$T/pasta"
PASTA=${PASTA:-$T/pasta}
# a conta pode rodar em bypassPermissions (então o claude nunca pergunta): o settings local da pasta da sessão volta ao modo
# padrão, que é o que a prova de permissão precisa. Vale mais que o settings do usuário.
mkdir -p "$PASTA/.claude" && [ ! -e "$PASTA/.claude/settings.local.json" ] && printf '{"permissions":{"defaultMode":"default"}}\n' >"$PASTA/.claude/settings.local.json"
FALHAS=0
ok()    { echo "OK    $1"; }
falha() { echo "FALHA $1"; FALHAS=$((FALHAS+1)); }
PID=""
limpa() { [ -n "$PID" ] && kill "$PID" 2>/dev/null; rm -rf "$T"; }   # só o PID salvo: nunca pkill
trap limpa EXIT

if lsof -iTCP:"$PORTA" -sTCP:LISTEN -nP >/dev/null 2>&1; then echo "ERRO: porta $PORTA ocupada (use PORTA=)"; exit 2; fi
BIN=${PODIUM_BIN:-}
if [ -z "$BIN" ]; then
  BIN=$T/podiumd
  (cd "$REPO/daemon" && go build -o "$BIN" ./cmd/podiumd) || { echo "ERRO: build do podiumd falhou"; exit 2; }
fi
j() { python3 -c "import sys,json
try: d=json.load(sys.stdin)
except Exception: d={}
print($1)" 2>/dev/null; }

"$BIN" accounts add --name smoke --provider claude --dir "$CLAUDE_DIR" >"$T/conta.log" 2>&1 || { echo "ERRO: conta: $(tail -1 "$T/conta.log")"; exit 2; }
CONTA=$("$BIN" accounts list | head -1 | cut -f1)
PODIUM_CHAT=1 "$BIN" >"$T/podiumd.log" 2>&1 & PID=$!
sleep 2
kill -0 "$PID" 2>/dev/null || { echo "ERRO: podiumd não subiu: $(tail -2 "$T/podiumd.log")"; exit 2; }
A="Authorization: Bearer $(cat "$PODIUM_DATA_DIR/token")"; U=http://127.0.0.1:$PORTA
echo "== daemon de teste em $U (pid $PID), conta $CONTA"

echo "== 1. Sessão em modo chat com o Haiku"
BODY=$(printf '{"title":"smoke-chat","area":"pessoal","agent":"claude","model":"claude-haiku-5-5","effort":"low","account":"%s","folder":"%s","mode":"chat","prompt":"Responda apenas: OK"}' "$CONTA" "$PASTA")
R=$(curl -s -H "$A" -H 'Content-Type: application/json' -H "Idempotency-Key: smoke-$$" -d "$BODY" $U/v1/sessions)
ID=$(printf '%s' "$R" | j 'd.get("id","")')
[ -n "$ID" ] && ok "sessão $ID, mode=$(printf '%s' "$R" | j 'd.get("mode","")')" || { falha "não abriu: $(printf '%s' "$R" | cut -c1-240)"; exit 1; }

SEQ=""
espera_turno() { # $1 = quantos turn_end esperar; devolve o JSON do histórico em $T/conv.json e acumula a sequência de status em $SEQ
  for _ in $(seq 1 120); do
    ST=$(curl -s -H "$A" $U/v1/sessions/$ID | j 'd.get("status","")')
    case " $SEQ " in *" $ST "*) ;; *) SEQ="$SEQ $ST";; esac
    curl -s -H "$A" "$U/v1/sessions/$ID/conversation" >"$T/conv.json"
    [ "$(j 'sum(1 for e in d.get("events",[]) if e["kind"]=="turn_end")' <"$T/conv.json")" -ge "$1" ] 2>/dev/null && return 0
    sleep 1
  done
  return 1
}
echo "== 2. Primeiro turno (prompt inicial entra como mensagem)"
if espera_turno 1; then
  ok "turn_end recebido: $(j '[e for e in d["events"] if e["kind"]=="turn_end"][-1]["turn_end"]' <"$T/conv.json")"
  j '" ".join(b.get("text","") for e in d["events"] if e["kind"]=="message" and e.get("role")=="assistant" for b in e["blocks"])' <"$T/conv.json" | grep -qi 'ok' && ok "resposta do assistente contém OK" || falha "assistente não respondeu OK"
else falha "sem turn_end em 120 s"; fi
echo "   status (por evento): $SEQ"

echo "== 3. Mensagem repetida (mesmo client_id) não envia duas vezes"
M='{"client_id":"smoke-1","text":"Responda apenas: DOIS"}'
R1=$(curl -s -H "$A" -H 'Content-Type: application/json' -d "$M" $U/v1/sessions/$ID/messages)
R2=$(curl -s -H "$A" -H 'Content-Type: application/json' -d "$M" $U/v1/sessions/$ID/messages)
[ "$(printf '%s' "$R1" | j 'd.get("duplicate")')" = False ] && [ "$(printf '%s' "$R2" | j 'd.get("duplicate")')" = True ] && ok "1º aceito, 2º duplicate" || falha "idempotência: $R1 / $R2"
SEQ=""
espera_turno 2 && ok "2º turno terminou; status:$SEQ" || falha "sem 2º turn_end"
echo "   custo por turno (turn_end.cost_usd): $(j '[round(e["turn_end"]["cost_usd"],5) for e in d["events"] if e["kind"]=="turn_end"]' <"$T/conv.json")"
[ "$(j 'sum(1 for e in d["events"] if e["kind"]=="message" and e.get("role")=="user")' <"$T/conv.json")" = 2 ] && ok "duas mensagens do dono no histórico (a repetida não entrou)" || falha "mensagens do dono != 2"

echo "== 4. Troca para terminal (retoma a conversa criada em -p no TUI) e volta"
for _ in $(seq 1 30); do [ "$(curl -s -H "$A" $U/v1/sessions/$ID | j 'd.get("status","")')" = parada ] && break; sleep 1; done
C=$(curl -s -o "$T/mode.json" -w '%{http_code}' -H "$A" -H 'Content-Type: application/json' -d '{"mode":"terminal"}' $U/v1/sessions/$ID/mode)
[ "$C" = 200 ] && ok "mode=terminal: $(j 'd.get("mode","")' <"$T/mode.json")" || falha "mode terminal: $C $(cut -c1-200 "$T/mode.json")"
OUT=""
for _ in $(seq 1 25); do
  OUT=$(curl -s -H "$A" "$U/v1/sessions/$ID/output?bytes=6000" | j 'd.get("text","")')
  printf '%s' "$OUT" | grep -qi 'DOIS' && break; sleep 1
done
TR=$(curl -s -H "$A" "$U/v1/sessions/$ID/output?source=transcript&bytes=6000" | j 'd.get("text","")')
printf '%s\n%s' "$OUT" "$TR" | grep -qi 'DOIS' && ok "o TUI abriu a conversa criada em -p (a resposta DOIS está à vista)" || falha "TUI sem a conversa. tela: $(printf '%s' "$OUT" | tail -c 300)"
C=$(curl -s -o "$T/mode.json" -w '%{http_code}' -H "$A" -H 'Content-Type: application/json' -d '{"mode":"chat"}' $U/v1/sessions/$ID/mode)
[ "$C" = 200 ] && ok "de volta ao chat" || falha "mode chat: $C $(cut -c1-200 "$T/mode.json")"

echo "== 5. Permissão: UM só item na fila (can_use_tool; o hook PermissionRequest não é registrado no chat)"
curl -s -H "$A" "$U/v1/sessions/$ID/conversation" >"$T/conv.json"
BASE=$(j 'sum(1 for e in d.get("events",[]) if e["kind"]=="turn_end")' <"$T/conv.json")
PR=$(curl -s -w ' http=%{http_code}' -H "$A" -H 'Content-Type: application/json' -d '{"client_id":"smoke-perm","text":"Use a ferramenta Bash para rodar exatamente: echo smoke-perm > perm.txt  Depois responda apenas: FEITO"}' $U/v1/sessions/$ID/messages)
echo "   envio: $PR"
ITEM=""
for _ in $(seq 1 60); do
  curl -s -H "$A" "$U/v1/queue?status=pendente" >"$T/fila.json"
  N=$(j 'len([i for i in (d if isinstance(d,list) else d.get("items",[])) if i.get("session_id")=="'$ID'"])' <"$T/fila.json")
  [ "${N:-0}" -ge 1 ] && break; sleep 1
done
sleep 3 # tempo de um segundo item (o do hook) aparecer, se ele existisse
curl -s -H "$A" "$U/v1/queue?status=pendente" >"$T/fila.json"
N=$(j 'len([i for i in (d if isinstance(d,list) else d.get("items",[])) if i.get("session_id")=="'$ID'"])' <"$T/fila.json")
ITEM=$(j '([i["id"] for i in (d if isinstance(d,list) else d.get("items",[])) if i.get("session_id")=="'$ID'"] or [""])[0]' <"$T/fila.json")
[ "$N" = 1 ] && ok "1 item na fila ($(j '[i.get("kind") for i in (d if isinstance(d,list) else d.get("items",[]))][0]' <"$T/fila.json"))" || falha "itens na fila da sessão: $N"
echo "   status enquanto espera o dono: $(curl -s -H "$A" $U/v1/sessions/$ID | j 'd.get("status","")')"
curl -s -H "$A" "$U/v1/sessions/$ID/conversation" | j '[(e["kind"], (e.get("tool") or {}).get("name"), (e.get("tool") or {}).get("status"), (e.get("error") or {}).get("message")) for e in d.get("events",[])][-8:]' | cut -c1-400
if [ -n "$ITEM" ]; then
  C=$(curl -s -o /dev/null -w '%{http_code}' -H "$A" -H 'Content-Type: application/json' -d '{"decision":"aprovar"}' $U/v1/queue/$ITEM/decide)
  C2=$(curl -s -o /dev/null -w '%{http_code}' -H "$A" -H 'Content-Type: application/json' -d '{"decision":"aprovar"}' $U/v1/queue/$ITEM/decide)
  echo "   decisão: $C; repetida: $C2"
  espera_turno $((BASE+1)) && ok "turno terminou depois da decisão" || falha "turno não terminou"
  [ -f "$PASTA/perm.txt" ] && grep -q smoke-perm "$PASTA/perm.txt" && ok "a ferramenta rodou só depois do allow (perm.txt gravado)" || falha "perm.txt não foi gravado"
fi

echo "== 6. Fork de sessão criada em -p (--fork-session): a cópia lembra da conversa"
FK=$(curl -s -H "$A" -H 'Content-Type: application/json' -d '{}' $U/v1/sessions/$ID/fork)
FID=$(printf '%s' "$FK" | j 'd.get("id","")')
if [ -z "$FID" ]; then falha "fork não abriu: $(printf '%s' "$FK" | cut -c1-240)"; else
  ok "fork $FID, mode=$(printf '%s' "$FK" | j 'd.get("mode","")')"
  curl -s -o /dev/null -H "$A" -H 'Content-Type: application/json' -d '{"client_id":"smoke-fk","text":"Qual foi a PRIMEIRA palavra que você respondeu nesta conversa? Responda só a palavra."}' $U/v1/sessions/$FID/messages
  ID_ORIG=$ID; ID=$FID; SEQ=""
  if espera_turno 1; then
    j '" ".join(b.get("text","") for e in d["events"] if e["kind"]=="message" and e.get("role")=="assistant" for b in e["blocks"])' <"$T/conv.json" | grep -qi 'ok' && ok "o fork lembra a conversa (respondeu OK)" || falha "o fork não lembrou: $(j '[b.get("text","") for e in d["events"] if e["kind"]=="message" and e.get("role")=="assistant" for b in e["blocks"]]' <"$T/conv.json")"
  else falha "fork sem turn_end"; fi
  curl -s -o /dev/null -X DELETE -H "$A" $U/v1/sessions/$FID
  ID=$ID_ORIG
fi

echo "== 7. Custo e encerramento"
echo "   custo da sessão: $(curl -s -H "$A" $U/v1/cost/sessions/$ID | cut -c1-200)"
curl -s -o /dev/null -w '   DELETE: %{http_code}\n' -X DELETE -H "$A" $U/v1/sessions/$ID
echo "--- $FALHAS falha(s)"; [ "$FALHAS" -eq 0 ]
