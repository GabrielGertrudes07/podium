#!/usr/bin/env bash
# Prova do instalador (plano 54): roda scripts/instalar.sh e scripts/instalar-app-mac.sh de verdade, mas num HOME e num
# prefixo temporários, com um Electron.app de mentira (sem rede) e launchctl falso (nada é carregado no launchd de verdade).
# Usa o codesign e o PlistBuddy reais e o podiumd real (compilado aqui) para gerar o plist do LaunchAgent.
set -euo pipefail
raiz="$(cd "$(dirname "$0")/.." && pwd)"
[ "$(uname -s)" = "Darwin" ] || { echo "testar-instalar.sh: só no macOS (pulado)."; exit 0; }
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
falha() { echo "FALHOU: $1" >&2; exit 1; }
# assinatura_tem CAMINHO TRECHO: `codesign -dv` escreve no stderr; capturar antes evita o SIGPIPE do grep -q com pipefail
assinatura_tem() { local o; o="$(codesign -dv "$1" 2>&1)"; case "$o" in *"$2"*) return 0 ;; *) return 1 ;; esac; }
# shellcheck source=lib/esqueleto-electron.sh
. "$raiz/scripts/lib/esqueleto-electron.sh"

esqueleto_repo "$raiz" "$tmp/repo"
(cd "$raiz/daemon" && go build -o "$tmp/repo/bin/podiumd" ./cmd/podiumd)
mkdir -p "$tmp/home" "$tmp/fake" "$tmp/apps"
printf '#!/bin/sh\necho "launchctl $*" >> "%s/chamadas"\nexit 1\n' "$tmp" > "$tmp/fake/launchctl"; chmod +x "$tmp/fake/launchctl"
printf '#!/bin/sh\nexit 0\n' > "$tmp/fake/mdimport"; chmod +x "$tmp/fake/mdimport"
: > "$tmp/chamadas"
rodar() { HOME="$tmp/home" PATH="$tmp/fake:$HOME_PATH_SHELL" SEM_BUILD=1 "$@"; }
HOME_PATH_SHELL="/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin:/usr/local/bin"

app="$tmp/apps/Podium.app"
dados="$tmp/home/Library/Application Support/Podium"

# 1. instalação do zero, sem launchd
rodar bash "$tmp/repo/scripts/instalar.sh" --prefixo "$tmp/apps" --sem-launchd >"$tmp/saida1" 2>&1 || { cat "$tmp/saida1"; falha "instalar.sh falhou"; }
pl="$app/Contents/Info.plist"
[ "$(plutil -extract CFBundleIdentifier raw "$pl")" = "io.github.podium.app" ] || falha "CFBundleIdentifier padrão errado"
[ "$(plutil -extract CFBundleExecutable raw "$pl")" = "Podium" ] || falha "CFBundleExecutable errado"
[ -x "$app/Contents/MacOS/Podium" ] || falha "executável Podium ausente"
[ ! -e "$app/Contents/MacOS/Electron" ] || falha "sobrou o executável Electron"
[ "$(plutil -extract CFBundleIconFile raw "$pl")" = "Podium" ] && [ -f "$app/Contents/Resources/Podium.icns" ] || falha "ícone não configurado"
for k in NSCameraUsageDescription NSBluetoothAlwaysUsageDescription NSBluetoothPeripheralUsageDescription NSAudioCaptureUsageDescription ElectronAsarIntegrity; do
  plutil -extract "$k" raw "$pl" >/dev/null 2>&1 && falha "Info.plist ainda tem $k"
done
# plano 88 (G): o microfone fica (só o ditado do compositor o usa), com o texto do pedido em português
plutil -extract NSMicrophoneUsageDescription raw "$pl" 2>/dev/null | grep -q 'botão de ditado' || falha "Info.plist sem o texto de NSMicrophoneUsageDescription do ditado"
[ "$(plutil -extract CFBundleShortVersionString raw "$pl")" = "$(node -p "require('$raiz/app/package.json').version")" ] || falha "versão do app não vem de app/package.json"
[ -f "$app/Contents/Resources/app/electron/main.cjs" ] && [ -f "$app/Contents/Resources/app/dist/index.html" ] || falha "cliente não copiado para Resources/app"
grep -q '"main": "electron/main.cjs"' "$app/Contents/Resources/app/package.json" || falha "package.json do app sem main"
assinatura_tem "$app" 'Identifier=io.github.podium.app' || falha "app sem identificador de assinatura estável"
assinatura_tem "$dados/bin/podiumd" 'Identifier=io.github.podium.app.podiumd' || falha "daemon sem identificador de assinatura estável"
codesign --verify "$app" 2>/dev/null || falha "assinatura do app não verifica"
[ "$(stat -f %Lp "$dados")" = "700" ] || falha "pasta de dados deveria ser 700"
[ -f "$dados/web/index.html" ] || falha "cliente web não copiado"
plist="$dados/com.podium.podiumd.plist"
[ -f "$plist" ] || falha "plist do LaunchAgent não gerado"
for d in ".local/bin" ".npm-global/bin" ".bun/bin" "/opt/homebrew/bin" "/usr/local/bin"; do
  grep -q "$d" "$plist" || falha "PATH do LaunchAgent sem $d"
done
plutil -lint "$plist" >/dev/null || falha "plist do LaunchAgent inválido"
[ ! -e "$tmp/home/Library/LaunchAgents/com.podium.podiumd.plist" ] || falha "--sem-launchd copiou o plist para LaunchAgents"
grep -q 'bootstrap' "$tmp/chamadas" && falha "--sem-launchd chamou launchctl bootstrap"

# 2. idempotência: roda de novo, mesmo resultado, app anterior guardado
rodar bash "$tmp/repo/scripts/instalar.sh" --prefixo "$tmp/apps" --sem-launchd >"$tmp/saida2" 2>&1 || { cat "$tmp/saida2"; falha "segunda execução do instalar.sh falhou"; }
[ "$(plutil -extract CFBundleIdentifier raw "$pl")" = "io.github.podium.app" ] || falha "id mudou na segunda execução"
[ -d "$dados/backup-app/Podium-app-anterior" ] || falha "app anterior não ficou em backup-app"
ls "$tmp/apps" | grep -qv '^Podium.app$' && falha "sobrou lixo em $tmp/apps: $(ls -A "$tmp/apps")"

# 3. instalar.sh com o launchd "ligado" (launchctl falso): sem daemon carregado, deve chamar bootstrap
: > "$tmp/chamadas"
rodar bash "$tmp/repo/scripts/instalar.sh" --prefixo "$tmp/apps" >"$tmp/saida3" 2>&1 && falha "com launchctl falhando o instalador deveria dar erro"
grep -q 'launchctl bootstrap' "$tmp/chamadas" || falha "sem daemon carregado, não chamou launchctl bootstrap"
[ -f "$tmp/home/Library/LaunchAgents/com.podium.podiumd.plist" ] || falha "plist não foi copiado para LaunchAgents"

# 4. atualizar num app de OUTRO id (ex.: br.com.exemplo.podium): o id é preservado e o daemon não é reiniciado
outro="$tmp/outro/Podium.app"
mkdir -p "$tmp/outro"; cp -R "$app" "$outro"
/usr/libexec/PlistBuddy -c 'Set :CFBundleIdentifier br.com.exemplo.podium' "$outro/Contents/Info.plist"
: > "$tmp/chamadas"
HOME="$tmp/home" PATH="$tmp/fake:$HOME_PATH_SHELL" SEM_BUILD=1 PODIUM_APP="$outro" bash "$tmp/repo/scripts/instalar-app-mac.sh" >"$tmp/saida4" 2>&1 || { cat "$tmp/saida4"; falha "instalar-app-mac.sh falhou"; }
[ "$(plutil -extract CFBundleIdentifier raw "$outro/Contents/Info.plist")" = "br.com.exemplo.podium" ] || falha "atualizar trocou o bundle id (perderia permissões)"
assinatura_tem "$outro" 'Identifier=br.com.exemplo.podium' || falha "atualizar não assinou com o id preservado"
grep -q 'kickstart\|bootout\|bootstrap' "$tmp/chamadas" && falha "atualizar sem --reiniciar-daemon mexeu no launchd"
grep -q 'NÃO reiniciado' "$tmp/saida4" || falha "atualizar não avisou que o daemon não foi reiniciado"
plutil -extract NSCameraUsageDescription raw "$outro/Contents/Info.plist" >/dev/null 2>&1 && falha "app atualizado ainda tem NSCameraUsageDescription"
plutil -extract NSMicrophoneUsageDescription raw "$outro/Contents/Info.plist" 2>/dev/null | grep -q 'botão de ditado' || falha "app atualizado perdeu o NSMicrophoneUsageDescription do ditado"
# 5. --so-cliente (plano 78): troca só o dist do app instalado e o PWA; daemon, executável, electron/*.cjs e launchd ficam intactos
bin_antes="$(shasum -a 256 "$dados/bin/podiumd" | cut -c1-64)"
exe_antes="$(shasum -a 256 "$outro/Contents/MacOS/Podium" | cut -c1-64)"
main_antes="$(shasum -a 256 "$outro/Contents/Resources/app/electron/main.cjs" | cut -c1-64)"
echo '<html>cliente novo da via rapida</html>' > "$tmp/repo/app/dist/index.html"
echo '{"versao":"via-rapida-teste"}' > "$tmp/repo/app/dist/version.json"
echo '// mudança só no repositório: --so-cliente não pode copiá-la' >> "$tmp/repo/app/electron/main.cjs"
head -c 64 /dev/urandom | base64 > "$tmp/repo/bin/podiumd"   # binário "novo" no repositório: --so-cliente não pode instalá-lo
: > "$tmp/chamadas"
HOME="$tmp/home" PATH="$tmp/fake:$HOME_PATH_SHELL" SEM_BUILD=1 PODIUM_APP="$outro" bash "$tmp/repo/scripts/instalar-app-mac.sh" --so-cliente >"$tmp/saida5" 2>&1 || { cat "$tmp/saida5"; falha "--so-cliente falhou"; }
grep -q 'cliente novo da via rapida' "$outro/Contents/Resources/app/dist/index.html" || falha "--so-cliente não trocou o dist do app"
grep -q 'via-rapida-teste' "$outro/Contents/Resources/app/dist/version.json" || falha "--so-cliente não trocou o version.json"
grep -q 'cliente novo da via rapida' "$dados/web/index.html" || falha "--so-cliente não atualizou o cliente web"
[ ! -e "$outro/Contents/Resources/app/dist.novo" ] && [ ! -e "$outro/Contents/Resources/app/dist.anterior" ] || falha "--so-cliente deixou dist.novo/dist.anterior"
[ "$(shasum -a 256 "$dados/bin/podiumd" | cut -c1-64)" = "$bin_antes" ] || falha "--so-cliente mexeu no daemon instalado"
[ "$(shasum -a 256 "$outro/Contents/MacOS/Podium" | cut -c1-64)" = "$exe_antes" ] || falha "--so-cliente trocou o executável do app"
[ "$(shasum -a 256 "$outro/Contents/Resources/app/electron/main.cjs" | cut -c1-64)" = "$main_antes" ] || falha "--so-cliente copiou electron/main.cjs (fora do escopo da via rápida)"
[ "$(plutil -extract CFBundleIdentifier raw "$outro/Contents/Info.plist")" = "br.com.exemplo.podium" ] || falha "--so-cliente trocou o bundle id"
assinatura_tem "$outro" 'Identifier=br.com.exemplo.podium' || falha "--so-cliente não reassinou com o id preservado"
codesign --verify "$outro" 2>/dev/null || falha "assinatura do app não verifica depois do --so-cliente"
[ ! -s "$tmp/chamadas" ] || falha "--so-cliente chamou o launchd: $(cat "$tmp/chamadas")"
grep -q 'daemon NÃO tocado' "$tmp/saida5" || falha "--so-cliente não avisou que o daemon não foi tocado"
# não combina com --reiniciar-daemon e recusa app que não existe
HOME="$tmp/home" PATH="$tmp/fake:$HOME_PATH_SHELL" SEM_BUILD=1 PODIUM_APP="$outro" bash "$tmp/repo/scripts/instalar-app-mac.sh" --so-cliente --reiniciar-daemon >"$tmp/saida6" 2>&1 && falha "--so-cliente --reiniciar-daemon deveria recusar"
grep -q 'não combina' "$tmp/saida6" || falha "recusa de --so-cliente --reiniciar-daemon sem a explicação"
HOME="$tmp/home" PATH="$tmp/fake:$HOME_PATH_SHELL" SEM_BUILD=1 PODIUM_APP="$tmp/nao-existe/Podium.app" bash "$tmp/repo/scripts/instalar-app-mac.sh" --so-cliente >"$tmp/saida7" 2>&1 && falha "--so-cliente sem app instalado deveria falhar"
echo "instalar ok"
