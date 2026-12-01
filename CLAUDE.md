# Podium

Plataforma para orquestrar sessões de agentes (Claude Code e Codex) no Mac. Stack e decisões: `docs/STACK.md`. Visual: `DESIGN.md`. Contrato da API: `docs/API.md`.

## Comandos
- Verificação completa (use antes de todo merge): `scripts/preflight.sh`
- Daemon: `cd daemon && go test ./... && go run ./cmd/podiumd` (`--fake` sobe com dados de exemplo)
- Cliente: `cd app && pnpm install && pnpm test && pnpm build` (e2e: `npx playwright test`)

## Convenções
- Go: `gofmt`, `go vet`, testes de tabela, sem dependência nova sem motivo no PR.
- Só o daemon escreve no SQLite; migrations versionadas e reversíveis.
- Status de sessão sempre por evento (hook ou arquivo de sessão), nunca por leitura de tela.
- O daemon nunca ouve em `0.0.0.0`.
- Sem segredo em log, resposta ou commit. Fixtures de teste usam valores falsos óbvios.
- Interface em português do Brasil; UTC no banco, `America/Sao_Paulo` na tela.
- Mudança de contrato (rota, evento, tipo): atualize `docs/API.md`, `daemon/internal/api/types.go` e `docs/types.ts` juntos.

## Cuidados
- Reiniciar o `podiumd` encerra os `claude`/`codex` das sessões vivas (elas voltam com resume, mas o turno em andamento se perde). Atualizações do instalador só reiniciam o serviço com `--reiniciar-daemon`.
- Branch e PR com `scripts/preflight.sh` verde; sem push direto na `main` (`git config core.hooksPath scripts/hooks` ativa a trava local).
- Teste que pega um defeito nomeado; não altere teste só para passar.
