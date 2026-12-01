#!/usr/bin/env bash
# Funções comuns de scripts/instalar.sh (instalação do zero) e scripts/instalar-app-mac.sh (atualizar), plano 54.
# Só define funções; quem faz `source` é responsável por `set -euo pipefail`. Só pi_reiniciar_daemon mexe no launchd, e só quando o chamador pediu --reiniciar-daemon.

PODIUM_BUNDLE_ID_PADRAO="io.github.podium.app"
PODIUM_LABEL="com.podium.podiumd"

pi_erro() { echo "ERRO: $*" >&2; exit 1; }

# pi_versao_ge A B: A >= B (versões "1.27", "1.27.1", "v22.12.0" comparam por número).
pi_versao_ge() {
  local a="${1#v}" b="${2#v}"
  [ "$(printf '%s\n%s\n' "$b" "$a" | sort -V | head -n1)" = "$b" ]
}

# pi_bundle_id APP: id do bundle. Prioridade: PODIUM_BUNDLE_ID (variável) > id do app já instalado em APP
# (atualizar não troca o id: trocar perde permissões e atalhos do macOS) > padrão.
pi_bundle_id() {
  local app="$1" atual=""
  if [ -n "${PODIUM_BUNDLE_ID:-}" ]; then echo "$PODIUM_BUNDLE_ID"; return; fi
  if [ -f "$app/Contents/Info.plist" ]; then
    atual="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$app/Contents/Info.plist" 2>/dev/null || true)"
  fi
  case "$atual" in
    ""|com.github.Electron) echo "$PODIUM_BUNDLE_ID_PADRAO" ;;
    *) echo "$atual" ;;
  esac
}

# pi_montar_app RAIZ DESTINO BUNDLE_ID [BACKUP_DIR]
# Monta o Podium.app a partir de app/node_modules/electron/dist/Electron.app (cópia, executável renomeado, Info.plist próprio
# sem câmera/Bluetooth e com o microfone só para o ditado, ícone, cliente em Resources/app) e assina ad hoc com identificador estável.
# Monta numa pasta ao lado e troca por mv: um app aberto continua rodando do inode antigo. Com BACKUP_DIR, o app
# anterior vai para BACKUP_DIR/Podium-app-anterior (sem a extensão .app, para o Spotlight não listar duplicado).
pi_montar_app() {
  local raiz="$1" destino="$2" bundle_id="$3" backup="${4:-}"
  local fonte="$raiz/app/node_modules/electron/dist/Electron.app"
  [ -d "$fonte" ] || pi_erro "falta $fonte (rode: cd app && node node_modules/electron/install.js)."
  [ -d "$raiz/app/dist" ] && [ -f "$raiz/app/dist/index.html" ] || pi_erro "falta $raiz/app/dist (rode pnpm build em app/)."
  [ -f "$raiz/app/build/Podium.icns" ] || pi_erro "falta $raiz/app/build/Podium.icns (ícone do app)."
  local versao nome
  versao="$(node -p "require('$raiz/app/package.json').version" 2>/dev/null || echo 0.1.0)"
  nome="Podium"
  local pai; pai="$(dirname "$destino")"
  mkdir -p "$pai"
  local novo="$pai/.${nome}.app.novo.$$"
  rm -rf "$novo"
  ditto "$fonte" "$novo"                     # ditto preserva links simbólicos e metadados dos frameworks
  mv "$novo/Contents/MacOS/Electron" "$novo/Contents/MacOS/$nome"
  local plist="$novo/Contents/Info.plist" pb=/usr/libexec/PlistBuddy
  $pb -c "Set :CFBundleExecutable $nome" "$plist"
  $pb -c "Set :CFBundleName $nome" "$plist" 2>/dev/null || $pb -c "Add :CFBundleName string $nome" "$plist"
  $pb -c "Set :CFBundleDisplayName $nome" "$plist" 2>/dev/null || $pb -c "Add :CFBundleDisplayName string $nome" "$plist"
  $pb -c "Set :CFBundleIdentifier $bundle_id" "$plist"
  $pb -c "Set :CFBundleShortVersionString $versao" "$plist"
  $pb -c "Set :CFBundleVersion $versao" "$plist"
  $pb -c "Set :CFBundleIconFile $nome" "$plist"
  for k in NSCameraUsageDescription NSBluetoothAlwaysUsageDescription \
           NSBluetoothPeripheralUsageDescription NSAudioCaptureUsageDescription ElectronAsarIntegrity; do
    $pb -c "Delete :$k" "$plist" 2>/dev/null || true
  done
  # plano 88 (G): o ditado por voz do compositor grava o microfone. Sem esta chave o macOS nega o microfone em silêncio (nem pergunta).
  # Só é pedido quando o dono toca no botão do microfone; o app não ouve nada sozinho. Câmera e Bluetooth seguem removidos.
  $pb -c "Set :NSMicrophoneUsageDescription Podium usa o microfone só quando você toca no botão de ditado, para transformar a sua voz em texto neste Mac." "$plist" 2>/dev/null \
    || $pb -c "Add :NSMicrophoneUsageDescription string Podium usa o microfone só quando você toca no botão de ditado, para transformar a sua voz em texto neste Mac." "$plist"
  cp "$raiz/app/build/Podium.icns" "$novo/Contents/Resources/$nome.icns"
  local res="$novo/Contents/Resources/app"
  mkdir -p "$res/electron"
  cp "$raiz"/app/electron/*.cjs "$res/electron/"
  rsync -a "$raiz/app/dist/" "$res/dist/"
  printf '{ "name": "podium", "productName": "%s", "version": "%s", "main": "electron/main.cjs" }\n' "$nome" "$versao" > "$res/package.json"
  codesign --force --deep -s - -i "$bundle_id" "$novo" >/dev/null 2>&1 || { rm -rf "$novo"; pi_erro "codesign falhou ao assinar o app."; }
  if [ -d "$destino" ]; then
    if [ -n "$backup" ]; then
      mkdir -p "$backup"; rm -rf "$backup/Podium-app-anterior"
      mv "$destino" "$backup/Podium-app-anterior"
    else
      rm -rf "$destino"
    fi
  fi
  mv "$novo" "$destino"
  # a quarentena não vem do que foi compilado aqui, mas se o repositório veio de um .zip do Safari, o xattr pode ter se propagado
  xattr -dr com.apple.quarantine "$destino" 2>/dev/null || true
}

# pi_instalar_daemon RAIZ DADOS BUNDLE_ID: copia bin/podiumd para DADOS/bin/podiumd (troca atômica, nunca sobrescreve o
# executável em uso; o anterior fica em podiumd.anterior, plano 75) assinado ad hoc com identificador estável (<bundle id>.podiumd).
pi_instalar_daemon() {
  local raiz="$1" dados="$2" bundle_id="$3"
  [ -x "$raiz/bin/podiumd" ] || pi_erro "falta $raiz/bin/podiumd (rode sem SEM_BUILD)."
  mkdir -p "$dados/bin"
  cp "$raiz/bin/podiumd" "$dados/bin/podiumd.novo"
  chmod 755 "$dados/bin/podiumd.novo"
  codesign --force -s - -i "$bundle_id.podiumd" "$dados/bin/podiumd.novo" >/dev/null 2>&1 || pi_erro "codesign falhou ao assinar o daemon."
  # plano 75: guarda o binário que estava instalado (só se o conteúdo muda) para o reinício com dreno voltar a ele se o novo subir
  # com os hooks mortos. cp em arquivo temporário + mv: o .anterior nunca fica pela metade.
  if [ -f "$dados/bin/podiumd" ] && ! cmp -s "$dados/bin/podiumd" "$dados/bin/podiumd.novo"; then
    cp -p "$dados/bin/podiumd" "$dados/bin/podiumd.anterior.tmp" && mv -f "$dados/bin/podiumd.anterior.tmp" "$dados/bin/podiumd.anterior"
  fi
  mv -f "$dados/bin/podiumd.novo" "$dados/bin/podiumd"
}

# pi_instalar_web RAIZ DADOS: cliente web (PWA do celular), que o daemon serve de DADOS/web (plano 09).
pi_instalar_web() {
  local raiz="$1" dados="$2"
  mkdir -p "$dados/web"
  rsync -a --delete "$raiz/app/dist/" "$dados/web/"
}

# pi_compilar RAIZ: daemon (GOARCH do host) e cliente. Instala as dependências do app e garante o binário do Electron.
pi_compilar() {
  local raiz="$1"
  echo "== compilando o daemon ($(uname -m))"
  mkdir -p "$raiz/bin"
  (cd "$raiz/daemon" && go build -o ../bin/podiumd ./cmd/podiumd)
  echo "== instalando as dependências do cliente (pnpm)"
  (cd "$raiz/app" && pnpm install --frozen-lockfile >/dev/null)
  if [ ! -d "$raiz/app/node_modules/electron/dist/Electron.app" ]; then
    echo "== baixando o binário do Electron"
    (cd "$raiz/app" && node node_modules/electron/install.js)
  fi
  echo "== compilando o cliente"
  (cd "$raiz/app" && pnpm build >/dev/null)
}

# pi_compilar_cliente RAIZ: só o cliente (dependências + build), sem Go nem Electron (plano 78, --so-cliente).
pi_compilar_cliente() {
  local raiz="$1"
  echo "== instalando as dependências do cliente (pnpm)"
  (cd "$raiz/app" && pnpm install --frozen-lockfile >/dev/null)
  echo "== compilando o cliente"
  (cd "$raiz/app" && pnpm build >/dev/null)
}

# pi_instalar_cliente RAIZ APP BUNDLE_ID: troca só Resources/app/dist do app já instalado (troca por mv: um app aberto segue lendo
# o dist antigo até o próximo pedido) e reassina o bundle com o mesmo id. Não toca no executável, em electron/*.cjs, no daemon nem no launchd.
pi_instalar_cliente() {
  local raiz="$1" app="$2" bundle_id="$3"
  [ -f "$raiz/app/dist/index.html" ] || pi_erro "falta $raiz/app/dist (rode pnpm build em app/)."
  local res="$app/Contents/Resources/app"
  [ -d "$res" ] || pi_erro "$app não parece um Podium.app montado (falta Contents/Resources/app)."
  rm -rf "$res/dist.novo" "$res/dist.anterior"
  rsync -a "$raiz/app/dist/" "$res/dist.novo/"
  mv "$res/dist" "$res/dist.anterior"
  mv "$res/dist.novo" "$res/dist"
  rm -rf "$res/dist.anterior"
  codesign --force --deep -s - -i "$bundle_id" "$app" >/dev/null 2>&1 || pi_erro "codesign falhou ao reassinar o app."
}

# pi_conferir_binario RAIZ: com SEM_BUILD=1 o bin/podiumd pode ter sido compilado em outro checkout (outro commit). Compara a
# vcs.revision gravada no binário (go version -m) com o HEAD da pasta e recusa se diferirem. Pasta sem git: nada a comparar.
pi_conferir_binario() {
  local raiz="$1" bin="$1/bin/podiumd" head rev
  [ -e "$raiz/.git" ] || return 0
  head="$(git -C "$raiz" rev-parse HEAD 2>/dev/null)" || return 0
  command -v go >/dev/null 2>&1 || pi_erro "SEM_BUILD=1: preciso do go para ler a revisão de $bin (go version -m). Instale o Go ou compile: rode sem SEM_BUILD."
  rev="$(go version -m "$bin" 2>/dev/null | awk '$2 ~ /^vcs\.revision=/{sub(/^vcs\.revision=/,"",$2); print $2; exit}')"
  [ -n "$rev" ] || pi_erro "SEM_BUILD=1: $bin não traz vcs.revision (não é um binário compilado neste git). Compile: rode sem SEM_BUILD (ou cd daemon && go build -o ../bin/podiumd ./cmd/podiumd)."
  [ "$rev" = "$head" ] || pi_erro "SEM_BUILD=1: bin/podiumd foi compilado do commit ${rev:0:12}, mas esta pasta está em ${head:0:12}. Compile: rode sem SEM_BUILD (ou cd daemon && go build -o ../bin/podiumd ./cmd/podiumd)."
}

# pi_gerar_plist DADOS PLIST_FINAL: gera o LaunchAgent com o podiumd instalado e copia para PLIST_FINAL. Plist antigo não
# tem PODIUM_SOB_LAUNCHD=1 e o daemon novo recusaria a pasta real.
pi_gerar_plist() {
  local dados="$1" final="$2" gerado="$1/$PODIUM_LABEL.plist"
  "$dados/bin/podiumd" install --out "$gerado" >/dev/null
  [ -f "$gerado" ] || pi_erro "o podiumd install não gerou $gerado."
  mkdir -p "$(dirname "$final")"
  cp "$gerado" "$final"
}

# pi_aguardar_saude ADDR: 0 se /healthz responde em ~15 s (PODIUM_PASSO = segundos entre tentativas, padrão 0.5).
pi_aguardar_saude() {
  local i
  for i in $(seq 1 30); do
    if curl -fsS -o /dev/null "http://$1/healthz" 2>/dev/null; then return 0; fi
    sleep "${PODIUM_PASSO:-0.5}"
  done
  return 1
}

# pi_reiniciar_daemon PLIST_FINAL ADDR: caminho único de reinício (instalar.sh e instalar-app-mac.sh). bootout é assíncrono:
# espera o job sumir (~15 s) antes do bootstrap (que lê o plist novo, ao contrário do kickstart -k), repete o erro 5
# (Input/output error) algumas vezes e só diz ok com o /healthz respondendo. Quem chama já decidiu reiniciar.
pi_reiniciar_daemon() {
  local plist="$1" addr="$2" dominio i tentativa rc=1 saida=""
  dominio="gui/$(id -u)"
  launchctl bootout "$dominio/$PODIUM_LABEL" 2>/dev/null || true
  for i in $(seq 1 30); do
    launchctl print "$dominio/$PODIUM_LABEL" >/dev/null 2>&1 || break
    sleep "${PODIUM_PASSO:-0.5}"
  done
  if launchctl print "$dominio/$PODIUM_LABEL" >/dev/null 2>&1; then
    pi_erro "o job $PODIUM_LABEL continuou carregado 15 s depois do bootout. Veja: launchctl print $dominio/$PODIUM_LABEL"
  fi
  for tentativa in 1 2 3 4 5; do
    if saida="$(launchctl bootstrap "$dominio" "$plist" 2>&1)"; then rc=0; break; fi
    echo "AVISO: launchctl bootstrap falhou (tentativa $tentativa/5): $saida" >&2
    sleep "$(awk -v p="${PODIUM_PASSO:-0.5}" 'BEGIN{print p*4}')"
  done
  [ "$rc" = "0" ] || pi_erro "o launchctl não recarregou o LaunchAgent depois de 5 tentativas (último erro: $saida). Rode à mão: launchctl bootstrap $dominio \"$plist\""
  pi_aguardar_saude "$addr" || pi_erro "o LaunchAgent foi carregado, mas o daemon não respondeu em http://$addr/healthz em 15 s. Veja ~/Library/Logs/Podium/podiumd.log"
  echo "== daemon reiniciado e respondendo em http://$addr/healthz"
}
