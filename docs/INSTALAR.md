# Instalar o Podium num Mac (do zero)

Só macOS (Apple Silicon e Intel). O Podium é compilado do código-fonte na sua máquina: não há binário pronto para baixar.

## Pré-requisitos

| O quê | Como conferir | Como instalar |
|---|---|---|
| Ferramentas de Linha de Comando da Apple (git de verdade) | `xcode-select -p` | `xcode-select --install` |
| Go na versão de `daemon/go.mod` (hoje 1.27) ou mais nova | `go version` | `brew install go` ou https://go.dev/dl/ |
| Node 22.12 ou mais novo | `node -v` | `brew install node` ou https://nodejs.org |
| pnpm (a versão vem do `packageManager` de `app/package.json`) | `pnpm -v` | `brew install pnpm`, `npm install -g pnpm` ou `corepack enable` |
| Claude Code (e/ou Codex) com login feito | `claude --version` | https://claude.com/claude-code e `claude /login` |

O instalador confere cada item e, se faltar algum, para com a mensagem do que fazer.

## Instalar

```
git clone <endereço do repositório> podium
cd podium
scripts/instalar.sh
```

O que ele faz, nesta ordem (pode repetir quando quiser, é idempotente):

1. confere os pré-requisitos;
2. compila o daemon (`podiumd`, para a arquitetura do seu Mac) e o cliente, e baixa o binário do Electron se o pnpm não o trouxe;
3. **monta o `Podium.app`** (em `/Applications`; `~/Applications` se não houver permissão) a partir do `Electron.app` baixado: nome, versão (de `app/package.json`) e `CFBundleIdentifier` próprios (padrão `io.github.podium.app`; mude com `PODIUM_BUNDLE_ID=... scripts/instalar.sh`), ícone, sem pedidos de câmera, microfone ou Bluetooth, e assinatura ad hoc com identificador estável;
4. instala o daemon em `~/Library/Application Support/Podium/bin/podiumd` (também assinado ad hoc, com identificador estável) e o cliente web em `.../Podium/web`;
5. gera e carrega o LaunchAgent `com.podium.podiumd` (o daemon sobe no login e é religado se cair). O `PATH` do LaunchAgent inclui `~/.local/bin`, `~/.npm-global/bin`, `~/.bun/bin`, `/opt/homebrew/bin`, `/usr/local/bin` e o `PATH` do seu shell **no momento da instalação**: se você instalar o `claude` ou o `codex` depois, em outro lugar, rode `scripts/instalar.sh` de novo.

Opções: `--prefixo DIR` (app em `DIR/Podium.app`), `--sem-launchd` (gera o plist e não carrega), `--reiniciar-daemon` (se o daemon já roda, recarrega com o plist novo: **mata os `claude`/`codex` das sessões vivas**; sem a opção o daemon em uso nunca é reiniciado).

## Primeira abertura e Gatekeeper

O app é compilado aqui, então não vem com a marca de quarentena. Se mesmo assim o macOS disser que o app "não pode ser aberto" (por exemplo, se o repositório veio de um `.zip` baixado pelo navegador):

```
xattr -dr com.apple.quarantine /Applications/Podium.app
```

ou Ajustes do Sistema > Privacidade e Segurança > **Abrir mesmo assim**.

O macOS mostra um aviso de "item de segundo plano adicionado" por causa do LaunchAgent. Não o desligue em Ajustes > Geral > Itens de Início: sem ele o daemon não sobe. Se o `claude` for aberto numa pasta protegida (Documentos, Mesa, Downloads, iCloud), o macOS pergunta se o `podiumd` pode acessá-la; prefira projetos fora delas (ex.: `~/projetos`). A assinatura é ad hoc: depois de atualizar o daemon o macOS pode perguntar de novo.

## Atualizar

```
git pull
scripts/instalar-app-mac.sh
```

Recompila e remonta o app com o **mesmo** `CFBundleIdentifier` do app instalado (trocar o id perderia permissões e atalhos), guarda o app anterior em `~/Library/Application Support/Podium/backup-app/Podium-app-anterior` e troca o daemon por cópia atômica. **Não reinicia o daemon** (e não mexe no LaunchAgent): o daemon novo só vale no próximo reinício, que você decide com `scripts/instalar-app-mac.sh --reiniciar-daemon` quando não houver sessão viva. Detalhes: `docs/INSTALAR-APP-MAC.md`.

## Se uma sessão não abre

Erro `424 agent_not_found` ("claude não encontrado no PATH do daemon (PATH=...)"): o daemon não achou o binário. Ele procura no `PATH` do LaunchAgent e em `~/.local/bin`, `~/.npm-global/bin`, `~/.bun/bin`, `~/.claude/local`, `~/.volta/bin`, `/opt/homebrew/bin` e `/usr/local/bin`. Instale o agente e rode `scripts/instalar.sh` de novo. Log do daemon: `~/Library/Logs/Podium/podiumd.log`.

## Desinstalar

```
launchctl bootout gui/$(id -u)/com.podium.podiumd
rm ~/Library/LaunchAgents/com.podium.podiumd.plist
rm -rf /Applications/Podium.app
```

Os dados (banco, token, cliente web) ficam em `~/Library/Application Support/Podium` e os logs em `~/Library/Logs/Podium`: apague-os só se não quiser guardar o histórico das sessões.
