#!/usr/bin/env bash
# Laboratório de economia de tokens (plano 23): roda a MESMA tarefa N vezes por braço num clone descartável do Podium
# e grava custo, chamadas, contexto máximo e se a tarefa passou. Nada toca o ~/.claude, as contas do Podium ou o repositório.
#
# Braços: base | rtk | toolsearch | serena | todos
# Tarefas: achar (ler e explicar onde o daemon marca precisa_voce) | corrigir (consertar um teste Go quebrado num clone)
#
# Uso:
#   lab-tokens.sh preparar                      # config de cada braço + clone-modelo (serena indexada) em /tmp
#   lab-tokens.sh rodar <braco> <tarefa> <n>    # uma execução (resultado em $RES/<braco>__<tarefa>__<n>)
#   lab-tokens.sh matriz [N]                    # todos os braços x tarefas x N execuções (padrão 3); pula as já feitas
#   lab-tokens.sh resumo                        # tabela em Markdown
#   lab-tokens.sh xray-ligar | xray-desligar    # proxy cost-xray em 127.0.0.1 (medição pontual)
#   lab-tokens.sh xray-limpar                   # apaga as capturas do proxy
#   lab-tokens.sh limpar                        # apaga clones e configs descartáveis (mantém resultados)
#
# Variáveis: LAB (padrão ~/.local/podium-lab), RES (resultados), MODELO (padrão sonnet), ESFORCO (padrão medium),
#   TETO_USD (padrão 15, soma de todas as execuções), TETO_RUN_USD (padrão 1.5 por execução), XRAY=1 (passa pelo proxy).
# Credencial: ANTHROPIC_API_KEY vem de ~/.config/credenciais/anthropic.env na hora (nunca copiada, nunca em log).
set -euo pipefail

REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
LAB="${LAB:-$HOME/.local/podium-lab}"
RES="${RES:-$LAB/resultados}"
TMP="${LAB_TMP:-/tmp/lab-tokens}"
MODELO="${MODELO:-sonnet}"
ESFORCO="${ESFORCO:-medium}"
TETO_USD="${TETO_USD:-15}"
TETO_RUN_USD="${TETO_RUN_USD:-1.5}"
XRAY_PORTA="${XRAY_PORTA:-8788}"
BRACOS=(base rtk toolsearch serena todos)
TAREFAS=(achar corrigir)
CRED="$HOME/.config/credenciais/anthropic.env"

die() { echo "lab-tokens: $*" >&2; exit 1; }

PROMPT_achar='No diretório daemon/ deste repositório: onde o daemon decide que uma sessão está em "precisa_voce"? Responda em até 10 linhas, citando arquivo e função de cada ponto, e grave a resposta em RESPOSTA.md na raiz do repositório. Não altere nenhum outro arquivo.'
PROMPT_corrigir='Em daemon/, o teste "go test ./internal/status" está falhando. Ache a causa e corrija no código de produção (não altere nenhum arquivo *_test.go). Ao terminar, rode o teste e confirme que passou.'

tem_rtk()  { [[ "$1" == rtk || "$1" == todos ]]; }
tem_ts()   { [[ "$1" == toolsearch || "$1" == todos ]]; }
tem_ser()  { [[ "$1" == serena || "$1" == todos ]]; }

config_dir() { echo "$TMP/config-$1"; }

# Config de laboratório de um braço: sem o login/contas/CLAUDE.md do dono; só o que o braço liga.
montar_config() {
  local b="$1" c; c="$(config_dir "$b")"
  rm -rf "$c"; mkdir -p "$c"
  echo '{}' > "$c/settings.json"
  if tem_rtk "$b"; then
    # rtk init -g respeita CLAUDE_CONFIG_DIR e HOME: os dois apontam para o laboratório (nunca para a conta real).
    HOME="$LAB/fakehome" CLAUDE_CONFIG_DIR="$c" "$LAB/bin/rtk-real" init -g --auto-patch >/dev/null
    # o hook chama o shim (HOME falso do rtk), que está no PATH da execução
  fi
  if tem_ser "$b"; then
    cat > "$c/mcp-serena.json" <<E
{"mcpServers":{"serena":{"command":"$LAB/bin/serena","args":["start-mcp-server","--context","claude-code","--project-from-cwd","--enable-web-dashboard","false","--open-web-dashboard","false"],"env":{"SERENA_HOME":"$LAB/serena-home","PATH":"$LAB/bin:$PATH"}}}}
E
  fi
}

preparar() {
  [[ -x "$LAB/bin/rtk-real" ]] || die "rtk não instalado em $LAB/bin (ver docs do plano 23)"
  mkdir -p "$TMP" "$RES"
  for b in "${BRACOS[@]}"; do montar_config "$b"; done
  rm -rf "$TMP/modelo" "$TMP/modelo-serena"
  git clone -q --no-hardlinks "$REPO" "$TMP/modelo"
  (cd "$TMP/modelo/daemon" && go build ./... && go vet ./internal/status >/dev/null) # aquece o cache do Go
  cp -R "$TMP/modelo" "$TMP/modelo-serena"
  (cd "$TMP/modelo-serena" && SERENA_HOME="$LAB/serena-home" PATH="$LAB/bin:$PATH" "$LAB/bin/serena" project index --language go >/dev/null 2>&1) \
    || echo "aviso: serena project index falhou; a serena indexa sozinha na primeira consulta" >&2
  echo "preparado: $TMP (modelo @ $(git -C "$TMP/modelo" rev-parse --short HEAD))"
}

# Bug injetado: o Stop deixa de limpar a aprovação aberta (o status fica preso em precisa_voce).
injetar_bug() {
  python3 -I - "$1/daemon/internal/status/status.go" <<'E'
import sys
p = sys.argv[1]
s = open(p, encoding="utf-8").read()
a = "\tcase Stop, IdlePrompt:\n\t\tn.Turn, n.Pending, n.Approval = false, false, false\n"
b = "\tcase Stop, IdlePrompt:\n\t\tn.Turn, n.Pending = false, false\n"
assert a in s, "trecho do status.go mudou: atualize injetar_bug"
open(p, "w", encoding="utf-8").write(s.replace(a, b))
E
  git -C "$1" -c user.name=lab -c user.email=lab@localhost commit -qam "lab: bug injetado"
}

# Verificação automática: 1 = passou.
verificar() {
  local tarefa="$1" d="$2" suja
  suja="$(git -C "$d" status --porcelain | grep -v -E '^\?\? \.serena/?$' || true)"
  case "$tarefa" in
    achar)
      [[ -s "$d/RESPOSTA.md" ]] || { echo 0; return; }
      # só RESPOSTA.md pode ter mudado
      [[ "$(echo "$suja" | grep -v 'RESPOSTA.md' | grep -c . || true)" == 0 ]] || { echo 0; return; }
      grep -q 'status\.go' "$d/RESPOSTA.md" && grep -q -E 'Status|Apply' "$d/RESPOSTA.md" \
        && grep -q -i -E 'permission|AskUserQuestion|QuestionTools|Hold|aprova' "$d/RESPOSTA.md" && echo 1 || echo 0 ;;
    corrigir)
      if git -C "$d" diff --name-only HEAD | grep -q '_test\.go$'; then echo 0; return; fi
      (cd "$d/daemon" && go test -count=1 ./internal/status >/dev/null 2>&1) && echo 1 || echo 0 ;;
    *) echo 0 ;;
  esac
}

gasto_total() {
  python3 -I - "$RES" <<'E'
import glob, json, sys
print(sum(json.load(open(p)).get("custo_usd", 0) for p in glob.glob(sys.argv[1] + "/*/metricas.json")))
E
}

rodar() {
  local b="$1" t="$2" n="$3" id="${1}__${2}__${3}"
  [[ " ${BRACOS[*]} " == *" $b "* ]] || die "braço inválido: $b"
  [[ " ${TAREFAS[*]} " == *" $t "* ]] || die "tarefa inválida: $t"
  [[ -d "$(config_dir "$b")" && -d "$TMP/modelo" ]] || die "rode 'preparar' antes"
  [[ -s "$CRED" ]] || die "sem $CRED"
  local gasto; gasto="$(gasto_total)"
  python3 -I -c "import sys; sys.exit(0 if float('$gasto') + float('$TETO_RUN_USD') <= float('$TETO_USD') else 1)" \
    || die "teto de US\$ $TETO_USD atingido (gasto US\$ $gasto): parar e registrar"

  local out="$RES/$id" d="$TMP/runs/$id"
  rm -rf "$out" "$d"; mkdir -p "$out" "$TMP/runs"
  if tem_ser "$b"; then cp -R "$TMP/modelo-serena" "$d"; else cp -R "$TMP/modelo" "$d"; fi
  # Adoção documentada da serena: sem uma linha no CLAUDE.md do projeto o agente segue com grep/cat e ignora o MCP (provado no smoke).
  if tem_ser "$b"; then
    printf '\n## Navegação no código\nPara achar e ler código use as ferramentas da serena (get_symbols_overview, find_symbol, find_referencing_symbols) antes de grep ou de ler arquivo inteiro.\n' >> "$d/CLAUDE.md"
    git -C "$d" -c user.name=lab -c user.email=lab@localhost commit -qam "lab: instrução da serena"
  fi
  [[ "$t" == corrigir ]] && injetar_bug "$d"
  local prompt_var="PROMPT_$t"

  local args=(-p "${!prompt_var}" --model "$MODELO" --effort "$ESFORCO" --dangerously-skip-permissions
    --output-format json --max-budget-usd "$TETO_RUN_USD")
  tem_ser "$b" && args+=(--strict-mcp-config --mcp-config "$(config_dir "$b")/mcp-serena.json")

  local ts=false; tem_ts "$b" && ts=true
  local envs=(CLAUDE_CONFIG_DIR="$(config_dir "$b")" ENABLE_TOOL_SEARCH="$ts" DISABLE_AUTOUPDATER=1 SERENA_HOME="$LAB/serena-home")
  tem_rtk "$b" && envs+=(PATH="$LAB/bin:$PATH")
  tem_ser "$b" && ! tem_rtk "$b" && envs+=(PATH="$LAB/bin:$PATH")
  [[ "${XRAY:-}" == 1 ]] && envs+=(ANTHROPIC_BASE_URL="http://127.0.0.1:$XRAY_PORTA")

  # A chave entra só no ambiente do processo filho; o log guarda apenas o que o claude imprime.
  set +e
  ( cd "$d" && set -a && . "$CRED" && set +a && env -u CLAUDE_CODE_ENTRYPOINT -u CLAUDECODE -u CLAUDE_CODE_SESSION_ID -u CLAUDE_CODE_CHILD_SESSION \
      -u CLAUDE_CODE_EXECPATH -u PODIUM_SESSION_ID -u PODIUM_HOOK_SOCK -u CLAUDE_EFFORT "${envs[@]}" claude "${args[@]}" ) \
    > "$out/saida.json" 2> "$out/erro.txt"
  local rc=$?
  set -e
  echo "$rc" > "$out/rc.txt"
  verificar "$t" "$d" > "$out/passou.txt"
  (cd "$d" && git diff HEAD --stat > "$out/diff.txt" 2>/dev/null; true)
  [[ -f "$d/RESPOSTA.md" ]] && cp "$d/RESPOSTA.md" "$out/RESPOSTA.md"
  python3 -I "$REPO/scripts/lab_tokens_metricas.py" run "$out" "$(config_dir "$b")" | python3 -I -c "
import json,sys; m=json.load(sys.stdin)
print('%-28s US\$ %.3f chamadas %s ctx_max %s passou %s' % ('$id', m['custo_usd'], m['chamadas'], m['contexto_max'], m['passou']))"
  rm -rf "$d"
}

matriz() {
  local N="${1:-3}" i b t
  for i in $(seq 1 "$N"); do
    for t in "${TAREFAS[@]}"; do
      for b in "${BRACOS[@]}"; do
        [[ -s "$RES/${b}__${t}__${i}/metricas.json" ]] && continue
        rodar "$b" "$t" "$i" || echo "falhou: $b $t $i" >&2
      done
    done
  done
}

xray_ligar() {
  [[ -x "$LAB/venv/bin/mitmdump" ]] || die "mitmdump não instalado em $LAB/venv"
  mkdir -p "$LAB/xray-home"
  [[ -f "$LAB/xray.pid" ]] && kill -0 "$(cat "$LAB/xray.pid")" 2>/dev/null && { echo "proxy já ligado (pid $(cat "$LAB/xray.pid"))"; return; }
  # HOME do proxy = pasta do laboratório: as capturas ficam em $LAB/xray-home/.cost-xray. Só 127.0.0.1.
  HOME="$LAB/xray-home" nohup "$LAB/venv/bin/mitmdump" --listen-host 127.0.0.1 --mode "reverse:https://api.anthropic.com" \
    -p "$XRAY_PORTA" -s "$LAB/cost-xray/cost_xray/addon.py" > "$LAB/xray.log" 2>&1 &
  echo $! > "$LAB/xray.pid"
  sleep 3
  kill -0 "$(cat "$LAB/xray.pid")" 2>/dev/null || die "proxy não subiu (ver $LAB/xray.log)"
  echo "proxy em 127.0.0.1:$XRAY_PORTA (pid $(cat "$LAB/xray.pid")); use XRAY=1"
}

xray_desligar() {
  if [[ -f "$LAB/xray.pid" ]]; then
    local p; p="$(cat "$LAB/xray.pid")"
    kill "$p" 2>/dev/null || true  # só o pid salvo, nunca pkill -f
    rm -f "$LAB/xray.pid"
  fi
  echo "proxy desligado"
}

xray_limpar() {
  xray_desligar
  rm -rf "$LAB/xray-home/.cost-xray" "$LAB/xray.log"
  echo "capturas apagadas"
}

limpar() { rm -rf "$TMP"; echo "removido $TMP (resultados ficam em $RES)"; }

case "${1:-}" in
  preparar) preparar ;;
  rodar) [[ $# -eq 4 ]] || die "uso: rodar <braco> <tarefa> <n>"; rodar "$2" "$3" "$4" ;;
  matriz) matriz "${2:-3}" ;;
  resumo) python3 -I "$REPO/scripts/lab_tokens_metricas.py" resumo "$RES" ;;
  xray-ligar) xray_ligar ;;
  xray-desligar) xray_desligar ;;
  xray-limpar) xray_limpar ;;
  limpar) limpar ;;
  *) sed -n 2,22p "${BASH_SOURCE[0]}"; exit 2 ;;
esac
