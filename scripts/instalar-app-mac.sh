#!/usr/bin/env bash
# ATUALIZA o Podium já instalado no Mac com o código deste repositório (plano 12; desde o plano 54 usa a mesma montagem do
# scripts/instalar.sh, que é quem instala do zero). Idempotente: o resultado é sempre o mesmo para o mesmo código.
#
#   scripts/instalar-app-mac.sh                      # compila daemon e cliente e atualiza
#   SEM_BUILD=1 scripts/instalar-app-mac.sh          # só copia o que já está em bin/podiumd e app/dist
#   scripts/instalar-app-mac.sh --reiniciar-daemon   # também reinicia o daemon (decisão do dono, ver abaixo)
#   scripts/instalar-app-mac.sh --so-cliente         # só o cliente (app/dist) no app instalado e no PWA; daemon e Electron intactos (plano 78)
#
# O que faz:
#   1. compila bin/podiumd e app/dist (a menos que SEM_BUILD=1; instala as dependências do app e baixa o Electron se faltar);
#   2. remonta o app a partir de app/node_modules/electron/dist/Electron.app (scripts/lib/instalacao.sh), com o MESMO
#      CFBundleIdentifier do app instalado (ou PODIUM_BUNDLE_ID): trocar o id perderia permissões e atalhos do macOS;
#      o app anterior fica em <dados>/backup-app/Podium-app-anterior (um só, o último);
#   3. instala o daemon em ~/Library/Application Support/Podium/bin/podiumd (assinado ad hoc, troca atômica) e o cliente web;
#   4. roda mdimport no app (o Spotlight indexa /Applications; ~/Applications não, neste Mac);
#   5. SÓ com --reiniciar-daemon, reinicia o serviço (plist novo + bootout/bootstrap, como o instalar.sh).
#
# --so-cliente (plano 78, via rápida de PR só de app): compila só o cliente (pnpm install + build, sem Go nem Electron; SEM_BUILD=1 usa o
# app/dist que já existe), troca Resources/app/dist do app instalado (o Electron lê o disco a cada pedido; o plano 77 mostra "Atualizar
# agora"), reassina o bundle com o mesmo id e copia o cliente web. NÃO copia o daemon, NÃO remonta o app, NÃO toca no launchd nem em
# app/electron: por isso a via rápida só aceita PR que mexe em app/src. Não combina com --reiniciar-daemon.
#
# PODIUM_APP sobrescreve o caminho do .app; PODIUM_DADOS, a pasta de dados.
#
# Plano 18: reiniciar o daemon mata os processos `claude`/`codex` de todas as sessões vivas (voltam com resume,
# mas o turno em andamento se perde). Por isso o reinício é decisão do dono: sem a flag, o script copia o daemon
# novo, avisa quantas sessões vivas seriam afetadas e termina; o daemon novo só vale no próximo reinício.
#
# O que NÃO faz: não mexe no LaunchAgent, não cria o app nem a pasta de dados (para instalar do zero: scripts/instalar.sh),
# não apaga nada em ~/Library/Application Support/Podium (o token e o banco ficam onde estão).
set -euo pipefail

reiniciar=0
so_cliente=0
for a in "$@"; do
  case "$a" in
    --reiniciar-daemon) reiniciar=1 ;;
    --so-cliente) so_cliente=1 ;;
    *) echo "Argumento desconhecido: $a (opções: --reiniciar-daemon, --so-cliente)." >&2; exit 2 ;;
  esac
done
if [ "$so_cliente" = "1" ] && [ "$reiniciar" = "1" ]; then
  echo "--so-cliente não combina com --reiniciar-daemon: o modo só do cliente nunca toca no daemon." >&2; exit 2
fi

raiz="$(cd "$(dirname "$0")/.." && pwd)"
app_instalado="${PODIUM_APP:-/Applications/Podium.app}"
dados="${PODIUM_DADOS:-$HOME/Library/Application Support/Podium}"
servico="com.podium.podiumd"

[ "$(uname -s)" = "Darwin" ] || { echo "Este script é só para macOS." >&2; exit 1; }
[ -d "$app_instalado/Contents/Resources" ] || { echo "Podium.app não encontrado em $app_instalado." >&2; exit 1; }
if [ -z "${PODIUM_APP:-}" ] && [ -d "$HOME/Applications/Podium.app" ]; then
  echo "AVISO: existe também $HOME/Applications/Podium.app (instalação antiga). Este script atualiza só $app_instalado; remova a cópia antiga para não ter dois Podium." >&2
fi
[ -d "$dados" ] || { echo "Pasta de dados não encontrada: $dados (não vou criá-la: ela guarda token e banco)." >&2; exit 1; }

raiz_lib="$raiz/scripts/lib/instalacao.sh"
# shellcheck source=lib/instalacao.sh
. "$raiz_lib"

if [ "$so_cliente" = "1" ]; then
  if [ "${SEM_BUILD:-0}" != "1" ]; then
    command -v pnpm >/dev/null 2>&1 || pi_erro "falta o pnpm: rode scripts/instalar.sh, que confere os pré-requisitos."
    pi_compilar_cliente "$raiz"
  fi
  bundle_id="$(pi_bundle_id "$app_instalado")"
  echo "== instalando só o cliente em $app_instalado (id $bundle_id); daemon e Electron intactos"
  pi_instalar_cliente "$raiz" "$app_instalado" "$bundle_id"
  echo "== copiando o cliente web (PWA) para $dados/web"
  pi_instalar_web "$raiz" "$dados"
  echo "instalado só o cliente: $(cat "$raiz/app/dist/version.json" 2>/dev/null | tr -d '\n ' | cut -c1-80) — daemon NÃO tocado; o app mostra \"Atualizar agora\"."
  exit 0
fi

if [ "${SEM_BUILD:-0}" != "1" ]; then
  command -v go >/dev/null 2>&1 || pi_erro "falta o Go: rode scripts/instalar.sh, que confere os pré-requisitos."
  command -v pnpm >/dev/null 2>&1 || pi_erro "falta o pnpm: rode scripts/instalar.sh, que confere os pré-requisitos."
  pi_compilar "$raiz"
else
  pi_conferir_binario "$raiz"
fi

bundle_id="$(pi_bundle_id "$app_instalado")"
echo "== remontando o app em $app_instalado (id $bundle_id)"
pi_montar_app "$raiz" "$app_instalado" "$bundle_id" "$dados/backup-app"

echo "== instalando o daemon em $dados/bin"
pi_instalar_daemon "$raiz" "$dados" "$bundle_id"
# Plano 09: o mesmo build serve o cliente web (PWA do celular). O daemon lê esta pasta (PODIUM_WEB_DIR, padrão <dados>/web);
# copiar não reinicia nada: o daemon só passa a servir a pasta se ela já existia quando ele subiu.
echo "== copiando o cliente web (PWA) para $dados/web"
pi_instalar_web "$raiz" "$dados"

echo "== indexando no Spotlight (mdimport)"
mdimport "$app_instalado" || echo "AVISO: mdimport falhou (o app foi instalado mesmo assim)." >&2

# Sessões vivas = sem ended_at no banco (leitura apenas; só o daemon escreve).
vivas="?"
if command -v sqlite3 >/dev/null 2>&1 && [ -f "$dados/mesa.db" ]; then
  vivas="$(sqlite3 -readonly "$dados/mesa.db" 'SELECT COUNT(*) FROM session WHERE ended_at IS NULL' 2>/dev/null || echo '?')"
fi

if [ "$reiniciar" = "1" ]; then
  echo "== reiniciando o daemon ($servico): $vivas sessão(ões) viva(s) serão retomadas com resume"
  # sem kickstart -k: ele reaproveita o ambiente do job carregado (sem PODIUM_SOB_LAUNCHD); bootout+bootstrap lê o plist novo
  pi_gerar_plist "$dados" "$HOME/Library/LaunchAgents/$PODIUM_LABEL.plist"
  pi_reiniciar_daemon "$HOME/Library/LaunchAgents/$PODIUM_LABEL.plist" "${PODIUM_ADDR:-127.0.0.1:7420}"
else
  echo "== daemon NÃO reiniciado: $vivas sessão(ões) viva(s) perderiam o turno em andamento. O daemon novo só vale após reiniciar; quando o dono decidir: scripts/instalar-app-mac.sh --reiniciar-daemon"
fi

echo "instalado: $(shasum -a 256 "$dados/bin/podiumd" | cut -c1-12) (daemon) — abra o Podium.app de novo para carregar o cliente novo."
