#!/usr/bin/env bash
# Mede a CPU de um podiumd de TESTE ocioso: amostra a cada 1 s por N segundos e imprime CPU·s por minuto, a média
# (% de 1 núcleo) e a maior rajada. Uso: app/bench/daemon-ocioso-pid.sh <pid> [segundos=300]
# O pid é obrigatório de propósito: nunca adivinha, para não medir (nem tocar) o daemon real.
set -euo pipefail
PID=${1:?uso: daemon-ocioso-pid.sh <pid do podiumd de teste> [segundos]}
N=${2:-300}
cpu_s() { ps -o cputime= -p "$PID" | awk -F'[:.]' '{ if (NF==3) print $1*60+$2+$3/100; else print $1*3600+$2*60+$3+$4/100 }'; }
prev=$(cpu_s); ini=$prev; janela=0; maxj=0; maxr=0
for ((i=1;i<=N;i++)); do
  sleep 1; cur=$(cpu_s)
  d=$(awk -v a="$cur" -v b="$prev" 'BEGIN{print a-b}')
  janela=$(awk -v j="$janela" -v d="$d" 'BEGIN{print j+d}')
  maxr=$(awk -v m="$maxr" -v d="$d" 'BEGIN{print (d>m)?d:m}')
  if (( i % 60 == 0 )); then
    echo "min $((i/60)): ${janela} CPU·s"
    maxj=$(awk -v m="$maxj" -v j="$janela" 'BEGIN{print (j>m)?j:m}'); janela=0
  fi
  prev=$cur
done
awk -v a="$prev" -v b="$ini" -v n="$N" -v mj="$maxj" -v mr="$maxr" 'BEGIN{printf "média: %.2f%% de 1 núcleo | maior CPU·s em 60 s: %.2f | maior CPU·s em 1 s: %.2f\n", (a-b)/n*100, mj, mr}'
