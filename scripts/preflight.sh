#!/usr/bin/env bash
# Verificação de merge: formatação, vet, testes e build do daemon.
# O cliente (app/) roda testes e build; o e2e (Electron real contra o podiumd --fake) roda se o binário do electron estiver instalado.
#
# Honestidade do portão (plano 56): etapa pulada deixa o resultado PARCIAL e a saída é 3 ("preflight PARCIAL: <etapas>").
# SEM_E2E=1 pula o e2e de propósito: sai 0, mas o arquivo continua "parcial".
# Ao fim grava .podium/preflight.json (fora do git): {"sha","sujo","inicio","fim","resultado":"completo|parcial|falhou","etapas":[{"nome","ok","pulada","segundos"}]}
# (formato lido pelo plano 58: não mude sem avisar). PODIUM_ELECTRON_DIST aponta a pasta do binário do Electron (padrão app/node_modules/electron/dist).
# go test e vitest completos passam por scripts/suite-pesada.sh (2 vagas); PODIUM_PRIORIDADE=1 (integradora) passa na frente.
set -uo pipefail
RAIZ="$(cd "$(dirname "$0")/.." && pwd)"
cd "$RAIZ/daemon"

SAIDA_JSON="$RAIZ/.podium/preflight.json"
SHA="$(git -C "$RAIZ" rev-parse HEAD 2>/dev/null || echo desconhecido)"
SUJO=false
INICIO="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
ETAPAS_JSON=""
PULADAS=""
PULO_INTENCIONAL=0
RESULTADO=""

json_etapa() { # nome ok pulada segundos
  local item
  item=$(printf '{"nome":"%s","ok":%s,"pulada":%s,"segundos":%s}' "$1" "$2" "$3" "$4")
  ETAPAS_JSON="${ETAPAS_JSON:+$ETAPAS_JSON,}$item"
}
gravar() {
  [ -n "$RESULTADO" ] || RESULTADO=falhou
  # árvore suja (fora de .podium/): o resultado não corresponde ao sha; "completo" vira "parcial" e sujo=true (plano 56b)
  if [ -n "$(git -C "$RAIZ" status --porcelain -- . ':!.podium' 2>/dev/null)" ]; then
    SUJO=true
    if [ "$RESULTADO" = completo ]; then
      RESULTADO=parcial
      echo "preflight: árvore com alterações não commitadas; resultado gravado como parcial (sujo=true)" >&2
    fi
  fi
  mkdir -p "$RAIZ/.podium"
  printf '{"sha":"%s","sujo":%s,"inicio":"%s","fim":"%s","resultado":"%s","etapas":[%s]}\n' \
    "$SHA" "$SUJO" "$INICIO" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$RESULTADO" "$ETAPAS_JSON" > "$SAIDA_JSON"
}
trap gravar EXIT

# etapa "<nome>" <comando…>: roda, mede e registra; falha encerra com saída 1 (o trap grava "falhou").
etapa() {
  local nome="$1"; shift
  echo "== $nome"
  local t0=$SECONDS
  if "$@"; then
    json_etapa "$nome" true false $((SECONDS - t0))
  else
    json_etapa "$nome" false false $((SECONDS - t0))
    echo "preflight FALHOU na etapa: $nome" >&2
    RESULTADO=falhou
    exit 1
  fi
}
pular() { # nome motivo [intencional]
  echo "== $1 PULADO ($2)"
  json_etapa "$1" true true 0
  PULADAS="${PULADAS:+$PULADAS, }$1"
  [ "${3:-}" = intencional ] && PULO_INTENCIONAL=1
  return 0
}

verificar_gofmt() {
  local bad
  bad=$(gofmt -l .)
  if [ -n "$bad" ]; then echo "Arquivos sem gofmt:"; echo "$bad"; return 1; fi
}
verificar_contrato_gerado() { # plano 71: docs/types.ts e a tabela de rotas do docs/API.md são gerados de daemon/internal/api
  local tmp rc=0 f; tmp="$(mktemp -d /tmp/pfcontratoXXXXXX)"
  if ! go run ./cmd/gerar-contrato -api internal/api -docs ../docs -saida "$tmp"; then rm -rf "$tmp"; return 1; fi
  for f in types.ts API.md; do
    if ! cmp -s "$tmp/$f" "../docs/$f"; then
      echo "docs/$f difere do gerado a partir de api/types.go e api.Rotas: rode go generate ./internal/api (na pasta daemon) e faça commit" >&2
      diff -u "../docs/$f" "$tmp/$f" | head -40 >&2
      rc=1
    fi
  done
  rm -rf "$tmp"
  return $rc
}
quarentena_e2e() { # roda o playwright com relatório JSON e confere a quarentena
  local rel; rel="$(mktemp /tmp/pfpwXXXXXX)"
  local rc=0
  # plano 265: o chat-celular usa o Chromium do Playwright; sem ele o e2e falha por ambiente (idempotente, sem download se já existe)
  # lote 15: o cache padrão (~/Library/Caches/ms-playwright) sumia no meio da suíte (reproduz na main limpa); pasta própria fora dele
  export PLAYWRIGHT_BROWSERS_PATH="${PLAYWRIGHT_BROWSERS_PATH:-$HOME/.cache/podium-playwright}"
  (cd "$RAIZ/app" && npx playwright install chromium >/dev/null 2>&1) || echo "aviso: playwright install chromium falhou (sem rede?)" >&2
  (cd "$RAIZ/app" && PLAYWRIGHT_JSON_OUTPUT_NAME="$rel" npx playwright test --reporter=list,json) || rc=$?
  # sempre confere o relatório (mesmo com saída 0): erro geral, spec que não carrega ou 0 testes executados = falha
  if node "$RAIZ/scripts/lib/e2e-quarentena.mjs" "$rel" "$RAIZ/scripts/e2e-quarentena.txt" "$rc"; then rm -f "$rel"; return 0; fi
  rm -f "$rel"; return 1
}

etapa "gofmt" verificar_gofmt
etapa "contrato gerado (plano 71)" verificar_contrato_gerado
etapa "instalador (plano 18)" ../scripts/testar-instalador.sh
etapa "instalar do zero e atualizar (plano 54)" ../scripts/testar-instalar.sh
etapa "medir orquestração (plano 94)" ../scripts/testar-medir-orquestracao.sh
etapa "semáforo e teste afetado (plano 56)" bash -c '../scripts/suite-pesada_test.sh && ../scripts/teste-afetado_test.sh && ../scripts/preflight_test.sh'


etapa "go vet" go vet ./...

etapa "go test" ../scripts/suite-pesada.sh go test -race -count=1 -timeout=40m ./...

mkdir -p ../bin
etapa "go build" go build -o ../bin/podiumd ./cmd/podiumd

if [ -f ../app/package.json ]; then
  etapa "app: instalar dependências" bash -c 'cd ../app && pnpm install --frozen-lockfile'
  etapa "app: testes (tsc + vitest)" bash -c 'cd ../app && ../scripts/suite-pesada.sh pnpm test'
  etapa "app: build" bash -c 'cd ../app && pnpm build'
  ELECTRON_DIST="${PODIUM_ELECTRON_DIST:-$RAIZ/app/node_modules/electron/dist}"
  if [ "${SEM_E2E:-}" = 1 ]; then
    pular "app e2e" "SEM_E2E=1, de propósito" intencional
  elif [ -d "$ELECTRON_DIST" ]; then
    etapa "app e2e (Electron + podiumd --fake)" quarentena_e2e
  else
    pular "app e2e" "binário do electron ausente em $ELECTRON_DIST: rode node node_modules/electron/install.js em app/"
  fi
else
  pular "app" "app/package.json ausente"
fi

if [ -n "$PULADAS" ]; then
  RESULTADO=parcial
  echo "preflight PARCIAL: $PULADAS"
  # SEM_E2E=1 é escolha explícita (sai 0, mas o arquivo segue "parcial"); qualquer outro pulo sai com 3
  if [ "$PULO_INTENCIONAL" = 1 ] && [ "$PULADAS" = "app e2e" ]; then exit 0; fi
  exit 3
fi
RESULTADO=completo
echo "preflight ok"
