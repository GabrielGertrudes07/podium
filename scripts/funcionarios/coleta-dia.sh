#!/usr/bin/env bash
# Coleta do "relatório do dia de ontem" (plano 72, exemplo 2): só LEITURA. Imprime sessões e custos do dia (mesa.db aberto com mode=ro),
# PRs mexidos no dia (gh), commits do dia (git log) e o diff do COORDENACAO.md do dia. Saída ≤ 64 KB. Código 3 = nada aconteceu (sem novidade).
# Uso: coleta-dia.sh            (ontem, fuso de São Paulo)
# Variáveis: DIA=AAAA-MM-DD (outro dia), PODIUM_DB (padrão: o mesa.db real), REPO (padrão: pasta atual), GH_REPO (opcional, dono/nome).
set -uo pipefail
MAX=65536
DB="${PODIUM_DB:-$HOME/Library/Application Support/Podium/mesa.db}"
REPO="${REPO:-$PWD}"
if [ -z "${DIA:-}" ]; then
  DIA="$(TZ=America/Sao_Paulo date -v-1d +%F 2>/dev/null || TZ=America/Sao_Paulo date -d yesterday +%F)"
fi
case "$DIA" in [0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]) ;; *) echo "DIA inválido: $DIA" >&2; exit 1;; esac
# São Paulo = UTC-3 o ano todo (sem horário de verão desde 2019): o dia local vai de 03:00Z até 03:00Z do dia seguinte.
PROX="$(TZ=UTC date -j -v+1d -f %F "$DIA" +%F 2>/dev/null || TZ=UTC date -d "$DIA +1 day" +%F)"
INI="${DIA}T03:00:00Z"; FIM="${PROX}T03:00:00Z"
saida="$(mktemp)"; trap 'rm -f "$saida"' EXIT
vazio=1
{
  echo "# Dia $DIA (São Paulo; UTC $INI a $FIM)"
  echo
  echo "## Sessões e custos"
  if [ -r "$DB" ] && command -v sqlite3 >/dev/null; then
    s="$(sqlite3 -readonly -separator ' | ' "file:${DB}?mode=ro" "
      SELECT substr(created_at,12,5), title, agent, model, printf('US\$ %.2f', cost_usd), status
        FROM session WHERE created_at >= '$INI' AND created_at < '$FIM' ORDER BY created_at LIMIT 200;" 2>&1)"
    c="$(sqlite3 -readonly -separator ' | ' "file:${DB}?mode=ro" "
      SELECT printf('US\$ %.2f', COALESCE(sum(cost_usd),0)), count(*) FROM cost_message WHERE ts >= '$INI' AND ts < '$FIM';" 2>&1)"
    [ -n "$s" ] && vazio=0
    echo "${s:-(nenhuma sessão criada no dia)}"
    echo "Custo das mensagens do dia (US\$ | mensagens): $c"
  else
    echo "(mesa.db ilegível ou sqlite3 ausente)"
  fi
  echo
  echo "## PRs atualizados no dia"
  if command -v gh >/dev/null; then
    if p="$(cd "$REPO" 2>/dev/null && gh pr list ${GH_REPO:+--repo "$GH_REPO"} --state all --search "updated:${DIA}..${PROX}" --limit 50 \
         --json number,title,state,mergedAt --jq '.[] | "#\(.number) [\(.state)] \(.title) \(.mergedAt // "")"' 2>&1)"; then
      [ -n "$p" ] && vazio=0
    else
      p="(gh indisponível: $(printf %s "$p" | head -c 200 | tr '\n' ' '))"
    fi
    echo "${p:-(nenhum PR)}"
  else
    echo "(gh ausente)"
  fi
  echo
  echo "## Commits do dia"
  g="$(git -C "$REPO" log --since="$INI" --until="$FIM" --oneline -n 100 2>&1)"
  [ -n "$g" ] && vazio=0
  echo "${g:-(nenhum commit)}"
  echo
  echo "## Mudanças no COORDENACAO.md"
  d="$(git -C "$REPO" log --since="$INI" --until="$FIM" -p --format='--- %h %s' -- 'COORDENACAO.md' '*/COORDENACAO.md' 2>&1 | head -c 20000)"
  [ -n "$d" ] && vazio=0
  echo "${d:-(sem mudanças)}"
} > "$saida" 2>&1
head -c "$MAX" "$saida"
[ "$(wc -c < "$saida")" -gt "$MAX" ] && printf '\n\n[saída cortada em 64 KB]\n'
[ "$vazio" -eq 1 ] && exit 3
exit 0
