#!/usr/bin/env bash
# Teste do "atualizar" (plano 18, adaptado no 54): sem --reiniciar-daemon o launchctl NÃO é chamado; com a flag, é.
# Roda em pasta temporária, com launchctl/codesign/mdimport falsos no PATH: não toca no Podium instalado.
set -euo pipefail
raiz="$(cd "$(dirname "$0")/.." && pwd)"
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin" "$tmp/app/Contents/Resources" "$tmp/dados" "$tmp/fake"
for c in codesign mdimport; do
  printf '#!/bin/sh\necho "%s $*" >> "%s/chamadas"\n' "$c" "$tmp" > "$tmp/fake/$c"; chmod +x "$tmp/fake/$c"
done
# launchctl falso com estado: "print" diz carregado até o 2º print depois do bootout (bootout assíncrono); o 1º bootstrap
# dá erro 5 (job ainda descarregando) e o 2º funciona. curl falso: healthz responde só depois do bootstrap.
cat > "$tmp/fake/launchctl" <<FAKE
#!/bin/sh
echo "launchctl \$*" >> "$tmp/chamadas"
est="$tmp/estado"
case "\$1" in
  print) if [ -f "\$est.preso" ]; then exit 0; fi
         if [ -f "\$est.carregado" ]; then
           if [ -f "\$est.bootout" ]; then n=\$(cat "\$est.bootout"); [ "\$n" -ge 2 ] && { rm -f "\$est.carregado"; exit 1; }; echo \$((n+1)) > "\$est.bootout"; fi
           exit 0; fi; exit 1 ;;
  bootout) echo 0 > "\$est.bootout" ;;
  bootstrap) if [ -f "\$est.carregado" ]; then echo "Bootstrap failed: 5: Input/output error" >&2; exit 5; fi
             if [ ! -f "\$est.tentou" ]; then touch "\$est.tentou"; echo "Bootstrap failed: 5: Input/output error" >&2; exit 5; fi
             touch "\$est.carregado"; touch "\$est.subiu" ;;
esac
exit 0
FAKE
chmod +x "$tmp/fake/launchctl"
printf '#!/bin/sh\n[ -f "%s/estado.subiu" ]\n' "$tmp" > "$tmp/fake/curl"; chmod +x "$tmp/fake/curl"
# repositório mínimo para SEM_BUILD=1 (com um Electron.app de mentira; codesign, mdimport e launchctl são falsos neste teste)
# shellcheck source=lib/esqueleto-electron.sh
. "$raiz/scripts/lib/esqueleto-electron.sh"
esqueleto_repo "$raiz" "$tmp/repo"
# plano 28: o podiumd de mentira registra se alguém o EXECUTOU (o instalador nunca pode subir o daemon na pasta de dados real)
printf '#!/bin/sh\necho "podiumd $*" >> "%s/chamadas"\n[ "$1" = install ] && echo "<plist/>" > "$3"\nexit 0\n' "$tmp" > "$tmp/repo/bin/podiumd"; chmod +x "$tmp/repo/bin/podiumd"
mkdir -p "$tmp/app/Contents/Resources"
if command -v sqlite3 >/dev/null; then
  sqlite3 "$tmp/dados/mesa.db" "CREATE TABLE session(id TEXT, ended_at TEXT); INSERT INTO session VALUES('a',NULL),('b',NULL),('c','2026-11-28T00:00:00Z');"
fi
rodar() { PODIUM_PASSO=0.05 PODIUM_ADDR=127.0.0.1:1 PATH="$tmp/fake:$PATH" HOME="$tmp" PODIUM_APP="$tmp/app" PODIUM_DADOS="$tmp/dados" SEM_BUILD=1 bash "$tmp/repo/scripts/instalar-app-mac.sh" "$@"; }

falha() { echo "FALHOU: $1" >&2; exit 1; }

: > "$tmp/chamadas"
saida="$(rodar)"
grep -q '^launchctl' "$tmp/chamadas" && falha "sem a flag, o instalador chamou o launchctl (reiniciou o daemon)"
echo "$saida" | grep -q 'NÃO reiniciado' || falha "sem a flag, não avisou que o daemon não foi reiniciado: $saida"
if command -v sqlite3 >/dev/null; then echo "$saida" | grep -q '2 sessão' || falha "não avisou as 2 sessões vivas: $saida"; fi
grep -q '^podiumd' "$tmp/chamadas" && falha "o instalador EXECUTOU o podiumd (só o launchd sobe o daemon na pasta real)"
[ -x "$tmp/dados/bin/podiumd" ] || falha "o daemon novo não foi copiado"
[ -f "$tmp/dados/web/index.html" ] || falha "o cliente web (PWA) não foi copiado para <dados>/web (plano 09)"

# plano 75: o binário que estava instalado fica em podiumd.anterior quando o conteúdo muda (o dreno volta a ele se o novo subir com
# hooks mortos); reinstalar o MESMO conteúdo não pode sobrescrever o anterior com o atual.
printf '#!/bin/sh\necho "podiumd $*" >> "%s/chamadas"\n[ "$1" = install ] && echo "<plist/>" > "$3"\n# v1\nexit 0\n' "$tmp" > "$tmp/repo/bin/podiumd"; chmod +x "$tmp/repo/bin/podiumd"
cp "$tmp/dados/bin/podiumd" "$tmp/v0"
rodar >/dev/null 2>&1 || falha "instalação de uma versão nova falhou"
[ -f "$tmp/dados/bin/podiumd.anterior" ] || falha "não guardou o podiumd.anterior ao trocar o binário"
cmp -s "$tmp/dados/bin/podiumd.anterior" "$tmp/v0" || falha "o podiumd.anterior não é o binário que estava instalado antes"
[ -x "$tmp/dados/bin/podiumd.anterior" ] || falha "o podiumd.anterior perdeu o modo executável"
rodar >/dev/null 2>&1 || falha "reinstalação do mesmo binário falhou"
cmp -s "$tmp/dados/bin/podiumd.anterior" "$tmp/v0" || falha "reinstalar o mesmo conteúdo sobrescreveu o podiumd.anterior com o binário atual"
: > "$tmp/chamadas"

# --reiniciar-daemon: bootout -> espera o job sumir -> bootstrap (1º dá erro 5, repete) -> healthz; nunca kickstart
: > "$tmp/chamadas"; rm -f "$tmp"/estado.*; touch "$tmp/estado.carregado"
saida="$(rodar --reiniciar-daemon 2>&1)" || { echo "$saida"; falha "--reiniciar-daemon falhou apesar do erro 5 transitório"; }
grep -q 'kickstart' "$tmp/chamadas" && falha "o reinício ainda usa kickstart (reaproveita o ambiente antigo do job)"
grep -q '^launchctl bootout' "$tmp/chamadas" || falha "não fez bootout"
[ "$(grep -c '^launchctl print' "$tmp/chamadas")" -ge 3 ] || falha "não esperou o job sumir antes do bootstrap"
[ "$(grep -c '^launchctl bootstrap' "$tmp/chamadas")" = 2 ] || falha "não repetiu o bootstrap depois do erro 5"
[ "$(grep -n '^launchctl bootstrap' "$tmp/chamadas" | head -1 | cut -d: -f1)" -gt "$(grep -n '^launchctl print' "$tmp/chamadas" | sed -n 3p | cut -d: -f1)" ] || falha "bootstrap antes de o job sumir"
grep -q '^podiumd install' "$tmp/chamadas" || falha "não regerou o plist (plist antigo não tem PODIUM_SOB_LAUNCHD)"
grep -q '^podiumd' "$tmp/chamadas" && ! grep '^podiumd' "$tmp/chamadas" | grep -qv '^podiumd install' || falha "o instalador executou o podiumd além do install"
echo "$saida" | grep -q 'respondendo' || falha "não confirmou o healthz: $saida"

# erro 5 que não passa: falha com mensagem clara, sem dizer ok
: > "$tmp/chamadas"; rm -f "$tmp"/estado.*; touch "$tmp/estado.carregado" "$tmp/estado.preso"
saida="$(rodar --reiniciar-daemon 2>&1)" && falha "job que nunca descarrega deveria falhar"
echo "$saida" | grep -q 'continuou carregado' || falha "mensagem do job preso: $saida"
grep -q '^launchctl bootstrap' "$tmp/chamadas" && falha "fez bootstrap com o job ainda carregado"

# daemon que não sobe: não diz ok
: > "$tmp/chamadas"; rm -f "$tmp"/estado.*; touch "$tmp/estado.carregado"
printf '#!/bin/sh\nexit 1\n' > "$tmp/fake/curl"
saida="$(rodar --reiniciar-daemon 2>&1)" && falha "sem healthz deveria falhar"
echo "$saida" | grep -q 'não respondeu' || falha "mensagem de healthz: $saida"

rodar --qualquer-coisa >/dev/null 2>&1 && falha "argumento desconhecido deveria falhar"

# SEM_BUILD=1 com binário de outro commit: recusa. Git falso de mentira = repo real mínimo + go falso com vcs.revision.
git -C "$tmp/repo" init -q && git -C "$tmp/repo" -c user.email=t@t -c user.name=t commit -q --allow-empty -m x
head="$(git -C "$tmp/repo" rev-parse HEAD)"
cat > "$tmp/fake/go" <<FAKE
#!/bin/sh
echo "\\tbuild\\tvcs.revision=\$(cat "$tmp/rev")"
FAKE
chmod +x "$tmp/fake/go"
echo "0000000000000000000000000000000000000000" > "$tmp/rev"
saida="$(rodar 2>&1)" && falha "binário de outro commit deveria ser recusado"
echo "$saida" | grep -q 'compilado do commit 000000000000' || falha "mensagem do commit divergente: $saida"
echo "$head" > "$tmp/rev"
rodar >/dev/null 2>&1 || falha "binário do mesmo commit deveria passar"
echo "instalador ok"
