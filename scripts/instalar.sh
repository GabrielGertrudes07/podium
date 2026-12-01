#!/usr/bin/env bash
# Instala o Podium do zero num Mac (Apple Silicon ou Intel), compilando deste repositório (plano 54).
# Idempotente: pode rodar de novo (para atualizar, prefira scripts/instalar-app-mac.sh).
#
#   scripts/instalar.sh                      # instala em /Applications e liga o daemon (LaunchAgent)
#   scripts/instalar.sh --prefixo DIR        # monta o app em DIR/Podium.app em vez de /Applications
#   scripts/instalar.sh --sem-launchd        # não copia nem carrega o LaunchAgent (só gera o plist em <dados>)
#   scripts/instalar.sh --reiniciar-daemon   # se o daemon já roda, recarrega com o plist novo (mata as sessões vivas)
#   SEM_BUILD=1 scripts/instalar.sh          # usa bin/podiumd e app/dist já compilados
#
# O que faz: confere os pré-requisitos (com a mensagem do que instalar), compila o daemon e o cliente, monta o Podium.app
# a partir do Electron baixado pelo pnpm, instala o daemon em ~/Library/Application Support/Podium/bin e liga o
# LaunchAgent com um PATH que acha o `claude`/`codex`. Variáveis: PODIUM_BUNDLE_ID (padrão io.github.podium.app),
# PODIUM_APP (caminho do .app), PODIUM_DADOS (pasta de dados), PODIUM_ADDR (endereço do daemon, só para o teste de saúde).
set -euo pipefail

raiz="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck source=lib/instalacao.sh
. "$raiz/scripts/lib/instalacao.sh"

prefixo=""; sem_launchd=0; reiniciar=0
while [ $# -gt 0 ]; do
  case "$1" in
    --prefixo) [ $# -ge 2 ] || pi_erro "--prefixo precisa de uma pasta."; prefixo="$2"; shift 2 ;;
    --sem-launchd) sem_launchd=1; shift ;;
    --reiniciar-daemon) reiniciar=1; shift ;;
    -h|--help) sed -n '2,15p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) pi_erro "argumento desconhecido: $1 (use --prefixo DIR, --sem-launchd, --reiniciar-daemon)." ;;
  esac
done

[ "$(uname -s)" = "Darwin" ] || pi_erro "o Podium só roda no macOS."

# --- pré-requisitos ---------------------------------------------------------------------------------------------
if ! xcode-select -p >/dev/null 2>&1; then
  pi_erro "faltam as Ferramentas de Linha de Comando da Apple (o git do Mac sem elas é só um atalho). Rode: xcode-select --install, espere terminar e rode este script de novo."
fi
git --version >/dev/null 2>&1 || pi_erro "o git não funciona. Rode: xcode-select --install"
for c in codesign plutil ditto rsync; do command -v "$c" >/dev/null 2>&1 || pi_erro "falta o comando $c (faz parte do macOS): a instalação do sistema está incompleta."; done
[ -x /usr/libexec/PlistBuddy ] || pi_erro "falta /usr/libexec/PlistBuddy (faz parte do macOS)."

if [ "${SEM_BUILD:-0}" != "1" ]; then
  go_min="$(awk '$1=="go"{print $2; exit}' "$raiz/daemon/go.mod")"
  command -v go >/dev/null 2>&1 || pi_erro "falta o Go (versão $go_min ou mais nova). Instale com: brew install go (ou https://go.dev/dl/) e rode de novo."
  go_atual="$(go env GOVERSION 2>/dev/null | sed 's/^go//')"
  pi_versao_ge "$go_atual" "$go_min" || pi_erro "o Go instalado é $go_atual e o Podium pede $go_min ou mais novo. Atualize: brew upgrade go (ou https://go.dev/dl/)."

  node_min="$(node -p "require('$raiz/app/package.json').engines.node.replace(/[^0-9.]/g,'')" 2>/dev/null || echo 22.12)"
  command -v node >/dev/null 2>&1 || pi_erro "falta o Node (versão $node_min ou mais nova). Instale com: brew install node (ou https://nodejs.org) e rode de novo."
  pi_versao_ge "$(node -p process.version)" "$node_min" || pi_erro "o Node instalado é $(node -p process.version) e o Podium pede $node_min ou mais novo. Atualize: brew upgrade node."
  if [ "$(node -p process.arch)" = "x64" ] && [ "$(uname -m)" = "arm64" ]; then
    echo "AVISO: este Node roda em modo Rosetta (x64) num Mac Apple Silicon; o Electron baixado seria o de Intel. Instale o Node nativo (brew install node)." >&2
  fi
  if ! command -v pnpm >/dev/null 2>&1; then
    if command -v corepack >/dev/null 2>&1; then
      echo "== ativando o pnpm via corepack (a versão vem do packageManager de app/package.json)"
      corepack enable >/dev/null 2>&1 || corepack enable --install-directory "$HOME/.local/bin" >/dev/null 2>&1 \
        || pi_erro "não consegui ativar o pnpm via corepack. Rode: sudo corepack enable (ou npm install -g pnpm) e rode de novo."
    else
      pi_erro "falta o pnpm. Instale com: brew install pnpm (ou npm install -g pnpm, ou corepack enable) e rode de novo."
    fi
    command -v pnpm >/dev/null 2>&1 || pi_erro "o pnpm continua indisponível no PATH. Abra um terminal novo e rode de novo."
  fi
fi

# --- destinos ---------------------------------------------------------------------------------------------------
if [ -n "${PODIUM_APP:-}" ]; then
  app_destino="$PODIUM_APP"
elif [ -n "$prefixo" ]; then
  app_destino="$prefixo/Podium.app"
elif [ -w /Applications ]; then
  app_destino="/Applications/Podium.app"
else
  app_destino="$HOME/Applications/Podium.app"
  echo "AVISO: sem permissão em /Applications; instalando em $app_destino (o Spotlight pode não indexar essa pasta)." >&2
fi
dados="${PODIUM_DADOS:-$HOME/Library/Application Support/Podium}"
bundle_id="$(pi_bundle_id "$app_destino")"
agentes="$HOME/Library/LaunchAgents"

if [ "${SEM_BUILD:-0}" != "1" ]; then pi_compilar "$raiz"; else pi_conferir_binario "$raiz"; fi

echo "== criando a pasta de dados ($dados)"
mkdir -p "$dados"; chmod 700 "$dados"

echo "== montando o app em $app_destino (id $bundle_id)"
pi_montar_app "$raiz" "$app_destino" "$bundle_id" "$dados/backup-app"

echo "== instalando o daemon em $dados/bin"
pi_instalar_daemon "$raiz" "$dados" "$bundle_id"
pi_instalar_web "$raiz" "$dados"

# --- LaunchAgent ------------------------------------------------------------------------------------------------
# O PATH do shell de agora vai para o plist (o `podiumd install` soma ~/.local/bin, ~/.npm-global/bin, ~/.bun/bin,
# /opt/homebrew/bin, /usr/local/bin e o padrão do sistema).
plist_gerado="$dados/$PODIUM_LABEL.plist"
echo "== gerando o LaunchAgent"
"$dados/bin/podiumd" install --out "$plist_gerado" >/dev/null
plist_final="$agentes/$PODIUM_LABEL.plist"
dominio="gui/$(id -u)"
if [ "$sem_launchd" = "1" ]; then
  echo "== --sem-launchd: plist gerado em $plist_gerado (nada copiado nem carregado)"
else
  mkdir -p "$agentes"
  carregado=0
  launchctl print "$dominio/$PODIUM_LABEL" >/dev/null 2>&1 && carregado=1
  cp "$plist_gerado" "$plist_final"
  if [ "$carregado" = "0" ]; then
    echo "== carregando o LaunchAgent"
    launchctl bootstrap "$dominio" "$plist_final" || pi_erro "o launchctl não carregou o LaunchAgent. Veja: launchctl print $dominio/$PODIUM_LABEL"
  elif [ "$reiniciar" = "1" ]; then
    echo "== recarregando o LaunchAgent (as sessões vivas serão retomadas com resume)"
    pi_reiniciar_daemon "$plist_final" "${PODIUM_ADDR:-127.0.0.1:7420}"
  else
    echo "== o daemon já está carregado e NÃO foi reiniciado (reiniciar mata as sessões vivas). O plist novo vale no próximo reinício; para aplicar agora: scripts/instalar.sh --reiniciar-daemon"
  fi
  addr="${PODIUM_ADDR:-127.0.0.1:7420}"
  if pi_aguardar_saude "$addr"; then echo "== daemon respondendo em http://$addr/healthz"
  else echo "AVISO: o daemon não respondeu em http://$addr/healthz em 15 s. Veja ~/Library/Logs/Podium/podiumd.log" >&2; fi
fi

# --- avisos finais ----------------------------------------------------------------------------------------------
if ! PATH="$HOME/.local/bin:$HOME/.npm-global/bin:$HOME/.bun/bin:/opt/homebrew/bin:/usr/local/bin:$PATH" command -v claude >/dev/null 2>&1; then
  echo "AVISO: o Claude Code (comando claude) não foi encontrado. Instale (https://claude.com/claude-code) e faça login com: claude /login" >&2
fi
echo
echo "Podium instalado: $app_destino"
echo "Abra pelo Spotlight ou: open \"$app_destino\""
echo "Se o macOS disser que o app 'não pode ser aberto': xattr -dr com.apple.quarantine \"$app_destino\" (ou Ajustes > Privacidade e Segurança > Abrir mesmo assim)."
