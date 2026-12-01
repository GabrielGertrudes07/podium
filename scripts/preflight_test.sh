#!/usr/bin/env bash
# Teste do scripts/preflight.sh (plano 56): honestidade do portão. Roda uma cópia do preflight sobre um módulo Go mínimo,
# com pnpm/npx falsos no PATH e o diretório do Electron apontado por PODIUM_ELECTRON_DIST.
set -uo pipefail
RAIZ="$(cd "$(dirname "$0")/.." && pwd)"
T=$(mktemp -d /tmp/pfXXXXXX)
trap 'rm -rf "$T"' EXIT
falhas=0
# o ambiente de quem chama (SEM_E2E, PODIUM_ELECTRON_DIST) não vaza para os casos: cada caso passa o que precisa
unset SEM_E2E PODIUM_ELECTRON_DIST
ok()  { echo "ok   - $1"; }
bad() { echo "FALHA - $1"; falhas=$((falhas+1)); }

R="$T/repo"
mkdir -p "$R/scripts/lib" "$R/daemon/cmd/podiumd" "$R/daemon/cmd/gerar-contrato" "$R/daemon/internal/cost" "$R/daemon/internal/accounts" "$R/docs" "$R/app" "$T/bin"
cp "$RAIZ/scripts/preflight.sh" "$RAIZ/scripts/suite-pesada.sh" "$R/scripts/"
cp "$RAIZ/scripts/lib/e2e-quarentena.mjs" "$R/scripts/lib/"
: > "$R/scripts/e2e-quarentena.txt"
for s in testar-instalador testar-instalar testar-medir-orquestracao testar-exportador suite-pesada_test teste-afetado_test preflight_test; do
  printf '#!/usr/bin/env bash\nexit 0\n' > "$R/scripts/$s.sh"
done
chmod +x "$R"/scripts/*.sh
printf 'module exemplo.test/daemon\n\ngo 1.21\n' > "$R/daemon/go.mod"
printf 'package main\n\nfunc main() {}\n' > "$R/daemon/cmd/podiumd/main.go"
printf 'package cost\n' > "$R/daemon/internal/cost/c.go"
printf 'package accounts\n' > "$R/daemon/internal/accounts/a.go"
echo '{}' > "$R/app/package.json"
# gerador falso do contrato (plano 71): grava "gerado" nos dois arquivos de -saida; docs/ do repositório de teste começa igual
cat > "$R/daemon/cmd/gerar-contrato/main.go" <<'G'
package main

import (
	"flag"
	"os"
	"path/filepath"
)

func main() {
	saida := flag.String("saida", "", "")
	flag.String("api", "", "")
	flag.String("docs", "", "")
	flag.Parse()
	for _, n := range []string{"types.ts", "API.md"} {
		if err := os.WriteFile(filepath.Join(*saida, n), []byte("gerado\n"), 0o644); err != nil {
			os.Exit(1)
		}
	}
}
G
mkdir -p "$R/daemon/internal/api"; printf 'package api\n' > "$R/daemon/internal/api/a.go"
echo gerado > "$R/docs/types.ts"; echo gerado > "$R/docs/API.md"
# pnpm e npx falsos: dão certo, a menos que PF_NPX_FALHA=1
printf '#!/usr/bin/env bash\nexit 0\n' > "$T/bin/pnpm"
# npx falso: grava o relatório JSON (PF_REL: ok | vazio | erro | spec) e sai 0, a menos que PF_NPX_FALHA=1
cat > "$T/bin/npx" <<'N'
#!/usr/bin/env bash
case "${PF_REL:-ok}" in
  ok)    echo '{"stats":{"expected":2,"unexpected":0,"flaky":0,"skipped":0},"suites":[],"errors":[]}' > "$PLAYWRIGHT_JSON_OUTPUT_NAME" ;;
  vazio) echo '{"stats":{"expected":0,"unexpected":0,"flaky":0,"skipped":0},"suites":[],"errors":[]}' > "$PLAYWRIGHT_JSON_OUTPUT_NAME" ;;
  erro)  echo '{"stats":{"expected":2,"unexpected":0,"flaky":0,"skipped":0},"suites":[],"errors":[{"message":"afterAll quebrou"}]}' > "$PLAYWRIGHT_JSON_OUTPUT_NAME" ;;
esac
[ "${PF_NPX_FALHA:-}" = 1 ] && exit 1
exit 0
N
printf 'bin/\n.podium/\n' > "$R/.gitignore"
chmod +x "$T/bin/pnpm" "$T/bin/npx"
git -C "$R" init -q -b main; git -C "$R" config user.email t@t; git -C "$R" config user.name t
git -C "$R" add -A; git -C "$R" commit -qm base

export PATH="$T/bin:$PATH" PODIUM_SUITES_DIR="$T/suites" PODIUM_SUITES_POLL=0.1
JSON="$R/.podium/preflight.json"
rodar() { rm -f "$JSON"; "$R/scripts/preflight.sh" > "$T/saida.txt" 2>&1; echo $?; }
campo() { python3 -I -c 'import json,sys;print(json.load(open(sys.argv[1]))[sys.argv[2]])' "$JSON" "$1"; }

# 1) sem o Electron: saída 3, "PARCIAL" e resultado parcial
rc=$(PODIUM_ELECTRON_DIST="$T/nao-existe" rodar)
if [ "$rc" = 3 ] && grep -q "preflight PARCIAL: app e2e" "$T/saida.txt" && [ "$(campo resultado)" = parcial ] && ! grep -q "^preflight ok" "$T/saida.txt"; then ok "sem Electron: saída 3, PARCIAL, resultado parcial, sem 'preflight ok'"; else bad "sem Electron (rc=$rc): $(tail -3 "$T/saida.txt")"; fi
python3 -I -c 'import json,sys;e=[x for x in json.load(open(sys.argv[1]))["etapas"] if x["nome"]=="app e2e"][0];sys.exit(0 if e["pulada"] and e["segundos"]==0 else 1)' "$JSON" && ok "etapa e2e registrada como pulada" || bad "etapa e2e não aparece como pulada"

# 2) SEM_E2E=1: saída 0, mas o arquivo segue parcial
rc=$(SEM_E2E=1 PODIUM_ELECTRON_DIST="$T/nao-existe" rodar)
if [ "$rc" = 0 ] && [ "$(campo resultado)" = parcial ] && grep -q "preflight PARCIAL" "$T/saida.txt"; then ok "SEM_E2E=1: saída 0, resultado parcial no arquivo"; else bad "SEM_E2E=1 (rc=$rc, resultado=$(campo resultado))"; fi

# 3) com o Electron e tudo verde: completo, sha do HEAD, saída 0
mkdir -p "$T/electron-dist"
rc=$(PODIUM_ELECTRON_DIST="$T/electron-dist" rodar)
if [ "$rc" = 0 ] && [ "$(campo resultado)" = completo ] && [ "$(campo sha)" = "$(git -C "$R" rev-parse HEAD)" ] && grep -q "^preflight ok" "$T/saida.txt"; then ok "completo: saída 0, resultado completo, sha do HEAD"; else bad "completo (rc=$rc, resultado=$(campo resultado)): $(tail -3 "$T/saida.txt")"; fi

# 4) e2e vermelho fora da quarentena: saída 1 e resultado falhou
rc=$(PF_NPX_FALHA=1 PODIUM_ELECTRON_DIST="$T/electron-dist" rodar)
if [ "$rc" = 1 ] && [ "$(campo resultado)" = falhou ]; then ok "e2e vermelho: saída 1, resultado falhou"; else bad "e2e vermelho (rc=$rc, resultado=$(campo resultado))"; fi

# 4b) relatório com erro geral / spec que não carrega, ou 0 testes executados: FALHA, nunca completo
rc=$(PF_REL=erro PODIUM_ELECTRON_DIST="$T/electron-dist" rodar)
if [ "$rc" = 1 ] && [ "$(campo resultado)" = falhou ]; then ok "erro geral do Playwright: saída 1, resultado falhou"; else bad "erro geral (rc=$rc, resultado=$(campo resultado))"; fi
rc=$(PF_REL=vazio PODIUM_ELECTRON_DIST="$T/electron-dist" rodar)
if [ "$rc" = 1 ] && [ "$(campo resultado)" = falhou ]; then ok "0 testes executados: saída 1, resultado falhou"; else bad "0 testes (rc=$rc, resultado=$(campo resultado))"; fi

# 4c) árvore suja: sujo=true e nunca "completo"; limpa: sujo=false
echo mudou > "$R/arquivo-sujo.txt"
rc=$(PODIUM_ELECTRON_DIST="$T/electron-dist" rodar)
if [ "$rc" = 0 ] && [ "$(campo sujo)" = True ] && [ "$(campo resultado)" = parcial ]; then ok "árvore suja: sujo=true e resultado parcial"; else bad "árvore suja (rc=$rc, sujo=$(campo sujo), resultado=$(campo resultado))"; fi
rm -f "$R/arquivo-sujo.txt"
rc=$(PODIUM_ELECTRON_DIST="$T/electron-dist" rodar)
if [ "$(campo sujo)" = False ] && [ "$(campo resultado)" = completo ]; then ok "árvore limpa: sujo=false e completo"; else bad "árvore limpa (sujo=$(campo sujo), resultado=$(campo resultado))"; fi

# 4d) contrato gerado (plano 71): campo mexido à mão no docs/types.ts, ou rota acrescentada à mão na tabela, derruba o preflight
echo "campo_a_mao: string;" >> "$R/docs/types.ts"
rc=$(PODIUM_ELECTRON_DIST="$T/electron-dist" rodar)
if [ "$rc" = 1 ] && [ "$(campo resultado)" = falhou ] && grep -q "preflight FALHOU na etapa: contrato gerado" "$T/saida.txt" && grep -q "rode go generate ./internal/api" "$T/saida.txt"; then ok "types.ts mexido à mão: saída 1, etapa 'contrato gerado' acusa e manda rodar go generate"; else bad "types.ts à mão (rc=$rc): $(tail -5 "$T/saida.txt")"; fi
echo gerado > "$R/docs/types.ts"
echo "| \`GET /a-mao\` | 200 | | escrita à mão |" >> "$R/docs/API.md"
rc=$(PODIUM_ELECTRON_DIST="$T/electron-dist" rodar)
if [ "$rc" = 1 ] && grep -q "docs/API.md difere do gerado" "$T/saida.txt"; then ok "tabela de rotas mexida à mão: saída 1"; else bad "API.md à mão (rc=$rc): $(tail -5 "$T/saida.txt")"; fi
echo gerado > "$R/docs/API.md"

# 5) quarentena: falha listada não barra; falha fora da quarentena barra; "não rodaram" são listados
cat > "$T/rel.json" <<'J'
{"stats":{"expected":3,"unexpected":2,"flaky":0,"skipped":1},"suites":[{"file":"a.spec.ts","specs":[
 {"title":"cenário velho","file":"a.spec.ts","tests":[{"status":"unexpected"}]},
 {"title":"cenário novo","file":"a.spec.ts","tests":[{"status":"unexpected"}]},
 {"title":"depois da falha","file":"a.spec.ts","tests":[{"status":"skipped"}]},
 {"title":"ok","file":"a.spec.ts","tests":[{"status":"expected"}]}]}]}
J
printf 'a.spec.ts | cenário velho | seletor quebrado | 2026-12-01 | plano 99\n' > "$T/q1.txt"
printf 'a.spec.ts | cenário velho | seletor quebrado | 2026-12-01 | plano 99\na.spec.ts | cenário novo | outro | 2026-12-01 | plano 98\n' > "$T/q2.txt"
node "$R/scripts/lib/e2e-quarentena.mjs" "$T/rel.json" "$T/q1.txt" > "$T/q.out"; r1=$?
node "$R/scripts/lib/e2e-quarentena.mjs" "$T/rel.json" "$T/q2.txt" > "$T/q2.out"; r2=$?
if [ "$r1" = 1 ] && grep -q "FALHOU fora da quarentena: a.spec.ts › cenário novo" "$T/q.out" && grep -q "QUARENTENA.*cenário velho" "$T/q.out"; then ok "falha fora da quarentena barra e a em quarentena é listada"; else bad "quarentena parcial (rc=$r1): $(cat "$T/q.out")"; fi
if [ "$r2" = 0 ] && grep -q "NÃO RODARAM" "$T/q2.out" && grep -q "depois da falha" "$T/q2.out"; then ok "tudo em quarentena não barra e lista o que não rodou"; else bad "quarentena total (rc=$r2): $(cat "$T/q2.out")"; fi

# relatório com erro geral e spec que não carrega, direto no script da quarentena
echo '{"stats":{"expected":1,"unexpected":0,"flaky":0,"skipped":0},"suites":[],"errors":[{"message":"spec não carregou"}]}' > "$T/rel-erro.json"
node "$R/scripts/lib/e2e-quarentena.mjs" "$T/rel-erro.json" "$T/q1.txt" > "$T/q3.out"; r3=$?
if [ "$r3" = 1 ] && grep -qi "erro geral" "$T/q3.out"; then ok "erro geral no relatório barra"; else bad "erro geral na quarentena (rc=$r3): $(cat "$T/q3.out")"; fi

[ "$falhas" -eq 0 ] && echo "preflight_test: tudo verde" || { echo "preflight_test: $falhas falha(s)"; exit 1; }
