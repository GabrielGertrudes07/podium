#!/usr/bin/env bash
# Teste do scripts/teste-afetado.sh (plano 56): usa um repositório git temporário com um módulo Go mínimo e --dry-run.
set -uo pipefail
RAIZ="$(cd "$(dirname "$0")/.." && pwd)"
T=$(mktemp -d /tmp/taXXXXXX)
trap 'rm -rf "$T"' EXIT
falhas=0
ok()  { echo "ok   - $1"; }
bad() { echo "FALHA - $1"; falhas=$((falhas+1)); }

R="$T/repo"
mkdir -p "$R/scripts" "$R/daemon/internal/api" "$R/daemon/internal/web" "$R/daemon/internal/solto" "$R/daemon/internal/topo" "$R/app/src" "$R/docs"
cp "$RAIZ/scripts/teste-afetado.sh" "$RAIZ/scripts/suite-pesada.sh" "$R/scripts/"
cd "$R"
git init -q -b main
git config user.email t@t; git config user.name t
printf 'module exemplo.test/daemon\n\ngo 1.21\n' > daemon/go.mod
printf 'package api\n\nfunc A() int { return 1 }\n' > daemon/internal/api/api.go
printf 'package web\n\nimport "exemplo.test/daemon/internal/api"\n\nfunc W() int { return api.A() }\n' > daemon/internal/web/web.go
printf 'package topo\n\nimport "exemplo.test/daemon/internal/web"\n\nfunc T() int { return web.W() }\n' > daemon/internal/topo/topo.go
printf 'package solto\n\nfunc S() int { return 2 }\n' > daemon/internal/solto/solto.go
echo '{}' > app/package.json; echo 'x' > app/src/a.ts; echo 'doc' > docs/a.md; echo 'export {}' > docs/types.ts
git add -A; git commit -qm base

saida() { bash scripts/teste-afetado.sh --dry-run main 2>&1; }

# 1) só app/ → sem go test
git checkout -q -b so-app; echo 'y' >> app/src/a.ts; git commit -qam app
s=$(saida)
if ! grep -q "go test" <<<"$s" && grep -q "pnpm vitest run --changed main" <<<"$s"; then ok "só app/: vitest --changed e nenhum go test"; else bad "só app/ errado: $s"; fi

# 2) internal/api → inclui os dependentes (web, topo), não o solto; focado (sem semáforo)
git checkout -q main; git checkout -q -b mexe-api; echo '// x' >> daemon/internal/api/api.go; git commit -qam api
s=$(saida)
if grep -q "go test -race -count=1" <<<"$s" && grep -q "internal/api" <<<"$s" && grep -q "internal/web" <<<"$s" && grep -q "internal/topo" <<<"$s" && ! grep -q "internal/solto" <<<"$s" && ! grep -q "suite-pesada" <<<"$s" && ! grep -q vitest <<<"$s"; then ok "internal/api: inclui web e topo, exclui solto, sem semáforo, sem vitest"; else bad "internal/api errado: $s"; fi

# 3) só docs/*.md → nada
git checkout -q main; git checkout -q -b so-docs; echo 'mais' >> docs/a.md; git commit -qam docs
s=$(saida)
if ! grep -q "go test\|vitest" <<<"$s" && grep -q "nada a rodar" <<<"$s"; then ok "só docs/*.md: não roda nada e diz isso"; else bad "só docs errado: $s"; fi

# 4) go.mod → tudo, pelo semáforo
git checkout -q main; git checkout -q -b mexe-gomod; echo '// c' >> daemon/go.mod; git commit -qam gomod
s=$(saida)
if grep -q "suite-pesada.sh go test -race -count=1 ./..." <<<"$s"; then ok "go.mod: todo o Go, pelo semáforo"; else bad "go.mod errado: $s"; fi

# 5) docs/types.ts → todo o vitest, pelo semáforo, sem go test
git checkout -q main; git checkout -q -b mexe-types; echo '// t' >> docs/types.ts; git commit -qam types
s=$(saida)
if grep -q "suite-pesada.sh pnpm vitest run" <<<"$s" && ! grep -q "go test" <<<"$s"; then ok "docs/types.ts: todo o vitest, pelo semáforo"; else bad "types.ts errado: $s"; fi

# 6) alteração não commitada também conta
git checkout -q main; echo '// w' >> daemon/internal/solto/solto.go
s=$(saida)
if grep -q "internal/solto" <<<"$s"; then ok "alteração não commitada entra no diff"; else bad "não commitada ignorada: $s"; fi

[ "$falhas" -eq 0 ] && echo "teste-afetado_test: tudo verde" || { echo "teste-afetado_test: $falhas falha(s)"; exit 1; }
