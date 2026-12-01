#!/usr/bin/env bash
# Teste do semáforo scripts/suite-pesada.sh (plano 56): fila, PID morto e prioridade.
set -uo pipefail
cd "$(dirname "$0")/.."
S="$PWD/scripts/suite-pesada.sh"
T=$(mktemp -d /tmp/psXXXXXX)
PIDS=()
cleanup() { for p in ${PIDS[@]+"${PIDS[@]}"}; do kill "$p" 2>/dev/null || true; done; rm -rf "$T"; }
trap cleanup EXIT
export PODIUM_SUITES_POLL=0.1
falhas=0
ok()  { echo "ok   - $1"; }
bad() { echo "FALHA - $1"; falhas=$((falhas+1)); }

# 1) a 3ª chamada espera a vaga (2 vagas) e roda quando uma libera
export PODIUM_SUITES_DIR="$T/a" PODIUM_SUITES_MAX=2
"$S" sleep 2 & PIDS+=($!)
"$S" sleep 2 & PIDS+=($!)
sleep 0.6
"$S" sh -c "echo rodou > '$T/c.out'" 2> "$T/c.err" & c=$!; PIDS+=($c)
sleep 0.8
if [ ! -e "$T/c.out" ] && grep -q "esperando vaga de suíte pesada (1 na fila)" "$T/c.err"; then ok "3ª chamada espera e avisa a posição"; else bad "3ª chamada deveria esperar (c.err: $(cat "$T/c.err"))"; fi
wait "$c"
[ "$(cat "$T/c.out" 2>/dev/null)" = rodou ] && ok "3ª chamada roda quando a vaga libera" || bad "3ª chamada não rodou depois da liberação"
wait

# 2) vaga de PID morto é liberada
export PODIUM_SUITES_DIR="$T/b"
mkdir -p "$T/b/vaga-1" "$T/b/vaga-2"
sh -c 'exit 0' & morto=$!; wait "$morto"
echo "$morto" > "$T/b/vaga-1/pid"; echo "$morto" > "$T/b/vaga-2/pid"
if timeout 10 "$S" sh -c "echo livre > '$T/d.out'" 2>/dev/null && [ "$(cat "$T/d.out")" = livre ]; then ok "PID morto libera a vaga"; else bad "PID morto não liberou a vaga"; fi

# 3) PODIUM_PRIORIDADE=1 passa na frente de quem chegou antes
export PODIUM_SUITES_DIR="$T/c" PODIUM_SUITES_MAX=1
"$S" sleep 1.5 & PIDS+=($!)
sleep 0.5
"$S" sh -c "echo normal >> '$T/ordem'" 2>/dev/null & PIDS+=($!)
sleep 0.4
PODIUM_PRIORIDADE=1 "$S" sh -c "echo prioritaria >> '$T/ordem'" 2>/dev/null & PIDS+=($!)
wait
if [ "$(tr '\n' ' ' < "$T/ordem")" = "prioritaria normal " ]; then ok "prioridade 1 passa na frente"; else bad "ordem errada: $(tr '\n' ' ' < "$T/ordem")"; fi

# 4) código de saída do comando é repassado
export PODIUM_SUITES_DIR="$T/d" PODIUM_SUITES_MAX=2
"$S" sh -c 'exit 7' 2>/dev/null; [ $? -eq 7 ] && ok "repassa o código de saída" || bad "não repassou o código de saída"

[ "$falhas" -eq 0 ] && echo "suite-pesada_test: tudo verde" || { echo "suite-pesada_test: $falhas falha(s)"; exit 1; }
