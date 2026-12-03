#!/usr/bin/env bash
# Plano 235: CPU e RAM do podiumd (modo real, sem sessões) por segundo, numa pasta de dados temporária e na porta 17435 (17421 costuma estar ocupada por outra executora; PODIUM_ADDR_TESTE muda).
# Nunca usa a pasta real nem o daemon do launchd. Lê as transcrições de ~/.claude e ~/.codex (só leitura) como o daemon real:
# a primeira passada do coletor de custo importa tudo; as seguintes mostram o custo em regime (uma passada a cada 60 s).
# Uso: app/bench/daemon-ocioso.sh [segundos=300] [saida.tsv]
set -euo pipefail
SEG="${1:-300}"
SAIDA="${2:-/dev/stdout}"
raiz="$(cd "$(dirname "$0")/../.." && pwd)"
dados="$(mktemp -d /tmp/pdXXXX)"
bin="$dados/podiumd"
(cd "$raiz/daemon" && go build -o "$bin" ./cmd/podiumd)
env -u PODIUM_HOOK_SOCK -u PODIUM_SESSION_ID PODIUM_DATA_DIR="$dados" PODIUM_ADDR="${PODIUM_ADDR_TESTE:-127.0.0.1:17435}" "$bin" >"$dados/log.txt" 2>&1 &
pid=$!
trap 'kill "$pid" 2>/dev/null; wait "$pid" 2>/dev/null; rm -rf "$dados"' EXIT
segundos() { ps -o time= -p "$pid" | awk -F: '{ s=0; for (i=1;i<=NF;i++) s=s*60+$i; print s }'; }
ant="$(segundos)"
printf "t\tcpu_pct\trss_mb\n" >"$SAIDA"
for ((t = 1; t <= SEG; t++)); do
  sleep 1
  kill -0 "$pid" 2>/dev/null || { echo "podiumd saiu; log:" >&2; tail -5 "$dados/log.txt" >&2; exit 1; }
  agora="$(segundos)"
  rss="$(ps -o rss= -p "$pid" | tr -d ' ')"
  awk -v t="$t" -v a="$ant" -v b="$agora" -v r="$rss" 'BEGIN { printf "%d\t%.1f\t%d\n", t, (b - a) * 100, r / 1024 }' >>"$SAIDA"
  ant="$agora"
done
