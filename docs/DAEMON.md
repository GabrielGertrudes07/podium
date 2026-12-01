# Daemon (podiumd): operação

## Dados e logs
- Dados: `~/Library/Application Support/Podium` (`PODIUM_DATA_DIR` muda; testes usam pasta temporária): `mesa.db`, `token` (600), `accounts.json`, `claude-hooks.json`, `hook.sock` (600).
- Logs sob launchd: `~/Library/Logs/Podium/podiumd.log`.
- Escuta só em `127.0.0.1` (`PODIUM_ADDR`, padrão `127.0.0.1:7420`); `0.0.0.0` é recusado.

## Chat é o padrão (planos 67a–67f)
- Sessão NOVA de Claude (tela, orquestradora e filhas do `criar_sessao`) abre em **chat** (`claude -p` em stream-json, lançado pelo próprio daemon); o Codex segue em terminal. `PODIUM_CHAT=0` no ambiente do `podiumd` desliga o chat e volta tudo ao terminal. Se o `claude` instalado não fala o protocolo (checagem de capacidades), a sessão nova abre em terminal e o log diz a causa; pedir `mode: "chat"` de propósito dá `424 chat_unsupported`.
- Sessões que já existiam NÃO mudam de modo. Mover de conta, fork, Renovar, autoretomada e o relançamento do reinício mantêm o modo da sessão; a troca ida e volta é `POST /v1/sessions/{id}/mode` (encerra e retoma com `--resume`).
- A conversa mora no jsonl do claude (o daemon guarda só um anel em memória para reconectar), então custo, Renovar e histórico são os mesmos do terminal. Status continua por evento (hooks).
- **O que fica na aba Terminal (reserva):** `/login` (o Podium nunca toca a credencial), menus e comandos `/` que só existem na TUI, e qualquer coisa que dependa da tela do claude. Troque o modo da sessão para usá-los e volte depois.
- **Atualizou o `claude`?** O protocolo de controle do stream-json não é documentado na CLI: depois de atualizar, rode `scripts/smoke-chat.sh`; se falhar, sessões novas caem em terminal com o motivo no log.
- Reiniciar o `podiumd` mata os `claude` de todas as sessões (chat ou terminal): reinicie sem sessão viva.

## Reinício
- `SIGTERM`/`SIGINT`: o daemon para de aceitar conexões, mata os processos dos agentes e **mantém as sessões vivas no banco**.
- Ao subir, cada sessão viva volta com resume (Claude: `--resume <id>`; Codex: `codex resume <id>`) e fica `parada` até o próximo evento. Resume que falha encerra a sessão com o motivo.
- **O que se perde:** o turno que estava em andamento. A resposta parcial some; o prompt do dono continua na conversa. Medido no Claude real (resposta perdida, prompt preservado). No Codex o mecanismo é o mesmo (processo morto e relançado com resume), mas a perda do turno **não foi medida**; o resume e o input depois do reinício foram provados com o Codex real.
- Reiniciar várias vezes seguidas é seguro (teste `TestReinicioDuasVezesSeguidasMantemUmaSoSessaoViva`).

## Rodar sob launchd
`podiumd install` **só gera** o plist (padrão: `<data-dir>/com.podium.podiumd.plist`; `--out` escolhe o arquivo, `--print` escreve na tela) e cria a pasta de logs. Não carrega nada. Quem liga é o dono:

```
cp "$HOME/Library/Application Support/Podium/com.podium.podiumd.plist" ~/Library/LaunchAgents/
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.podium.podiumd.plist
# desligar
launchctl bootout gui/$(id -u)/com.podium.podiumd && rm ~/Library/LaunchAgents/com.podium.podiumd.plist
```

O plist passa `PODIUM_SOB_LAUNCHD=1` (plano 33): é a única prova, aceita pela guarda da pasta real, de que o processo é o daemon do launchd; o daemon lê e remove a variável (e `XPC_*`) do próprio ambiente, então nenhuma sessão a herda. Plist gerado antes do plano 33 não a tem: regere com `scripts/instalar.sh` antes de reiniciar o daemon. O plist tem `RunAtLoad`, `KeepAlive`, `ThrottleInterval` 10 s e um `PATH` que inclui `/opt/homebrew/bin` (o launchd começa com PATH mínimo e o daemon precisa achar `claude` e `codex`). Gere o plist com o binário no lugar definitivo: o caminho absoluto dele fica gravado.

## Repouso do Mac (plano 10)
Enquanto houver sessão `ativa`, o daemon mantém um `/usr/bin/caffeinate -i -w <pid do daemon>` (impede o repouso por inatividade; a tela pode apagar). Confere a cada 15 s; solta 1 min depois da última sessão ativa; se o daemon morrer, o `caffeinate` sai junto (`-w`). Falha ao contar sessões mantém o estado; falha ao iniciar o `caffeinate` tenta de novo no próximo ciclo; se o próprio `caffeinate` morrer sozinho (kill externo, crash), o Keeper percebe no ciclo seguinte e sobe outro enquanto houver sessão ativa (plano 73; antes achava que seguia segurando e o Mac dormia). Código e testes: `daemon/internal/awake` (`TestKeeper`, `TestKeeperFalhaAoIniciarTentaDeNovo`). Sessão `parada` não segura o Mac acordado (decisão: só turno em andamento ou agente em segundo plano).

### Chave "Tela acesa" (plano 32)
À parte do repouso automático acima, o cabeçalho do app tem a chave **Tela acesa**: ligada, o daemon mantém um processo próprio `/usr/bin/caffeinate -d -w <pid do daemon>` (impede a **tela** de apagar). Os dois não se conhecem: desligar a chave não mexe no `caffeinate -i` do keeper e vice-versa.
- **Rotas:** `GET` e `PUT /v1/awake/display` (corpo `{"ligado": true|false}`; resposta `{ligado, rodando, erro}`; token mestre). `ligado` é o desejo, `rodando` é o processo vivo de verdade.
- **Persistência:** o desejo fica na tabela `meta` do `mesa.db` (chave `tela_acesa`, `1`/`0`), **sem migration nova** (a tabela de configuração já existia). Sobrevive a reinício do daemon e do Mac: ao subir, se estava ligada, religa.
- **Idempotência:** ligar de novo não sobe um segundo processo; desligar mata e espera sair; o desejo é gravado antes de agir (se o banco não grava, nada muda e a API devolve 500).
- **Processo que morre sozinho** (kill externo): o daemon confere a cada 15 s e religa. A primeira queda religa na hora; quedas seguidas recuam (5 s, 10 s, 20 s... até 5 min); processo que ficou vivo por 1 min zera a conta. Enquanto não volta, `rodando: false` e `erro` preenchido (o app mostra o estado de erro). Falha ao subir o `caffeinate` também não derruba a chamada: `ligado: true`, `rodando: false`, `erro`.
- **Encerramento do daemon:** o processo é morto, o desejo continua no banco; se o daemon for morto à força, o `-w` faz o `caffeinate` sair junto.
- Código e testes: `daemon/internal/awake/tela.go` (`TestTela*`, `TestMetaStore*`).

## Custo
O daemon abre o mesmo `mesa.db` com a conexão do custo (plano 06), serve `/v1/cost/*` atrás do token e roda o coletor a cada 60 s (somente leitura das transcrições em `~/.claude/projects` e `~/.codex/sessions`). Custo e contexto de cada sessão aparecem no objeto `Session` e em `cost.updated`.

## Limitações conhecidas (revisão independente do PR #5; sem correção nesta fase)
- **Sessão sem conversa gravada no reinício:** sessão Claude criada sem prompt, ou sessão Codex cujo id da conversa nunca foi descoberto, ainda não tem conversa para retomar. No reinício o `resume` falha e a sessão é encerrada com o motivo "não voltou após reinício". Não foi medido com agente real. Evitar: mande um primeiro prompt antes de reiniciar o daemon.
- **Neto do agente segurando o PTY:** se um processo filho do agente continuar com o terminal aberto depois de o agente sair, o `Wait` pode demorar a terminar.
- **Stream do terminal no fim do processo:** o cliente pode receber "reconecte" em vez da mensagem `exit` (os assinantes fecham um instante antes do sinal de fim).
- **`podiumd install`:** o `PATH` e as variáveis `PODIUM_*` do shell onde o comando rodou entram no plist. Confira o arquivo antes de carregá-lo.
- **Banco:** o store registra migrations em `schema_migration` e o custo em `schema_migrations` (tabelas distintas, mesmo `mesa.db`). Escritas das duas conexões usam transação imediata e espera de 30 s.

## Contas (plano 03)
- `accounts.json` (modo 600) mapeia o id da conta: `name`, `provider` (`anthropic` padrão ou `openai`), `order`, `claude_config_dir`, `codex_home`. Campos de pasta vazios = pasta padrão do agente (`~/.claude`, `~/.codex`); o `CLAUDE_CONFIG_DIR` só é exportado quando a conta tem pasta própria. **Nenhum segredo**: o token de cota é lido do Keychain (`Claude Code-credentials-<sha256 do config dir>`) só na hora da consulta. Campos desconhecidos num `accounts.json` antigo são ignorados ao carregar.
- **Cadastro de contas (plano 53):** aba Contas do app, `POST/PATCH/DELETE /v1/accounts` ou `podiumd accounts list|add|rename|remove`. Um registro único em memória (`accounts.Registry`: mutex, escrita atômica em modo 600, `flock` em `accounts.json.lock`, releitura quando o arquivo muda por fora) alimenta launcher, cota, lista e coletor de custo: conta nova vale **sem reiniciar o daemon**. Pasta própria de uma conta nova: `<data-dir>/contas/<id>` (modo 700). `podiumd accounts add --own-folder` e `--dir <pasta>` escolhem a pasta; o CLI usa a API do daemon quando ele responde em `PODIUM_ADDR` (e então vale a trava de sessão viva) e grava o arquivo direto quando não. Remover **não apaga** a pasta de login. O login (plano 72) é feito pelo daemon com o binário oficial: «Fazer login» no app chama `POST /v1/accounts/{id}/login`, que roda `claude auth login --claudeai` (ou `codex login`) na pasta da conta; o agente abre o navegador deste Mac, a janela do app mostra o link e, no Claude, recebe o código do fim do login, que vai pela entrada padrão do processo sem ser guardado nem registrado. Token de acesso vencido em conta parada é renovado pelo próprio claude da conta (`claude -p` mínimo, no máximo 1 vez a cada 6 h por conta).
- Sem `accounts.json` nenhuma sessão abre (o daemon avisa no log): cadastre pela aba Contas.
- Cota: tabela `cost_quota` do plano 06 (não há segunda cópia), TTL de 5 min, recuo por 429 e último valor com `degradada`. Medido: 1 consulta real ao provedor (28/11), valor conferido contra a tela de uso do provedor; duas chamadas seguidas fizeram 1 só consulta. Não medido: o comportamento do provedor sob 429 real (só servidor falso).

## Fila (plano 05)
- **Protocolo:** `PermissionRequest` é bloqueante. O `podiumd hook` manda o evento ao daemon pelo `hook.sock` e **espera** a decisão (`Gate`/`SendWait`); imprime `allow` ou `deny` no formato do Claude.
- **Timeout:** o hook declara 3600 s (`PermissionTimeoutSeconds`); o daemon expira o pedido em 30 min (`queue.DefaultTimeout`) e **nega**. Expirar nunca aprova.
- **Fechamento (`reason`):** `dono`, `expirou`, `sessao_encerrada`, `daemon_reiniciou`, `terminal` (o dono respondeu no terminal e o hook morreu; decidir depois dá 409).
- **Reinício:** ao subir, `ResetPending` fecha como `daemon_reiniciou` o que ficou pendente (os hooks morreram com o daemon anterior).
- **Perguntas** (`AskUserQuestion`) entram na fila como `kind: pergunta` e não são decididas pelo Podium (400). **Codex** não tem evento de aprovação: fila não suportada.
- **Risco** por tabela em `internal/queue/risk.go`; a confirmação extra do risco alto é do cliente. Comando com variável no começo (`VAR=x cmd`), `rg --pre`, `sort -o`, `uniq ENTRADA SAÍDA`, `git ... --output` e `git grep -O` saem de "só lê" (revisão Opus, rodada 1).
- **Limitações da fila (revisão Opus, rodada 1; sem correção nesta fase):** (a) um `PostToolUse` de qualquer ferramenta da sessão fecha como `terminal` todos os pedidos de aprovação pendentes dela, mesmo de outra ferramenta em paralelo ou de subagente com o mesmo `session_id`: nada é executado sem o dono (o hook responde "sem decisão"), mas o pedido some da fila e o histórico mostra aprovação que ninguém deu; (b) dois pedidos de permissão idênticos e simultâneos caem no mesmo item, e uma aprovação libera os dois.
- Migration `0500_queue`. Eventos `queue.added` e `queue.decided`. Rotas em `docs/API.md`.
- **Pedido da orquestradora (`kind: pedido_orquestradora`, item E):** a orquestradora pede ao dono algo que só ele decide (ex.: passar do limite de executoras) pela ferramenta MCP `pedir_ao_dono` (que chama `POST /v1/queue/requests` com o token de escopo e espera a resposta por `GET /v1/queue/{id}`). Regras: o token de escopo só cria pedido da própria sessão e só lê o próprio pedido (outro ou inexistente: 404 igual); **nunca decide** (`/decide` e a lista dão 403 ao escopo, só o token do dono alcança). Texto até 2000 bytes (UTF-8 válido), mesmo texto pendente não duplica, no máximo 5 pendentes por sessão (429). Risco sempre `baixo` e prévia fixa: o texto é do agente e nunca vira "efeito" descrito pelo daemon. Expira em 30 min e **nega**; sessão encerrada ou reinício do daemon fecham como negado. Eventos soltos da própria orquestradora (`PostToolUse`, `Stop`...) **não** fecham o pedido (só fecham aprovações de ferramenta; sem isso o daemon aprovaria o pedido sozinho). Aprovar **não executa nada**: só responde à orquestradora, que decide o que fazer; `queue.Options.OnDecided` segue como gancho opcional para uma ação futura. No app, o texto aparece como texto puro e a notificação do sistema usa o aviso fixo de aprovação (sem o texto do pedido).
- **Pedido para virar orquestradora (`kind: virar_orquestradora`, plano 71):** a triagem do plano 58 deixou de marcar sozinha. `tornar_orquestradora` (MCP) chama `POST /v1/sessions/{id}/orchestrate`, que cria o item na fila (`queue.PedirVirar`, chave por sessão, um pendente por sessão, prazo de 30 min como o `pedido_orquestradora`) e espera a resposta por `GET /v1/queue/{id}` até `timeout_s`. O app mostra o cartão "Virar orquestradora" com o motivo, o que é uma orquestradora e os botões "Virar orquestradora" e "Continuar aqui". Aprovado: `OnDecided` (só decisão do dono, em goroutine por causa do lock da fila) chama `Manager.PedidoVirarDecidido`, que marca **sem reiniciar** a sessão. Recusado pelo dono: `recusouVirar[id]` (em memória) bloqueia novo pedido até o próximo prompt do dono (`status.UserPrompt`); o agente recebe "o dono recusou, não peça de novo". Vencido ou sessão encerrada: nada é marcado e nada fica bloqueado. A migration `7100_virar_orquestradora` recria `queue_item` para o CHECK aceitar o kind novo (o down remove esses itens). Ao desmarcar, o item `virar_orquestradora` não conta como pendência da sessão.
