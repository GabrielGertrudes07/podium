#!/usr/bin/env bash
# Mede o caminho do terminal do Podium (plano 24): daemon (PTY→assinante, scrollback) e renderer (xterm).
# Não é parte do preflight (depende do Google Chrome e da carga da máquina). Rode com a máquina o mais
# calma possível e leia junto o "controle vazio": se a página sem terminal já tem poucos fps, a lentidão
# é da máquina, não do app. Use a trava de pesados: until mkdir /tmp/podium-pesado.lock ...
#   scripts/medir-terminal.sh [mensagens] [repetições]
set -euo pipefail
cd "$(dirname "$0")/.."
msgs="${1:-600}"
reps="${2:-3}"
echo "== carga: $(uptime | sed 's/.*load averages*: //')  núcleos: $(sysctl -n hw.ncpu 2>/dev/null || nproc)"
echo "== daemon: eco tecla→PTY→assinante (us/eco) e scrollback (ns/op)"
(cd daemon && go test -run '^$' -bench 'Eco|Ring' -benchtime=2000x -count=2 ./internal/session | grep Benchmark)
echo "== renderer: vazio = controle sem xterm; solto = um term.write por mensagem; quadro = um por quadro (o que o app faz)"
(cd app && node bench/terminal-render.mjs --cpu=1 --reps="$reps" --mensagens="$msgs" --modos=vazio,solto,quadro,replay)
