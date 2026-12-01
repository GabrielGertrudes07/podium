#!/usr/bin/env bash
# Semáforo de suíte pesada (plano 56): no máximo PODIUM_SUITES_MAX (padrão 2) suítes pesadas ao mesmo tempo na máquina.
# Uso: scripts/suite-pesada.sh <comando…>
# Vagas: diretórios ${TMPDIR}/podium-suites/vaga-N com o arquivo "pid" do dono (PID morto libera a vaga).
# Fila: arquivos fila/<seq>-<prio>-<pid> em ordem de chegada; PODIUM_PRIORIDADE=1 (integradora) passa na frente.
# PODIUM_SUITES_DIR sobrescreve a pasta (usado nos testes).
set -uo pipefail
[ $# -ge 1 ] || { echo "uso: suite-pesada.sh <comando…>" >&2; exit 2; }
MAX="${PODIUM_SUITES_MAX:-2}"
BASE="${PODIUM_SUITES_DIR:-${TMPDIR:-/tmp}/podium-suites}"
BASE="${BASE%/}"
PRIO="${PODIUM_PRIORIDADE:-0}"; [ "$PRIO" = "1" ] || PRIO=0
POLL="${PODIUM_SUITES_POLL:-0.5}"
mkdir -p "$BASE/fila"

vivo() { kill -0 "$1" 2>/dev/null; }

# Meu lugar na fila: a ordem de chegada é um contador atômico (mkdir) para que dois processos nunca empatem.
seq_n=$(date +%s%N 2>/dev/null || true)
case "$seq_n" in ''|*N) seq_n=$(python3 -c 'import time;print(time.time_ns())');; esac
MEU="$BASE/fila/${seq_n}-$((1-PRIO))-$$"   # prioridade 1 vira "0" e ordena antes
: > "$MEU"
VAGA=""
liberar() {
  [ -n "$VAGA" ] && rm -rf "$VAGA"
  rm -f "$MEU"
}
trap 'liberar' EXIT
trap 'liberar; exit 130' INT TERM

limpar_mortos() {
  local d p f
  for d in "$BASE"/vaga-*; do
    [ -d "$d" ] || continue
    p=$(cat "$d/pid" 2>/dev/null || true)
    if [ -z "$p" ] || ! vivo "$p"; then rm -rf "$d"; fi
  done
  for f in "$BASE"/fila/*; do
    [ -e "$f" ] || continue
    p="${f##*-}"
    vivo "$p" || rm -f "$f"
  done
}

# Posição na fila: prioridade primeiro (campo 2 = 0), depois chegada (campo 1).
posicao() {
  local i=0 f
  while IFS= read -r f; do
    [ "$f" = "$(basename "$MEU")" ] && { echo "$i"; return; }
    i=$((i+1))
  done < <(ls "$BASE/fila" 2>/dev/null | awk -F- '{print $2 "-" $1 "-" $3 " " $0}' | sort | awk '{print $2}')
  echo 0
}

avisou=""
ult=""
while :; do
  limpar_mortos
  pos=$(posicao)
  ocupadas=$(ls -d "$BASE"/vaga-* 2>/dev/null | wc -l | tr -d ' ')
  if [ "$pos" -lt $((MAX - ocupadas)) ]; then
    # há vaga livre para a minha posição na fila: tento pegá-la (mkdir é atômico)
    n=1
    while [ "$n" -le "$MAX" ]; do
      if mkdir "$BASE/vaga-$n" 2>/dev/null; then
        echo "$$" > "$BASE/vaga-$n/pid"
        VAGA="$BASE/vaga-$n"
        break 2
      fi
      n=$((n+1))
    done
  fi
  if [ "$pos" != "$ult" ]; then
    echo "esperando vaga de suíte pesada ($((pos+1)) na fila)" >&2
    ult="$pos"
  fi
  sleep "$POLL"
done
rm -f "$MEU"
# o comando roda como filho (o PID da vaga é o deste script, que fica vivo até o fim)
"$@"
exit $?
