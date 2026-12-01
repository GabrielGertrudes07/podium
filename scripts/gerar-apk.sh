#!/usr/bin/env bash
# Gera o APK do Podium (plano 48): uma Trusted Web Activity (Bubblewrap) sobre a PWA que o daemon já serve (plano 09).
# Idempotente: rodar de novo reaproveita a keystore e o JDK/SDK e produz o mesmo pacote assinado pela mesma chave.
#
#   scripts/gerar-apk.sh
#
# Variáveis (todas opcionais):
#   PODIUM_APK_ORIGEM  origem HTTPS que o app abre, ex.: https://meu-mac.tail1234.ts.net (o MagicDNS do Mac; o HTTPS vem do
#                      `tailscale serve`, que o DONO liga: docs/REMOTO.md). Sem a variável, o script deriva o nome do Mac de
#                      `tailscale status --json`; se o Tailscale não responder, para pedindo a variável. A origem vai fixa no
#                      APK: trocou de nome, gere de novo.
#   PODIUM_APK_CREDENCIAIS pasta da keystore e das senhas (padrão: ~/.config/podium/android; modo 700)
#   PODIUM_APK_CRIAR_CHAVE 1 para criar a keystore quando não existe (sem isso o script para: chave nova não atualiza o APK instalado)
#   PODIUM_APK_DESTINO onde copiar o APK (padrão: ~/Downloads/Podium.apk)
#   PODIUM_DADOS       pasta de dados do Podium (padrão: ~/Library/Application Support/Podium); recebe o assetlinks.json
#   PODIUM_APK_ESPERA  minutos esperando a trava /tmp/podium-pesado.lock (padrão 30)
#
# O que faz:
#   1. pega a trava /tmp/podium-pesado.lock (Gradle é pesado: um build pesado por vez no Mac);
#   2. cria a keystore se não existir, em <credenciais>/podium-android.keystore (+ senhas em podium-android.env,
#      modo 600, e uma linha SEM valor no INDEX.md da pasta, se ele existir). A keystore NUNCA vai para o repositório, log ou PR;
#   3. gera android/twa-manifest.json, o projeto Android (`bubblewrap update`) e o APK assinado (`bubblewrap build`);
#      o primeiro uso deixa o Bubblewrap baixar o próprio JDK 17 e o Android SDK em ~/.bubblewrap (nada do sistema muda);
#   4. confere com apksigner/aapt, copia para o destino e grava <dados>/assetlinks.json com o SHA-256 do certificado
#      (o daemon serve em /.well-known/assetlinks.json; sem isso o app abre com barra de endereço).
#
# O que NÃO faz: não roda tailscale serve/funnel, não reinicia o podiumd (a rota assetlinks só passa a valer depois que o
# dono reiniciar o daemon), não publica nada em loja.
set -euo pipefail

BW_VERSAO="1.28.0"
PACOTE="com.podium.app"
ORIGEM="${PODIUM_APK_ORIGEM:-}"
DESTINO="${PODIUM_APK_DESTINO:-$HOME/Downloads/Podium.apk}"
DADOS="${PODIUM_DADOS:-$HOME/Library/Application Support/Podium}"
CRED="${PODIUM_APK_CREDENCIAIS:-$HOME/.config/podium/android}"
KEYSTORE="$CRED/podium-android.keystore"
KEYENV="$CRED/podium-android.env"
BWHOME="$HOME/.bubblewrap"
TRAVA="/tmp/podium-pesado.lock"

raiz="$(cd "$(dirname "$0")/.." && pwd)"
proj="$raiz/android"

[ "$(uname -s)" = "Darwin" ] || { echo "Este script foi escrito para macOS." >&2; exit 1; }
command -v python3 >/dev/null || { echo "Falta o comando python3." >&2; exit 1; }
if [ -z "$ORIGEM" ]; then
  ts="$(command -v tailscale || true)"; [ -n "$ts" ] || { [ -x /Applications/Tailscale.app/Contents/MacOS/Tailscale ] && ts=/Applications/Tailscale.app/Contents/MacOS/Tailscale; }
  nome=""
  [ -z "$ts" ] || nome="$("$ts" status --json 2>/dev/null | python3 -c 'import sys,json; print(json.load(sys.stdin)["Self"]["DNSName"].rstrip("."))' 2>/dev/null || true)"
  [ -n "$nome" ] || { echo "Não consegui descobrir o nome do Mac no Tailscale. Defina PODIUM_APK_ORIGEM=https://<seu-mac>.<tailnet>.ts.net" >&2; exit 2; }
  ORIGEM="https://$nome"
  echo "== origem derivada do Tailscale: $ORIGEM"
fi
case "$ORIGEM" in https://*) ;; *) echo "PODIUM_APK_ORIGEM precisa ser https:// (recebi: $ORIGEM)." >&2; exit 2 ;; esac
host="${ORIGEM#https://}"; host="${host%%/*}"
[ -n "$host" ] || { echo "Origem sem host: $ORIGEM" >&2; exit 2; }
for c in node npx keytool openssl python3 expect; do
  command -v "$c" >/dev/null || { echo "Falta o comando $c." >&2; exit 1; }
done
[ -d "$DADOS" ] || { echo "Pasta de dados não encontrada: $DADOS (não vou criá-la: ela guarda token e banco)." >&2; exit 1; }

# --- 1. trava (mkdir é atômico; o dono da trava grava o pid para detectar trava órfã) ---
espera=$(( ${PODIUM_APK_ESPERA:-30} * 60 )); t0=$SECONDS
while ! mkdir "$TRAVA" 2>/dev/null; do
  pid="$(cat "$TRAVA/pid" 2>/dev/null || true)"
  if [ -n "$pid" ] && ! kill -0 "$pid" 2>/dev/null; then rm -rf "$TRAVA"; continue; fi
  [ $((SECONDS - t0)) -lt "$espera" ] || { echo "Trava $TRAVA ocupada por mais de $((espera / 60)) min (pid ${pid:-?})." >&2; exit 1; }
  sleep 5
done
echo $$ >"$TRAVA/pid"
srv_pid=""
limpar() {
  [ -z "$srv_pid" ] || kill "$srv_pid" 2>/dev/null || true
  rm -rf "$TRAVA"
}
trap limpar EXIT

# --- 2. keystore ---
umask 077
mkdir -p "$CRED"; chmod 700 "$CRED"
if [ ! -f "$KEYSTORE" ] || [ ! -f "$KEYENV" ]; then
  [ ! -f "$KEYSTORE" ] || { echo "Existe $KEYSTORE sem $KEYENV (senhas). Recupere o .env: não vou sobrescrever a chave." >&2; exit 1; }
  # Um APK assinado por chave nova NÃO atualiza o instalado (o celular exige a mesma chave): criar é decisão explícita.
  [ "${PODIUM_APK_CRIAR_CHAVE:-}" = "1" ] || {
    echo "Não há keystore em $CRED." >&2
    echo "Se você já gerou o APK antes, aponte PODIUM_APK_CREDENCIAIS para a pasta da chave atual." >&2
    echo "Se é a primeira vez (ou aceita desinstalar o app do celular), rode de novo com PODIUM_APK_CRIAR_CHAVE=1." >&2
    exit 2
  }
  echo "== criando a keystore (uma vez; guarde backup de $CRED/podium-android.*)"
  senha="$(openssl rand -hex 24)"
  {
    echo "PODIUM_ANDROID_STORE_FILE=$KEYSTORE"
    echo "PODIUM_ANDROID_KEY_ALIAS=podium"
    echo "PODIUM_ANDROID_STORE_PASSWORD=$senha"
    echo "PODIUM_ANDROID_KEY_PASSWORD=$senha"
  } >"$KEYENV"
  chmod 600 "$KEYENV"
  PODIUM_KS_PASS="$senha" keytool -genkeypair -keystore "$KEYSTORE" -storetype PKCS12 -alias podium \
    -keyalg RSA -keysize 2048 -validity 10000 -dname "CN=Podium, O=Podium, C=BR" \
    -storepass:env PODIUM_KS_PASS -keypass:env PODIUM_KS_PASS >/dev/null
  chmod 600 "$KEYSTORE"
  if [ -f "$CRED/INDEX.md" ] && ! grep -q "podium-android" "$CRED/INDEX.md" 2>/dev/null; then
    echo "- podium-android.env (+ podium-android.keystore): PODIUM_ANDROID_STORE_FILE, PODIUM_ANDROID_KEY_ALIAS, PODIUM_ANDROID_STORE_PASSWORD, PODIUM_ANDROID_KEY_PASSWORD — $(date +%d/%m/%Y) — chave de assinatura do APK do Podium (plano 48, scripts/gerar-apk.sh); perder a keystore = o APK novo não atualiza o instalado; valores não registrados" >>"$CRED/INDEX.md"
  fi
fi
set -a; . "$KEYENV"; set +a
[ "$(stat -f %Lp "$KEYENV")" = "600" ] && [ "$(stat -f %Lp "$KEYSTORE")" = "600" ] || { echo "Modo de $KEYENV/$KEYSTORE precisa ser 600." >&2; exit 1; }

fp="$(PODIUM_KS_PASS="$PODIUM_ANDROID_STORE_PASSWORD" keytool -list -v -keystore "$KEYSTORE" -alias "$PODIUM_ANDROID_KEY_ALIAS" -storepass:env PODIUM_KS_PASS 2>/dev/null | sed -n 's/^[[:space:]]*SHA256:[[:space:]]*//p' | head -1)"
echo "$fp" | grep -Eq '^([0-9A-F]{2}:){31}[0-9A-F]{2}$' || { echo "Não consegui ler o SHA-256 da keystore." >&2; exit 1; }
echo "== certificado SHA-256: $fp"

# --- 3. projeto Android e build ---
mkdir -p "$proj"
# Os ícones são baixados pelo Bubblewrap de uma URL: sirvo app/public em 127.0.0.1 só durante o build (a origem
# remota pode estar fora do ar e não faz parte do build).
porta="$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')"
python3 -I -m http.server "$porta" --bind 127.0.0.1 --directory "$raiz/app/public" >/dev/null 2>&1 &
srv_pid=$!; disown "$srv_pid" 2>/dev/null || true
for _ in $(seq 1 30); do curl -sf -o /dev/null "http://127.0.0.1:$porta/icons/icon-512.png" && break; sleep 0.2; done
curl -sf -o /dev/null "http://127.0.0.1:$porta/icons/icon-512.png" || { echo "Servidor local de ícones não subiu." >&2; exit 1; }

codigo="$(git -C "$raiz" rev-list --count HEAD 2>/dev/null || echo 1)"
cat >"$proj/twa-manifest.json" <<EOF
{
  "packageId": "$PACOTE",
  "host": "$host",
  "name": "Podium",
  "launcherName": "Podium",
  "display": "standalone",
  "orientation": "portrait",
  "themeColor": "#0b0b0f",
  "themeColorDark": "#0b0b0f",
  "navigationColor": "#0b0b0f",
  "navigationColorDark": "#0b0b0f",
  "navigationDividerColor": "#0b0b0f",
  "navigationDividerColorDark": "#0b0b0f",
  "backgroundColor": "#0b0b0f",
  "enableNotifications": true,
  "startUrl": "/",
  "iconUrl": "http://127.0.0.1:$porta/icons/icon-512.png",
  "maskableIconUrl": "http://127.0.0.1:$porta/icons/icon-maskable-512.png",
  "splashScreenFadeOutDuration": 300,
  "signingKey": { "path": "$KEYSTORE", "alias": "$PODIUM_ANDROID_KEY_ALIAS" },
  "appVersion": "1.0.$codigo",
  "appVersionCode": $codigo,
  "shortcuts": [],
  "generatorApp": "bubblewrap-cli",
  "fallbackType": "customtabs",
  "features": {},
  "alphaDependencies": { "enabled": false },
  "enableSiteSettingsShortcut": true,
  "isChromeOSOnly": false,
  "isMetaQuest": false,
  "minSdkVersion": 24
}
EOF

bw() { (cd "$proj" && npx --yes "@bubblewrap/cli@$BW_VERSAO" "$@"); }

# JDK 17: o instalador do Bubblewrap 1.28 baixa o CÓDIGO-FONTE do JDK no macOS (sem bin/java), então baixo o Temurin 17
# binário (Adoptium), confiro o SHA-256 publicado por eles e aponto o config do Bubblewrap para ele.
jdk_home() { ls -d "$BWHOME"/jdk/jdk-17*/Contents/Home 2>/dev/null | sort -V | tail -1; }
jdk="$(jdk_home || true)"
if [ -z "$jdk" ] || [ ! -x "$jdk/bin/java" ]; then
  echo "== baixando o JDK 17 (Temurin) para $BWHOME/jdk"
  case "$(uname -m)" in arm64) arq=aarch64 ;; *) arq=x64 ;; esac
  mkdir -p "$BWHOME/jdk"; tmp="$(mktemp -d)"
  meta="$(curl -sf "https://api.adoptium.net/v3/assets/latest/17/hotspot?architecture=$arq&image_type=jdk&os=mac")"
  url="$(python3 -c 'import json,sys;print(json.load(sys.stdin)[0]["binary"]["package"]["link"])' <<<"$meta")"
  sum="$(python3 -c 'import json,sys;print(json.load(sys.stdin)[0]["binary"]["package"]["checksum"])' <<<"$meta")"
  curl -sfL -o "$tmp/jdk.tar.gz" "$url"
  [ "$(shasum -a 256 "$tmp/jdk.tar.gz" | cut -d' ' -f1)" = "$sum" ] || { echo "SHA-256 do JDK não confere." >&2; exit 1; }
  tar -xzf "$tmp/jdk.tar.gz" -C "$BWHOME/jdk"; rm -rf "$tmp"
  jdk="$(jdk_home)"
fi
[ -x "$jdk/bin/java" ] || { echo "JDK 17 não encontrado em $BWHOME/jdk." >&2; exit 1; }
# Android SDK: o instalador do Bubblewrap traz as cmdline-tools de 2020 (quebradas no JDK 17) e não grava o config. Instalo as
# cmdline-tools atuais (SHA-1 do repositório da Google), as build-tools e a plataforma que o template do Bubblewrap usa.
# Aceitar a licença do SDK aqui equivale a responder "y" ao prompt do Bubblewrap (a decisão de baixar o SDK é do plano 48).
SDK="$BWHOME/android_sdk"
BT_VERSAO="36.1.0"; PLATAFORMA="android-36"
if [ ! -x "$SDK/build-tools/$BT_VERSAO/apksigner" ] || [ ! -d "$SDK/platforms/$PLATAFORMA" ]; then
  echo "== instalando o Android SDK em $SDK"
  mkdir -p "$SDK/cmdline-tools"
  if [ ! -x "$SDK/cmdline-tools/latest/bin/sdkmanager" ]; then
    case "$(uname -m)" in arm64) arq=aarch64 ;; *) arq=x64 ;; esac
    tmp="$(mktemp -d)"
    linha="$(curl -sf https://dl.google.com/android/repository/repository2-3.xml | python3 -c '
import sys, re
arq = sys.argv[1]
x = sys.stdin.read()
i = x.index("<remotePackage path=\"cmdline-tools;latest\"")
blk = x[i:x.index("</remotePackage>", i)]
for m in re.finditer(r"<archive>.*?</archive>", blk, re.S):
    a = m.group(0)
    if "<host-os>macosx</host-os>" in a and "<host-arch>%s</host-arch>" % arq in a:
        print(re.search(r"<checksum type=\"sha1\">(\w+)</checksum>", a).group(1), re.search(r"<url>([^<]+)</url>", a).group(1))
' "$arq")"
    [ -n "$linha" ] || { echo "Não achei as cmdline-tools no repositório da Google." >&2; exit 1; }
    curl -sfL -o "$tmp/cmd.zip" "https://dl.google.com/android/repository/${linha#* }"
    [ "$(shasum -a 1 "$tmp/cmd.zip" | cut -d' ' -f1)" = "${linha%% *}" ] || { echo "SHA-1 das cmdline-tools não confere." >&2; exit 1; }
    unzip -q "$tmp/cmd.zip" -d "$tmp/x"
    rm -rf "$SDK/cmdline-tools/latest"; mv "$tmp/x/cmdline-tools" "$SDK/cmdline-tools/latest"; rm -rf "$tmp"
  fi
  export JAVA_HOME="$jdk"
  yes | "$SDK/cmdline-tools/latest/bin/sdkmanager" --sdk_root="$SDK" --licenses >/dev/null 2>&1 || true
  "$SDK/cmdline-tools/latest/bin/sdkmanager" --sdk_root="$SDK" "build-tools;$BT_VERSAO" "platforms;$PLATAFORMA" "platform-tools" >/dev/null
fi
[ -x "$SDK/build-tools/$BT_VERSAO/apksigner" ] || { echo "Android SDK incompleto em $SDK." >&2; exit 1; }
# O Bubblewrap só aceita o SDK se existir <sdk>/bin ou <sdk>/tools (layout antigo): aponto para as cmdline-tools novas.
mkdir -p "$SDK/bin"; ln -sf ../cmdline-tools/latest/bin/sdkmanager "$SDK/bin/sdkmanager"
python3 -c 'import json,sys;json.dump({"jdkPath":sys.argv[1],"androidSdkPath":sys.argv[2]},open(sys.argv[3],"w"))' "${jdk%/Contents/Home}" "$SDK" "$BWHOME/config.json"  # o Bubblewrap acrescenta Contents/Home sozinho
export JAVA_HOME="$jdk" ANDROID_HOME="$SDK" ANDROID_SDK_ROOT="$SDK"

echo "== gerando o projeto Android"
bw update --skipVersionUpgrade --manifest="$proj/twa-manifest.json"
echo "== compilando e assinando o APK"
BUBBLEWRAP_KEYSTORE_PASSWORD="$PODIUM_ANDROID_STORE_PASSWORD" BUBBLEWRAP_KEY_PASSWORD="$PODIUM_ANDROID_KEY_PASSWORD" \
  bw build --skipPwaValidation --manifest="$proj/twa-manifest.json"

apk="$proj/app-release-signed.apk"
[ -s "$apk" ] || { echo "Build terminou sem $apk." >&2; exit 1; }

# --- 4. conferência, cópia e assetlinks ---
bt="$SDK/build-tools/$BT_VERSAO"
cert="$("$bt/apksigner" verify --print-certs "$apk" | sed -n 's/^Signer #1 certificate SHA-256 digest: *//p' | head -1)"
cert_fmt="$(echo "$cert" | tr 'a-f' 'A-F' | sed 's/../&:/g; s/:$//')"
[ "$cert_fmt" = "$fp" ] || { echo "O certificado do APK ($cert_fmt) não é o da keystore ($fp)." >&2; exit 1; }
"$bt/aapt" dump badging "$apk" | grep -q "^package: name='$PACOTE'" || { echo "O APK não é do pacote $PACOTE." >&2; exit 1; }

mkdir -p "$(dirname "$DESTINO")"
cp "$apk" "$DESTINO.tmp" && chmod 644 "$DESTINO.tmp" && mv "$DESTINO.tmp" "$DESTINO"

al="$DADOS/assetlinks.json"
python3 - "$PACOTE" "$fp" "$al.tmp" <<'PY'
import json, sys
pacote, fp, out = sys.argv[1:4]
doc = [{"relation": ["delegate_permission/common.handle_all_urls"],
        "target": {"namespace": "android_app", "package_name": pacote, "sha256_cert_fingerprints": [fp]}}]
open(out, "w").write(json.dumps(doc, indent=2) + "\n")
PY
chmod 644 "$al.tmp" && mv "$al.tmp" "$al"

echo
echo "APK:        $DESTINO"
echo "Pacote:     $PACOTE (versão 1.0.$codigo)"
echo "Origem:     $ORIGEM"
echo "Certificado: $fp"
echo "assetlinks: $al (o daemon passa a servir em /.well-known/assetlinks.json no próximo reinício, decisão do dono)"
