# Podium

Painel para orquestrar sessões de agentes de código (**Claude Code** e **Codex**) no Mac: uma lista de sessões com o estado de cada uma, uma fila "Precisa de você" para aprovar ou negar pedidos, orquestradoras que só delegam, executoras que fazem, histórico com busca e custo por conta e por modelo.

Duas peças, as duas locais:

- **`podiumd`** (Go): o daemon. Abre as sessões num terminal próprio, guarda tudo num SQLite (`mesa.db`) e ouve **só em `127.0.0.1:7420`**.
- **Podium.app** (Electron + React): a janela. O mesmo cliente roda como PWA no celular (opcional).

O estado de cada sessão vem de eventos (hooks do Claude Code e arquivos de sessão), nunca de leitura de tela. Nada sai da sua máquina: não há conta, servidor nem telemetria do Podium.

> Feito para uso próprio e publicado como está. Só macOS (13 ou mais novo), Apple Silicon ou Intel. Não há binário pronto: o Podium é compilado do código.

## Requisitos

| O quê | Para quê |
|---|---|
| macOS 13+ com **Xcode Command Line Tools** (`xcode-select --install`) | `git` e o compilador |
| **Go** na versão de `daemon/go.mod` | compilar o daemon |
| **Node** e **pnpm** (`corepack enable`) | compilar o app |
| **Claude Code** (`claude`) com login feito, e/ou **Codex** (`codex`) | as sessões que o Podium abre |

## Instalar

Passo a passo completo (pré-requisitos pelo Homebrew, Claude Code, Gatekeeper, atualizar, desinstalar, logs), escrito para uma pessoa ou para o Claude Code seguir: `LEIA-ME.md`. Resumo:

```
git clone https://github.com/GabrielGertrudes07/podium.git
cd podium
scripts/instalar.sh
```

O `scripts/instalar.sh` confere os requisitos (e diz o que falta, com o comando), compila o daemon e o app, monta o `Podium.app` em `/Applications` e liga o daemon como serviço do usuário (LaunchAgent `com.podium.podiumd`). Pode ser repetido: ele atualiza. Os detalhes de cada passo e as opções estão no começo do próprio script e em `docs/INSTALAR-APP-MAC.md`.

## Primeira abertura

1. Abra o **Podium** (Spotlight ou `/Applications`). Se o macOS disser que o app "não pode ser aberto" (o app é assinado só localmente), use **Ajustes do Sistema → Privacidade e Segurança → Abrir mesmo assim**, ou rode `xattr -dr com.apple.quarantine /Applications/Podium.app`.
2. O app lê sozinho o token em `~/Library/Application Support/Podium/token` e conecta ao daemon. Se aparecer "Conectar ao daemon", o serviço não está de pé: veja `docs/DAEMON.md`.
3. Cadastre uma conta (uma pasta de configuração do Claude Code ou do Codex) e abra a primeira sessão em **Nova sessão**.

## Permissões do macOS

- **Itens de segundo plano**: o daemon é um LaunchAgent; o macOS avisa na instalação. Se você o desligar em *Ajustes → Geral → Itens de Início*, o daemon para.
- **Pastas protegidas** (`~/Documents`, `~/Desktop`, `~/Downloads`, iCloud Drive, volumes externos): as sessões herdam a permissão do `podiumd`. Prefira projetos fora delas (por exemplo `~/projetos`) ou dê *Acesso Total ao Disco* ao daemon. A assinatura é local, então a permissão pode precisar ser dada de novo depois de uma atualização.
- **Chaveiro**: opcional, só para ler a cota de uso 5 h/7 d; o macOS pergunta na primeira leitura.
- Nenhuma permissão de câmera, microfone, acessibilidade ou automação é usada.

## Celular (opcional)

O cliente funciona como PWA no celular, falando com o seu Mac pelo Tailscale, sem abrir nada para a internet. Passo a passo em `docs/REMOTO.md`.

## Variáveis

Copie `.env.example` se quiser mudar algo (todas opcionais): `PODIUM_ADDR`, `PODIUM_DATA_DIR`, `PODIUM_WEB_DIR`, `PODIUM_ALLOWED_HOSTS`, `PODIUM_PUBLIC_URL`, `PODIUM_STALL_MIN`, `PODIUM_MAX_CHILDREN`, `PODIUM_PRICES`.

## Desinstalar

```
launchctl bootout gui/$(id -u)/com.podium.podiumd
rm -f ~/Library/LaunchAgents/com.podium.podiumd.plist
rm -rf /Applications/Podium.app
rm -rf "$HOME/Library/Application Support/Podium"   # apaga o banco e o histórico: só se quiser mesmo
```

## Desenvolver

```
cd daemon && go test ./... && go run ./cmd/podiumd        # daemon em 127.0.0.1:7420
cd daemon && go run ./cmd/podiumd --fake                  # daemon com dados de exemplo
cd app && pnpm install && pnpm test && pnpm build         # cliente
scripts/preflight.sh                                      # verificação completa
```

Guia para contribuir: `CLAUDE.md`. Contrato da API: `docs/API.md`. Decisões de stack: `docs/STACK.md`. Visual: `DESIGN.md`.

## Licença

MIT, em `LICENSE`.
