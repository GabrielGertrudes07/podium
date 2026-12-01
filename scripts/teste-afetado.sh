#!/usr/bin/env bash
# Teste afetado (plano 56): roda só o que o diff toca.
# Uso: scripts/teste-afetado.sh [--dry-run] [base]    (base padrão: origin/main)
#  - Go: `go test -race` nos pacotes tocados e nos que os importam (direta ou indiretamente, inclusive via testes).
#  - app: `pnpm vitest run --changed <base>`.
#  - diff só em app/ não chama go test; só em daemon/ não chama vitest; só docs/*.md (ou nada de código) não roda nada.
#  - go.mod/go.sum ou api/ roda todo o Go; docs/types.ts roda todo o vitest.
#  - focado (≤ 5 pacotes) roda direto; "tudo" ou mais de 5 pacotes passa por scripts/suite-pesada.sh.
#  --dry-run só imprime os comandos.
set -euo pipefail
DRY=0
if [ "${1:-}" = "--dry-run" ]; then DRY=1; shift; fi
BASE="${1:-origin/main}"
RAIZ="$(cd "$(dirname "$0")/.." && pwd)"
cd "$RAIZ"

mb=$(git merge-base "$BASE" HEAD 2>/dev/null) || { echo "base '$BASE' não encontrada (git fetch origin?)" >&2; exit 2; }
# commits da branch + alterações não commitadas + arquivos novos
arquivos=$( { git diff --name-only "$mb"; git ls-files --others --exclude-standard; } | sort -u | sed '/^$/d' )
if [ -z "$arquivos" ]; then echo "teste-afetado: nenhuma mudança em relação a $BASE; nada a rodar."; exit 0; fi

go_tudo=0; go_dirs=(); app_tudo=0; app_muda=0; go_muda=0
while IFS= read -r f; do
  case "$f" in
    daemon/go.mod|daemon/go.sum|go.mod|go.sum|api/*) go_tudo=1; go_muda=1 ;;
    docs/types.ts) app_tudo=1; app_muda=1 ;;
    daemon/*) go_muda=1; go_dirs+=("$(dirname "$f")") ;;
    app/*) app_muda=1 ;;
  esac
done <<< "$arquivos"

if [ "$go_muda" = 0 ] && [ "$app_muda" = 0 ]; then
  echo "teste-afetado: o diff não toca código (só docs/scripts/outros); nada a rodar."
  exit 0
fi

PESADO="$RAIZ/scripts/suite-pesada.sh"
rodar() { # $1 = "focado"|"pesado", demais = comando
  local modo="$1"; shift
  local cmd=("$@")
  if [ "$modo" = pesado ]; then cmd=("$PESADO" "${cmd[@]}"); fi
  if [ "$DRY" = 1 ]; then echo "[dry-run] (cd $PWD) ${cmd[*]}"; else echo "+ ${cmd[*]}"; "${cmd[@]}"; fi
}

status=0
if [ "$go_muda" = 1 ]; then
  cd "$RAIZ/daemon"
  if [ "$go_tudo" = 1 ]; then
    echo "teste-afetado: go.mod/api mudou: todo o Go."
    rodar pesado go test -race -count=1 ./... || status=1
  else
    # diretório do arquivo → pacote (sobe até achar uma pasta com .go)
    pacotes_tocados=""
    for d in $(printf '%s\n' "${go_dirs[@]}" | sort -u); do
      rel="${d#daemon}"; rel="${rel#/}"
      cur="$RAIZ/daemon/$rel"
      while [ "$cur" != "$RAIZ" ] && ! ls "$cur"/*.go >/dev/null 2>&1; do cur="$(dirname "$cur")"; done
      [ "$cur" = "$RAIZ" ] && continue
      [ -d "$cur" ] || continue
      ip=$(cd "$cur" && go list . 2>/dev/null | head -1) || true
      [ -n "$ip" ] && pacotes_tocados="$pacotes_tocados $ip"
    done
    if [ -z "${pacotes_tocados// }" ]; then
      echo "teste-afetado: nenhum pacote Go afetado."
    else
      # dependentes: qualquer pacote (ou binário de teste) cujo conjunto de dependências inclui um tocado
      afetados=$(go list -test -f '{{.ImportPath}}|{{join .Deps " "}}' ./... 2>/dev/null | awk -F'|' -v tocados="$pacotes_tocados" '
        function base(p) { sub(/ \[.*\]$/, "", p); sub(/\.test$/, "", p); return p }
        BEGIN { n = split(tocados, t, " "); for (i = 1; i <= n; i++) toc[t[i]] = 1 }
        { pk = base($1); if (pk in toc) { out[pk] = 1 }
          m = split($2, d, " "); for (i = 1; i <= m; i++) if (base(d[i]) in toc) { out[pk] = 1; break } }
        END { for (p in out) print p }' | sort -u)
      # só pacotes que existem no módulo (descarta _test externos e variantes)
      lista=$(go list ./... | grep -Fx -f <(printf '%s\n' $afetados) || true)
      n=$(printf '%s\n' "$lista" | sed '/^$/d' | wc -l | tr -d ' ')
      echo "teste-afetado: $n pacote(s) Go afetado(s)."
      modo=focado; [ "$n" -gt 5 ] && modo=pesado
      # shellcheck disable=SC2086
      rodar "$modo" go test -race -count=1 $lista || status=1
    fi
  fi
fi

if [ "$app_muda" = 1 ] && [ -f "$RAIZ/app/package.json" ]; then
  cd "$RAIZ/app"
  if [ "$app_tudo" = 1 ]; then
    echo "teste-afetado: docs/types.ts mudou: todo o vitest."
    rodar pesado pnpm vitest run || status=1
  else
    rodar focado pnpm vitest run --changed "$BASE" || status=1
  fi
fi
exit $status
