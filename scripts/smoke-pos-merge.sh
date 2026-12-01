#!/usr/bin/env bash
# Smoke pós-merge (plano 93, item D): depois de instalar o app SEM reiniciar o daemon real, prova que o binário instalado sobe e
# responde. Sobe esse binário em modo --fake, em porta livre e PODIUM_DATA_DIR temporário (nunca a pasta real do dono, nunca a 7420,
# nunca o daemon real) e imprime OK/FALHA por checagem. Não reinicia nada; só mata o PID que ele mesmo criou (nunca pkill).
#
# Uso: scripts/smoke-pos-merge.sh
# Variáveis: PODIUM_BIN   binário a testar (padrão: <dados>/bin/podiumd, o que o instalador copia; sem ele, compila do repositório)
#            PODIUM_DADOS só para achar o binário instalado (padrão ~/Library/Application Support/Podium); nada é gravado lá
#            ESPERADA     versão que o healthz deve informar (padrão: qualquer versão não vazia)
#            PORTA        porta do daemon de teste (padrão: uma livre)
# Saída: uma linha OK/FALHA por checagem; código 0 só com tudo OK (2 = não consegui montar o teste).
set -uo pipefail
REPO=$(cd "$(dirname "$0")/.." && pwd)
DADOS=${PODIUM_DADOS:-$HOME/Library/Application Support/Podium}
T=$(mktemp -d "${TMPDIR:-/tmp}/podium-smoke-pm.XXXXXX")
PID=""
limpa() { [ -n "$PID" ] && { kill "$PID" 2>/dev/null; wait "$PID" 2>/dev/null; }; rm -rf "$T"; }   # só o PID salvo
trap limpa EXIT
FALHAS=0
ok()    { echo "OK    $1"; }
falha() { echo "FALHA $1"; FALHAS=$((FALHAS+1)); }
j() { python3 -c "import sys,json
try: d=json.load(sys.stdin)
except Exception: d={}
print($1)" 2>/dev/null; }

# o daemon de teste NUNCA usa a pasta real: tudo em $T (a variável do ambiente é sobrescrita de propósito)
export PODIUM_DATA_DIR=$T/data
mkdir -p "$PODIUM_DATA_DIR"
case "$PODIUM_DATA_DIR" in "$DADOS"*) echo "ERRO: a pasta de teste caiu dentro da pasta real"; exit 2;; esac

BIN=${PODIUM_BIN:-$DADOS/bin/podiumd}
ORIGEM="binário instalado"
if [ ! -x "$BIN" ]; then
  [ -n "${PODIUM_BIN:-}" ] && { echo "ERRO: PODIUM_BIN=$BIN não é executável"; exit 2; }
  BIN=$T/podiumd; ORIGEM="compilado do repositório (não há binário instalado em $DADOS/bin)"
  (cd "$REPO/daemon" && go build -o "$BIN" ./cmd/podiumd) || { echo "ERRO: build do podiumd falhou"; exit 2; }
fi
PORTA=${PORTA:-$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')}
if lsof -iTCP:"$PORTA" -sTCP:LISTEN -nP >/dev/null 2>&1; then echo "ERRO: porta $PORTA ocupada (use PORTA=)"; exit 2; fi
export PODIUM_ADDR=127.0.0.1:$PORTA
U=http://127.0.0.1:$PORTA
echo "== $ORIGEM: $BIN"
echo "== daemon fake de teste em $U (dados em $PODIUM_DATA_DIR)"

"$BIN" --fake >"$T/podiumd.log" 2>&1 & PID=$!
for _ in $(seq 1 50); do curl -sf "$U/healthz" >/dev/null 2>&1 && break; kill -0 "$PID" 2>/dev/null || break; sleep 0.2; done
if ! kill -0 "$PID" 2>/dev/null; then falha "o binário não subiu: $(tail -2 "$T/podiumd.log" | tr '\n' ' ')"; echo "== resultado: $FALHAS falha(s)"; exit 1; fi

echo "== 1. Saúde e versão"
H=$(curl -s "$U/healthz")
[ "$(printf '%s' "$H" | j 'd.get("status","")')" = ok ] && ok "GET /healthz = ok" || falha "GET /healthz: $(printf '%s' "$H" | cut -c1-200)"
V=$(printf '%s' "$H" | j 'd.get("version","")')
if [ -z "$V" ]; then falha "versão vazia no healthz"
elif [ -n "${ESPERADA:-}" ] && [ "$V" != "$ESPERADA" ]; then falha "versão $V, esperada $ESPERADA"
else ok "versão informada: $V"; fi

A="Authorization: Bearer $(cat "$PODIUM_DATA_DIR/fake/token" 2>/dev/null)"
echo "== 2. Rotas novas do plano 93 (prova que o binário é desta versão)"
S=$(curl -s -H "$A" "$U/v1/status")
if [ "$(printf '%s' "$S" | j '"restart_pending" in d and "restart_blocked" in d and "idle_minutes" in d')" = True ]; then ok "GET /v1/status com restart_pending, restart_blocked e idle_minutes"; else falha "GET /v1/status: $(printf '%s' "$S" | cut -c1-200)"; fi
[ "$(printf '%s' "$S" | j 'd.get("version","")')" = "$V" ] && ok "a versão do /v1/status bate com a do healthz" || falha "versão do /v1/status difere da do healthz"
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H "$A" "$U/v1/daemon/restart")
[ "$CODE" = 409 ] && ok "POST /v1/daemon/restart sem versão nova = 409 (nada foi reiniciado)" || falha "POST /v1/daemon/restart = $CODE (esperado 409)"

echo "== 3. Sessão de chat fake: cria e encerra"
BODY=$(printf '{"title":"smoke-pos-merge","area":"pessoal","agent":"claude","model":"claude-haiku-5-5","effort":"low","account":"pessoal","folder":"%s","mode":"chat","prompt":"ok"}' "$T")
R=$(curl -s -H "$A" -H 'Content-Type: application/json' -H "Idempotency-Key: smoke-pm-$$" -d "$BODY" "$U/v1/sessions")
ID=$(printf '%s' "$R" | j 'd.get("id","")')
if [ -n "$ID" ] && [ "$(printf '%s' "$R" | j 'd.get("mode","")')" = chat ]; then ok "sessão $ID criada em modo chat"; else falha "não criou a sessão de chat: $(printf '%s' "$R" | cut -c1-240)"; fi
if [ -n "$ID" ]; then
  CODE=$(curl -s -o /dev/null -w '%{http_code}' -X DELETE -H "$A" "$U/v1/sessions/$ID")
  [ "$CODE" = 204 ] && ok "DELETE da sessão = 204" || falha "DELETE da sessão = $CODE"
  [ "$(curl -s -H "$A" "$U/v1/sessions/$ID" | j 'd.get("status","")')" = encerrada ] && ok "sessão encerrada" || falha "a sessão não ficou encerrada"
fi

echo "== resultado: $([ "$FALHAS" = 0 ] && echo 'tudo OK' || echo "$FALHAS falha(s)")"
[ "$FALHAS" = 0 ]
