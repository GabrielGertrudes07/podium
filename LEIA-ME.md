# Podium: instalar no Mac a partir do código

Guia para instalar o Podium num Mac com Apple Silicon (M1 a M4) compilando o código desta pasta. Foi escrito para uma pessoa **ou para o Claude Code** seguir: abra o Claude Code numa pasta qualquer, cole este arquivo e peça "instale o Podium seguindo este LEIA-ME". Quem executa deve rodar os comandos na ordem, parar no primeiro erro e mostrar a mensagem completa a quem pediu.

Não há binário pronto: o Podium é compilado na sua máquina. Nada sai dela (não há conta, servidor nem telemetria do Podium) e o daemon ouve só em `127.0.0.1:7420`.

> Regras para o Claude Code que executar isto: não use `sudo`; não rode `--reiniciar-daemon` sem a pessoa pedir (reiniciar encerra as sessões abertas); não apague `~/Library/Application Support/Podium` (guarda token e histórico); na dúvida, pergunte.

## 1. Pré-requisitos

Precisa de macOS 13 ou mais novo, internet e um usuário com permissão de administrador (só para o Homebrew e as Ferramentas da Apple).

1. **Ferramentas de Linha de Comando da Apple** (dão o `git` de verdade). Confira com `xcode-select -p`; se não existir, rode `xcode-select --install`, aceite a janela e espere terminar.
2. **Homebrew**. Confira com `brew --version`. Se faltar, use o comando de https://brew.sh (copie de lá; é o instalador oficial) e siga o que ele pedir no final para pôr o `brew` no PATH (`eval "$(/opt/homebrew/bin/brew shellenv)"` no `~/.zprofile`).
3. **Go, Node, pnpm e gh** (`gh` só se o repositório for privado):

   ```
   brew install go node pnpm gh
   ```

   Versões exigidas (o instalador confere e diz o que falta): **Go** igual ou mais novo que a linha `go` de `daemon/go.mod`; **Node 22.12 ou mais novo** (`node -v`); **pnpm** (a versão certa vem de `packageManager` em `app/package.json`; se o `pnpm` do brew reclamar, rode `corepack enable`). Se `go version` mostrar algo mais velho que `daemon/go.mod`, rode `brew upgrade go`.
4. **Claude Code**, instalado e com login feito. Comandos oficiais (https://code.claude.com/docs/en/setup), escolha um:

   ```
   curl -fsSL https://claude.ai/install.sh | bash
   ```

   ou `brew install --cask claude-code`. Depois **abra um terminal novo**, rode `claude` e siga o login no navegador (precisa de assinatura Pro, Max, Team ou Enterprise, ou conta Console). Confira com `claude --version`. Se o shell disser que `claude` não existe, a pasta onde o instalador o pôs ainda não está no PATH: veja "Fix your PATH" na página acima (o instalador nativo costuma usar `~/.local/bin`).

## 2. Baixar o código

Se ainda não tem a pasta (repositório público, não precisa de login):

```
git clone https://github.com/GabrielGertrudes07/podium.git
cd podium
```

Se recebeu a pasta por outro meio, entre nela (`cd podium`). Use uma pasta fora de Documentos, Mesa, Downloads e iCloud (por exemplo `~/projetos`).

## 3. Instalar

```
scripts/instalar.sh
```

Isso compila o daemon e o app (alguns minutos na primeira vez), monta o `/Applications/Podium.app` e liga o daemon como serviço do seu usuário (LaunchAgent `com.podium.podiumd`, sobe no login). Pode repetir sem medo. No final ele avisa se não achou o `claude`. O macOS mostrará um aviso de "item de segundo plano adicionado": é o daemon, não desligue.

Detalhes e opções (`--prefixo`, `--sem-launchd`): `docs/INSTALAR.md`.

## 4. Primeira abertura (Gatekeeper)

Abra o **Podium** pelo Spotlight. O app é montado na sua máquina e assinado só localmente; se o macOS disser que ele "não pode ser aberto", rode

```
xattr -dr com.apple.quarantine /Applications/Podium.app
```

ou vá em Ajustes do Sistema → Privacidade e Segurança → **Abrir mesmo assim**.

## 5. Primeiros passos

Ao abrir, o app mostra a tela **Primeiros passos** e só libera o resto quando o essencial está pronto: daemon no ar, o `claude` (ou `codex`) encontrado e uma **conta** cadastrada (uma conta é a pasta de configuração do agente; a do Claude Code costuma ser `~/.claude`, criada pelo login do passo 1). Siga os itens da tela; cada um diz o que fazer. Depois abra a primeira sessão em **Nova sessão**.

Se o `claude` foi instalado depois do Podium, ou em outro lugar, rode `scripts/instalar.sh` de novo para o daemon enxergá-lo.

**Chat e terminal.** Sessão nova do Claude abre em **chat** (mensagens, ferramentas em linha recolhida, diffs, perguntas e permissões como botões, prévia de artifacts); o Codex abre em terminal. A aba **Terminal** fica de reserva em toda sessão do Claude: é nela que ficam o `/login` e os comandos `/` que só existem no terminal do `claude`; troque o modo da sessão, use o que precisa e volte. Sessões que já existiam continuam no modo em que estavam. Para o daemon abrir tudo em terminal como antes, inicie o `podiumd` com `PODIUM_CHAT=0` (detalhes em `docs/DAEMON.md`).

## 6. Como saber se o daemon está rodando

```
curl -s http://127.0.0.1:7420/healthz && echo
launchctl print gui/$(id -u)/com.podium.podiumd | grep -E 'state|pid'
```

O primeiro deve responder; o segundo deve mostrar `state = running`.

## 7. Atualizar

```
cd podium
git pull
scripts/instalar-app-mac.sh
```

Recompila e remonta o app e troca o binário do daemon, mas **não reinicia o daemon** (reiniciar encerra as sessões abertas). Feche e abra o Podium para carregar o app novo. O daemon novo só vale no próximo reinício: quando não houver sessão importante aberta, rode `scripts/instalar-app-mac.sh --reiniciar-daemon`.

## 8. Desinstalar

```
launchctl bootout gui/$(id -u)/com.podium.podiumd
rm -f ~/Library/LaunchAgents/com.podium.podiumd.plist
rm -rf /Applications/Podium.app
```

Os dados (banco, token, histórico) ficam em `~/Library/Application Support/Podium` e os logs em `~/Library/Logs/Podium`. Para apagar tudo de vez: `rm -rf "$HOME/Library/Application Support/Podium" "$HOME/Library/Logs/Podium"`.

## 9. Logs e problemas

- Log do daemon: `~/Library/Logs/Podium/podiumd.log` (`tail -n 100` dele é o que mandar ao dono em caso de erro).
- Erro `424 agent_not_found` ao abrir sessão: o daemon não achou o `claude`. Instale/ajuste o PATH e rode `scripts/instalar.sh` de novo.
- Se o macOS perguntar se o `podiumd` pode acessar uma pasta (Documentos, Mesa, Downloads), permita ou use um projeto fora delas. Como a assinatura é local, a pergunta pode voltar depois de uma atualização.
- Tela "Conectar ao daemon": o serviço não está de pé. Veja `docs/DAEMON.md` e o log acima.
