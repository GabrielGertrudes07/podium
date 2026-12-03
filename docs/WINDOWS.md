# Podium no Windows e no Mac: auditoria de todas as funcionalidades (desenho, plano 234)

Pedido do dono (03/12/2026): o Podium precisa rodar no Windows além do Mac, **num repositório só**. Este documento é **só
desenho**: inventário do que é específico de macOS/Unix (com `arquivo:linha`), matriz funcionalidade × Mac × Windows, terminal
embutido, estratégia de código, teste/CI, empacotamento, planos de implementação e perguntas ao dono. Nenhum código de produto muda
aqui. Convive com `docs/STACK.md` ("Infra": hoje só macOS), `docs/AGENTES.md` (adaptadores plugáveis, plano 189; risco 10 já previa
Windows) e o desenho das Configurações (plano 203; o plano E tira os hábitos da máquina do dono).

Regras que o desenho não negocia (as mesmas do Mac):
- Status **sempre por evento** (hook, arquivo de sessão), nunca por leitura de tela. ConPTY não muda isso.
- O daemon nunca ouve em `0.0.0.0`; só o daemon escreve no SQLite.
- Sessões sobrevivem à janela: o dono dos PTYs continua sendo o **daemon Go**, nunca o Electron.
- A trava "sou o daemon do supervisor" (hoje `PODIUM_SOB_LAUNCHD`) e a instância única (`podiumd.lock`) têm equivalente no Windows
  antes de qualquer socket, banco ou porta.
- Nada de segredo em log, argv ou banco em texto puro; permissão de arquivo "só o dono" tem equivalente real (ACL), não só `chmod`.

Legenda de evidência: **provado** (rodado nesta máquina agora), **código** (lido no repositório, `arquivo:linha`), **doc**
(documentação ou issue pública, não rodado), **não confirmado** (precisa de prova numa máquina Windows: plano W2).

---

## 1. Inventário: o que é específico de macOS/Unix

### 1.1 Prova de compilação (provado, 02/12/2026)

Numa cópia do `daemon/` em `/tmp` (o repositório não foi tocado), `GOOS=windows GOARCH=amd64 go build ./...` falha **só** em
pontos de `syscall` Unix. Trocando esses pontos por stubs na cópia, o daemon inteiro **compila** para Windows. Ou seja: o problema
não é de compilação, é de **comportamento em tempo de execução** (PTY, processos, sockets, caminhos, supervisão).

| Erro de compilação no Windows | Onde (`arquivo:linha`) |
|---|---|
| `syscall.Kill` (grupo de processos por `-pid`) | `internal/session/process.go:281,287`, `internal/session/chatrunner.go:252,258`, `internal/preview/preview.go:351,355,359,438,443,450`, `internal/funcionario/exec.go:252`, `internal/accounts/loginflow.go:294`, `internal/ciclo/prontoquando.go:397`, `cmd/podiumd/main.go:827` |
| `SysProcAttr{Setpgid: true}` | `internal/session/chatrunner.go:156`, `internal/preview/preview.go:186`, `internal/funcionario/exec.go:278`, `internal/funcionario/analista.go:253`, `internal/accounts/loginflow.go:103`, `internal/ciclo/prontoquando.go:396` |
| `syscall.Flock` / `LOCK_*` / `EWOULDBLOCK` | `cmd/podiumd/instancia.go:26,30,32` (trava `podiumd.lock`), `internal/accounts/registry.go:154,158` |
| `syscall.Umask` | `internal/hook/umask_unix.go:7-8` (nome `_unix` sem build tag: compila em todo SO e quebra no Windows) |
| `syscall.Statfs` | `internal/store/backup_diario.go:63-67` (espaço livre antes do backup) |
| `syscall.O_NOFOLLOW` | `internal/anexo/anexo.go:213`, `internal/ciclo/coordenacao.go:39,97` |

Testes (`GOOS=windows go vet ./...` na cópia): `syscall.Mkfifo` em `internal/setup/setup_test.go:283`, `syscall.Stat_t` em
`cmd/podiumd/subida_test.go:110`; e **27 arquivos de teste** escrevem binários falsos com `#!/bin/sh` (29 ocorrências), que não
executam no Windows nativo.

Hoje não há **nenhum** arquivo `_darwin.go`/`_windows.go`/`_unix.go` com build tag de SO no daemon; as únicas build tags são
`privado` (export público) e `race`. O `creack/pty v1.1.24` compila no Windows, mas o `StartWithSize` de lá devolve
`ErrUnsupported` (`$GOMODCACHE/github.com/creack/pty@v1.1.24/start_windows.go`): o terminal **compila e não funciona**.

O SQLite é `modernc.org/sqlite` (Go puro, sem cgo: `daemon/go.mod`): compila e roda no Windows sem toolchain C.

### 1.2 Daemon: subida, supervisão e instância (código)

| O que | Onde | Por que é Mac |
|---|---|---|
| Plist do LaunchAgent (`RunAtLoad`, `KeepAlive`, `ThrottleInterval`, `ProcessType`, logs) | `cmd/podiumd/install.go:19,47,58-68,93-175` | launchd; `PATH` padrão com `/opt/homebrew/bin` (`:19`) |
| Marcador `PODIUM_SOB_LAUNCHD` e limpeza de `XPC_*` | `cmd/podiumd/main.go:77-88`, `internal/session/process.go:312-313`, `internal/preview/preview.go:112`, `internal/renew/renew.go:246`, `internal/accounts/renovar.go:144` | prova de "sou o daemon do launchd" |
| Pasta de dados real e recusa sem `PODIUM_DATA_DIR` | `cmd/podiumd/main.go:48,96-109` | `~/Library/Application Support/Podium` |
| Logs | `cmd/podiumd/install.go:137,167` | `~/Library/Logs/Podium` |
| Instância única | `cmd/podiumd/instancia.go:26-32` | `flock` |
| Encerramento por sinal | `cmd/podiumd/main.go:725` (`SIGINT`/`SIGTERM`), `:827` (`Sair` = `SIGTERM` para si), `cmd/podiumd/mcp.go:35,64` | launchd para com `SIGTERM`; no Windows não há `SIGTERM` entre processos |
| Reinício e troca de binário | `internal/reinicio/reinicio.go:626` (`os.Rename` sobre o executável), pacote `internal/versao` (SHA-256 do executável) | sobrescrever o `.exe` em execução falha no Windows |
| Diagnóstico do serviço | `internal/setup/setup.go:330-348` (`launchctl print gui/<uid>/…`) | launchctl |
| Via rápida instala o app | `internal/ciclo/viarapida.go:640` (`bash scripts/instalar-app-mac.sh --so-cliente`) | script de Mac |

### 1.3 Daemon: terminal, processos e sinais (código)

| O que | Onde | Por que é Unix |
|---|---|---|
| PTY das sessões (modo terminal) | `internal/session/process.go:13,59` (`pty.StartWithSize`), `:253` (`pty.Setsize`) | `creack/pty` = `forkpty`; no Windows, `ErrUnsupported` |
| PTY do login de conectores | `internal/conectores/login.go:13,73` | idem |
| Parar sessão: `SIGTERM` no grupo, `SIGKILL` após a carência | `internal/session/process.go:281-287` | `kill(-pgid)`; o filho é líder de sessão (o `forkpty` faz `setsid`) |
| Modo chat (Claude `stream-json`) | `internal/session/chatrunner.go:140-160` (pipes, **sem PTY**), `:156,252,258` (grupo) | só o grupo de processos é Unix: o chat **não precisa de ConPTY** |
| Prévias (servidor de dev do projeto) | `internal/preview/preview.go:183` (`sh -c`), `:186,351-359,438-450` (grupo, `kill(pid,0)`), `:454` (`ps -o lstart=`) | `sh`, `ps`, sinais |
| Portas em escuta das prévias | `internal/preview/escuta.go:33` (`lsof -nP -iTCP -sTCP:LISTEN`), `:73` (`ps -axo pid=,pgid=`) | `lsof` e `ps` não existem no Windows |
| Funcionários/rotinas | `internal/funcionario/exec.go:274` (`/bin/sh -c`), `:278-312` (grupo), `:404-410` (env mínimo `PATH`, `HOME`, `LANG`, `TZ`), `internal/funcionario/conversa.go:564,588-594`, `internal/funcionario/analista.go:253-283` | `sh`, `HOME`, env mínimo sem `SystemRoot`/`USERPROFILE` |
| Login oficial do agente | `internal/accounts/loginflow.go:103,294` | grupo |
| "Pronto quando" (comando de verificação) | `internal/ciclo/prontoquando.go:385-397` | grupo |
| Preparar worktree | `internal/session/worktree_setup.go:359` (`sh -c cfg.Preparar`) | `sh` |

### 1.4 Daemon: sockets, hooks e MCP (código)

| O que | Onde | Observação |
|---|---|---|
| `hook.sock` (AF_UNIX) | `internal/hook/hook.go:91` (caminho), `:200-225` (`net.Listen("unix")`, `umask 0177`, `chmod 0600`), `:249` (vigia), `:388` (cliente do hook) | Go suporta `unix` no Windows 10 1803+; `chmod` no Windows só mexe no bit somente-leitura (não é ACL) |
| Comando do hook gravado no settings do Claude | `internal/hook/settings.go:21` (`shellQuote` com aspas simples POSIX), `:42` (`'<exe>' hook <evento>`) | depende de qual shell o Claude Code usa para hooks no Windows (Git Bash: **doc**, ver 3.4) |
| Cliente do hook | `cmd/podiumd/hook.go:24`, `cmd/podiumd/main.go:120` | o próprio `podiumd hook <evento>`: Go, portátil |
| Settings do MCP | `internal/launcher/launcher.go:389` (`os.TempDir()/podium-mcp-settings`) | portátil |
| MCP da orquestradora | `cmd/podiumd/mcp.go` (stdio + HTTP para `127.0.0.1`) | portátil, salvo os sinais de `:35,64` |

### 1.5 Daemon: repouso, credenciais, contas, caminhos (código)

| O que | Onde | Por que é Mac |
|---|---|---|
| Impedir repouso com sessão ativa | `internal/awake/awake.go:1,120-123` (`/usr/bin/caffeinate -i -w <pid>`), `internal/session/reconciliar.go:19` | caffeinate |
| "Tela acesa" | `internal/awake/tela.go:15-245` (`caffeinate -d -w <pid>`), `internal/api/types.go:973` | caffeinate |
| Token do Claude para a cota | `internal/accounts/keychain.go:21-57` (`/usr/bin/security`, serviço do Keychain por config dir), `internal/cost/quota.go:47-59,283-292`, `internal/api/types.go:604,643` | Keychain |
| Diagnóstico: Keychain e Acesso Total ao Disco | `internal/setup/setup.go:27-46,127-138,239-247` (Keychain), `:47,54,353` (`x-apple.systempreferences…Privacy_AllFiles`), `:165` (mensagem "neste Mac", `/opt/homebrew/bin`) | TCC/Keychain do macOS |
| Cofre de credenciais | `internal/credencial/cofre.go:113,150-153,226,241` (`~/.config/credenciais`, `0700`/`0600`, rename atômico) | permissão POSIX |
| Banco, backup e migrations | `internal/store/store.go:42`, `internal/store/backup_diario.go:149,186,190`, `internal/store/migrate.go:212,226` (`0700`/`0600`) | permissão POSIX |
| Registro de contas | `internal/accounts/registry.go:154-189` (`flock` + rename) | flock |
| Binários dos agentes | `internal/agentbin/agentbin.go:27-33` (`/opt/homebrew/bin`, `/usr/local/bin`, `~/.local/bin`) | caminhos do Homebrew; no Windows falta `PATHEXT` (`.exe`, `.cmd`) |
| Somente-leitura (analista, entrega): pastas negadas ao agente | `internal/launcher/launcher.go:96-115` (`~/Library/Application Support/Podium`, regra `Read(/` + `ToSlash` + `/**)`) | caminho de Mac e sintaxe `//C:/…` não provada no Windows |
| Expansão de `~/` e "caminho absoluto = começa com `/`" | `cmd/podiumd/main.go:157`, `internal/session/pasta.go:32`, `internal/launcher/launcher.go:32`, `internal/accounts/keychain.go:36`, `internal/setup/setup.go:405`, `internal/fscomplete/fscomplete.go:80-82`, `internal/session/chatnormal.go:297`, `internal/session/chatlocal.go:41`, `internal/funcionario/leitor.go:131`, `internal/funcionario/service.go:318`, `internal/remoto/borda.go:97` (URL: ok), `internal/artifact/embutir.go:60` (URL: ok) | `C:\…` não começa com `/`; o autocompletar não conhece unidades |
| Classificador de risco da fila | `internal/queue/risk.go:68,89,96-100`, `internal/queue/risk_rm.go:50,204,342` (`/tmp`, `/private/tmp`) | só conhece comandos POSIX (`rm`, `launchctl`, `sh`); não conhece `Remove-Item`, `del`, `rmdir /s`, `powershell -c` |
| Anexos e coordenação sem seguir symlink | `internal/anexo/anexo.go:213`, `internal/ciclo/coordenacao.go:39,97` | `O_NOFOLLOW` |
| Fuso `America/Sao_Paulo` | desenho das Configurações, fuso | **não afeta** o Windows (usa a base IANA embutida do Go) |

Portável sem mudança (código): transcrições do Claude achadas por glob do id da sessão (`cmd/podiumd/transcript.go:31`), raízes de
custo (`internal/cost/collector.go:51`), rollout do Codex (`internal/codex/rollout.go:100`), git/gh por `exec` (`internal/git`,
`internal/mapa/mapa.go:254`), push Web (`internal/push`), borda remota (`cmd/podiumd/remoto.go:30`, o `tailscale serve` existe no
Windows), WebSocket (`coder/websocket`), SQLite (`modernc`).

### 1.6 App Electron e cliente React (código)

| O que | Onde | Por que é Mac |
|---|---|---|
| Pasta de dados do daemon | `app/electron/main.cjs:25` | `~/Library/Application Support/Podium` fixo |
| Abrir a pasta no editor | `app/electron/acoes.cjs:5-13,64-69` (`open -a <App>`) | `open -a` |
| Abrir Ajustes do sistema | `app/electron/acoes.cjs:19-20` (`x-apple.systempreferences:…`) | URL do macOS |
| Foto HEIC | `app/electron/foto.cjs:1-5` (`nativeImage` lê HEIC pelo macOS), `app/src/lib/foto.ts:61,73` | o `nativeImage` do Windows não decodifica HEIC |
| Dock e ciclo da janela | `app/electron/main.cjs:142` (`app.dock?.hide()`), `:295` (`window-all-closed` sai fora do Mac) | no Windows fechar a janela fecha o app (o daemon segue vivo) |
| Notificações | `app/src/lib/notify.ts:151` (`new Notification`) | no Windows o Electron precisa de `app.setAppUserModelId` e atalho no Menu Iniciar (**doc**) |
| Atalhos e rótulos `⌘` | `app/src/App.tsx:490-509,789-864` (`metaKey`), 16 ocorrências de `⌘` em 8 arquivos, `app/src/lib/tour.ts:57` | `Cmd+K` já aceita `Ctrl+K`, mas `App.tsx:509` deixa `Ctrl+K` dentro do terminal ir para o agente: no Windows a paleta fica inalcançável com o terminal focado |
| Copiar/colar no terminal | `app/src/components/TerminalView.tsx:88-95` (só `Ctrl+Q` é interceptado), `:195-197` (`Cmd+V` de imagem) | no Mac copiar é `Cmd+C`; no Windows `Ctrl+C` = interromper o agente. Risco de interromper turno querendo copiar |
| Caminhos no cliente | `app/src/lib/pastas.ts:6,11,30,41` (`~/`, `/`), `app/src/components/PastaProjeto.tsx:38,423`, `app/src/lib/chat/ferramentas.ts:14`, `app/src/components/NewSessionDialog.tsx:71` (`~/` padrão) | separador `/` |
| Textos "neste Mac", Keychain, caffeinate | `app/src/lib/setup.ts:30,44,51,57-58`, `app/src/lib/api.ts:174,574,593,599,624,669,828,879`, `app/src/hooks/useSetup.ts:14` | texto |

### 1.7 Scripts e testes (código)

| O que | Onde | Por que é Mac |
|---|---|---|
| Instalador | `scripts/instalar.sh:5-129` (`codesign`, `plutil`, `ditto`, `/Applications`, `launchctl bootstrap`, `xattr` de quarentena), `scripts/lib/instalacao.sh:21-78` (`PlistBuddy`, `ditto`, `codesign --deep -s -`) | monta o `.app` à mão a partir do Electron do pnpm; não há `electron-builder` |
| Atualizar o app do dono | `scripts/instalar-app-mac.sh:13-109` (`mdimport`, plist, reinício) | idem |
| Esqueleto do Electron para testes | `scripts/lib/esqueleto-electron.sh:3-30` (`Info.plist`) | idem |
| Verificação | `scripts/preflight.sh:72,85` (`mktemp -d /tmp/…`), `scripts/teste-afetado.sh:67`, `scripts/suite-pesada.sh:4-60` (vagas em `${TMPDIR}` com `mkdir` atômico) | bash puro: roda no Git Bash; sem `launchctl` |
| Export público | `scripts/exportar-publico.sh` | bash; a build tag `privado` é ortogonal ao SO (`privado && windows` funciona) |
| e2e | `app/playwright.config.ts:4` (modo oculto, sem Dock), `app/e2e/*.spec.ts` (11 arquivos) | o Playwright dirige Electron no Windows (**doc**); o "sem roubar foco" do `modo-teste.cjs` precisa de prova |
| CI | não existe `.github/workflows`: tudo roda no Mac pelo `scripts/preflight.sh` | não há runner Windows |

---

## 2. Matriz funcionalidade × Mac × Windows

Risco: **baixo** (troca local, teste simples), **médio** (comportamento muda, precisa de prova no Windows), **alto** (segurança,
perda de sessão/dado ou sem equivalente direto).

| # | Funcionalidade | Afeta? | Mac hoje | Windows | Equivalente técnico | Risco |
|---|---|---|---|---|---|---|
| 1 | Compilação do daemon | Sim | `go build` | falha em 9 pontos de `syscall` (1.1) | arquivos `_unix.go`/`_windows.go` atrás de um pacote `internal/plataforma` | baixo |
| 2 | Terminal embutido (PTY) | Sim | `creack/pty` (`forkpty`), `process.go:59,253` | `ErrUnsupported` | ConPTY (`CreatePseudoConsole`, `ResizePseudoConsole`, `ClosePseudoConsole`) via `golang.org/x/sys/windows` (já é dependência indireta) | alto |
| 3 | Modo chat do Claude | Pouco | pipes, `chatrunner.go:140-160` | pipes funcionam | só o encerramento do grupo muda (linha 14) | baixo |
| 4 | `claude`/`codex` no Windows | Sim | binário no `PATH`/Homebrew, `agentbin.go:27-33` | `claude.exe` (instalador nativo, exige Git for Windows: **doc**), `codex` nativo com sandbox próprio (**doc**), npm instala `*.cmd` | resolver com `PATHEXT`; `.cmd` passa por `cmd.exe` (o Go já escapa desde 2024); diretórios do Windows (`%USERPROFILE%\.local\bin`, `%APPDATA%\npm`, `%LOCALAPPDATA%\Programs`) | médio |
| 5 | Subida e supervisão do daemon | Sim | LaunchAgent com `KeepAlive`, `install.go` | não há launchd | **Tarefa agendada por usuário "ao fazer logon"** com reinício em falha (equivale ao LaunchAgent: roda na sessão do usuário, com perfil, rede e credenciais dele). Serviço do Windows roda na sessão 0, fora do perfil do usuário: descartado | alto |
| 6 | Trava da pasta real (`PODIUM_SOB_LAUNCHD`) | Sim | env só do plist, removida do próprio ambiente, `main.go:77-109` | Tarefa agendada não passa env por ação | argumento `--sob-supervisor` que só a tarefa passa (argv não é herdado pelos filhos); `XPC_*` não existe. Mesma semântica: trava contra acidente (go run, teste), não contra atacante | médio |
| 7 | Instância única (`podiumd.lock`) | Sim | `flock`, `instancia.go:26` | sem `flock` | `LockFileEx` (`x/sys/windows`), liberado pelo SO quando o processo morre | baixo |
| 8 | Encerramento gracioso do daemon | Sim | `SIGTERM` do launchd, `main.go:725,827` | "Encerrar" da tarefa = `TerminateProcess` (sem aviso) | rota local autenticada `POST /v1/sistema/encerrar` (o `Sair` interno vira chamada direta, sem sinal) + `os.Interrupt` quando houver console; o script de parada usa a rota, nunca `taskkill /f` | alto |
| 9 | Reinício e troca do binário | Sim | `os.Rename` sobre o executável, `reinicio.go:626`; launchd sobe de novo | não dá para sobrescrever `.exe` em execução | renomear o `.exe` vivo para `.old` (permitido) e gravar o novo no lugar; quem sobe de novo é a tarefa (reinício em falha) ou o próprio daemon antes de sair; apagar `.old` na subida seguinte | alto |
| 10 | `hook.sock` | Sim | AF_UNIX, `umask 0177`, `chmod 0600`, `hook.go:200-225` | AF_UNIX existe (Win10 1803+); `chmod` não protege | manter AF_UNIX dentro de `%LOCALAPPDATA%\Podium` (ACL herdada: usuário, SYSTEM, Administradores = o mesmo alcance de `root` no Mac) **e** gravar DACL protegida só do usuário na pasta. Named pipe só se a prova do W2 falhar (meio-fechamento `CloseWrite` e limite de 108 bytes do caminho: **não confirmado**) | médio |
| 11 | Hooks do Claude Code | Sim | `'<exe>' hook <evento>` com aspas POSIX, `settings.go:21,42` | o Claude roda hooks pelo Git Bash (issue pública, **doc**; precisa de `CLAUDE_CODE_GIT_BASH_PATH` em algumas instalações) | caminho do `.exe` em forma `C:/…` (barras normais) entre aspas simples funciona no bash; prova obrigatória no W2; se o Claude usar outro shell, gerar o comando por shell | alto |
| 12 | Status do Codex | Pouco | arquivo de rollout em `~/.codex/sessions`, `codex/rollout.go:100` | mesmo formato em `%USERPROFILE%\.codex` (**não confirmado**) | `UserHomeDir` já resolve `USERPROFILE` | médio |
| 13 | MCP da orquestradora | Pouco | `podiumd mcp` stdio + HTTP local | igual | só os sinais de `mcp.go:35,64` (`os.Interrupt` basta) | baixo |
| 14 | Matar processo e grupo (sessão, chat, prévia, rotina, login, pronto-quando) | Sim | `Setpgid` + `kill(-pgid)` em 7 arquivos (1.1) | sem grupos POSIX | **Job Object** por processo com `KILL_ON_JOB_CLOSE`: criar suspenso, pôr no job, retomar (sem corrida com netos); "SIGTERM" = `CTRL_BREAK_EVENT` (processo criado com `CREATE_NEW_PROCESS_GROUP`) ou `ClosePseudoConsole` no ConPTY; "SIGKILL" = `TerminateJobObject` | alto |
| 15 | Impedir repouso e "Tela acesa" | Sim | `caffeinate -i/-d -w <pid>`, `awake.go:123`, `tela.go:245` | sem caffeinate | `SetThreadExecutionState(ES_CONTINUOUS\|ES_SYSTEM_REQUIRED[\|ES_DISPLAY_REQUIRED])` numa goroutine presa à thread (`LockOSThread`); morre junto com o daemon (o `-w` vem de graça). Não impede tampa fechada nem Modern Standby (igual ao Mac) | baixo |
| 16 | Pasta de dados e logs | Sim | `~/Library/Application Support/Podium`, `~/Library/Logs/Podium` | não existe | `%LOCALAPPDATA%\Podium` e `%LOCALAPPDATA%\Podium\Logs` (Local, não Roaming: banco, socket e binário não podem sincronizar). Daemon (`main.go:48,109`) e Electron (`main.cjs:25`) resolvem pelo mesmo pacote | médio |
| 17 | Cofre de credenciais | Sim | `~/.config/credenciais` com `0700`/`0600`, `cofre.go:150-226` | `chmod` vira só "somente leitura" | mesma pasta no perfil + DACL protegida só do usuário (`SetNamedSecurityInfo`), conferida na leitura (recusa se outro principal tem acesso). DPAPI fica como melhoria | alto |
| 18 | Login e cota do Claude | Sim | token lido do Keychain via `/usr/bin/security`, `keychain.go:21-57` | o Claude Code fora do Mac guarda o login em arquivo no config dir (**não confirmado**: a pesquisa não achou fonte oficial) | `Token` atrás de interface: Keychain no Mac, arquivo do config dir no Windows; o item "Keychain" do diagnóstico some no Windows | médio |
| 19 | Contas (`CLAUDE_CONFIG_DIR`, `CODEX_HOME`) | Pouco | pastas `~/.claude-*`, `~/.codex-*` | iguais sob `%USERPROFILE%` | `expand("~/")` em 7 pontos (1.5) passa a aceitar `~\` e caminhos com unidade | baixo |
| 20 | Transcrições e custo | Não | glob por id, `transcript.go:31`, `collector.go:51` | o Claude codifica a pasta do projeto como `C--Users-…` (nome da pasta não importa: busca é por id) | nenhum | baixo |
| 21 | Caminhos: separador, `~`, raiz, maiúsculas, longo | Sim | `/`, `HasPrefix(p, "/")` em 11 pontos, `fscomplete.go:80-82`, `pastas.ts:6,11` | `C:\`, UNC, nomes 8.3, `C:` × `c:`, MAX_PATH 260 | `filepath.IsAbs` + `filepath.VolumeName`; comparar caminhos com `filepath.Clean` + `strings.EqualFold` no Windows; o Go já trata caminho longo (`\\?\`); exigir `LongPathsEnabled` e `git config core.longpaths true` (worktree em `.claude/worktrees/…` + `node_modules` passa de 260) | médio |
| 22 | Git, gh e worktrees | Pouco | `exec git`/`gh` | Git for Windows e gh existem | `git worktree remove` falha com arquivo aberto (antivírus, indexador, processo com cwd dentro): repetir com espera e avisar; `core.autocrlf=false` recomendado nos worktrees do Podium; symlinks pedem Modo de Desenvolvedor | médio |
| 23 | Prévias (servidor de dev) | Sim | `sh -c`, `lsof`, `ps`, `preview.go:183,454`, `escuta.go:33,73` | sem `lsof`/`ps`; `sh` só com Git Bash | portas: `GetExtendedTcpTable` (iphlpapi) por PID; árvore de processos: Job Object (todos os PIDs do job = "grupo"); início do processo: `GetProcessTimes` | médio |
| 24 | Fila de risco (classificador de comandos) | Sim | regras POSIX, `risk.go:68-100`, `risk_rm.go:50,204,342` | o agente também pode chamar `powershell`, `cmd /c`, `del`, `rmdir /s`, `Remove-Item -Recurse`, `reg`, `sc`, `schtasks` | tabela de regras por SO + regras comuns; sem regra Windows, comando desconhecido cai em "precisa de você" (nunca em "seguro") | alto |
| 25 | Somente-leitura (analista, entrega) | Sim | nega `Read(//…/**)` de pastas de segredo, `launcher.go:96-115` | sintaxe da regra com unidade (`//C:/…`) **não confirmada**; pasta de dados é outra | gerar as regras pelo caminho real do SO e **provar** com arquivo-isca (como foi provado no Mac); sem prova, desligar a funcionalidade no Windows | alto |
| 26 | Funcionários/rotinas | Sim | `/bin/sh -c`, env mínimo, `exec.go:274,404-410`, `conversa.go:588-594` | sem `/bin/sh`; env mínimo sem `SystemRoot`, `USERPROFILE`, `APPDATA`, `PATHEXT`, `COMSPEC` quebra rede/crypto de muitos programas | shell resolvido (Git Bash) + env mínimo por SO | médio |
| 27 | Anexos e coordenação sem symlink | Sim | `O_NOFOLLOW`, `anexo.go:213`, `coordenacao.go:39,97` | não existe a flag | `Lstat` antes + abrir com `FILE_FLAG_OPEN_REPARSE_POINT` e recusar reparse point | médio |
| 28 | Backup diário (espaço livre) | Sim | `Statfs`, `backup_diario.go:63-67` | não existe | `GetDiskFreeSpaceEx` | baixo |
| 29 | Registro de contas (trava) | Sim | `flock`, `registry.go:154` | não existe | `LockFileEx` (mesmo helper do item 7) | baixo |
| 30 | SQLite em WAL | Pouco | `modernc`, sem cgo | funciona | antivírus pode segurar `-wal`/`-shm`: excluir `%LOCALAPPDATA%\Podium` do Defender é recomendação na tela, não obrigação | baixo |
| 31 | Remoto (PWA, push, Tailscale) | Não | `tailscale serve` + Web Push | Tailscale existe no Windows | nenhum (texto "no Mac" vira "no computador") | baixo |
| 32 | Conectores (login por PTY) | Sim | `conectores/login.go:73` | sem PTY | mesmo ConPTY do item 2 | médio |
| 33 | Diagnóstico (setup) | Sim | `launchctl`, Keychain, Acesso Total ao Disco, `setup.go:27-353` | nada disso existe | itens por SO: tarefa agendada registrada e viva, Git for Windows, `LongPathsEnabled`, AF_UNIX disponível, exclusão do Defender (opcional) | médio |
| 34 | Abrir editor, navegador e Ajustes | Sim | `open -a`, `x-apple.systempreferences:`, `acoes.cjs:19-20,64-69` | sem `open` | CLI do editor (`code.cmd`), depois `shell.openPath`; Ajustes via `ms-settings:` | baixo |
| 35 | Notificações do app | Sim | `new Notification`, `notify.ts:151` | precisa de AppUserModelID e atalho no Menu Iniciar (**doc**) | `app.setAppUserModelId("…podium")` no `main.cjs`; o instalador cria o atalho | baixo |
| 36 | Atalhos de teclado | Sim | `metaKey` + rótulos `⌘` | `Ctrl` | rótulo por plataforma (`Ctrl+K`); paleta alcançável com o terminal focado (`Ctrl+Shift+P` ou `Ctrl+K` com seleção de regra); revisar `App.tsx:509` | médio |
| 37 | Copiar/colar no terminal | Sim | `Cmd+C`/`Cmd+V` | `Ctrl+C` interrompe o agente | `Ctrl+Shift+C`/`Ctrl+Shift+V` + "`Ctrl+C` com seleção copia" (padrão do Windows Terminal); `Ctrl+V` de imagem segue para o Claude | alto (interrupção de turno sem querer) |
| 38 | Foto HEIC | Sim | `nativeImage` do macOS | não decodifica HEIC | mesma mensagem do cliente web (`foto.ts:73`) | baixo |
| 39 | Ciclo da janela | Pouco | Dock, janela fecha e app fica | `window-all-closed` sai (`main.cjs:295`) | ok (daemon segue vivo); bandeja opcional depois | baixo |
| 40 | Instalação | Sim | `.app` montado à mão (`ditto`, `PlistBuddy`, `codesign -s -`), LaunchAgent | nada disso | `electron-builder` NSIS **por usuário** (sem admin, `%LOCALAPPDATA%\Programs\Podium`) com o `podiumd.exe` dentro; o instalador registra a tarefa agendada | médio |
| 41 | Assinatura | Sim | ad hoc + `xattr` de quarentena | SmartScreen avisa "O Windows protegeu o computador" em binário sem assinatura/reputação | decisão do dono (pergunta 4) | médio |
| 42 | Atualização automática | Sim (nos dois) | não há: script do repositório + `reinicio` detecta binário novo | não há | `electron-updater` (GitHub Releases) troca app e daemon; o daemon só reinicia pela política do plano 93 (nunca com sessão em turno) | médio |
| 43 | Scripts de dev (`preflight`, `teste-afetado`, `suite-pesada`) | Pouco | bash | Git Bash roda bash, `mktemp`, `mkdir` atômico | rodar sob Git Bash (`shell: bash` no CI); não portar para PowerShell | baixo |
| 44 | Testes Go | Sim | binários falsos `#!/bin/sh` (27 arquivos), `Mkfifo`, `Stat_t` | não rodam | binário falso em Go (`TestMain` que se reexecuta como o agente falso, padrão `os/exec`) + `//go:build unix` no que é Unix por natureza | médio |
| 45 | e2e (Playwright + Electron) | Sim | `scripts/preflight.sh`, oculto e sem foco | Playwright dirige Electron no Windows (**doc**) | runner Windows; "sem janela visível" precisa de prova no Windows | médio |
| 46 | CI | Sim | não há CI: preflight local no Mac | não há onde rodar | GitHub Actions `windows-latest` (pergunta 5) | médio |
| 47 | Export público (`privado`) | Não | build tag `privado` | igual | `//go:build privado && windows` quando precisar | baixo |
| 48 | Fuso e idioma | Não | IANA embutida | igual | nenhum | baixo |
| 49 | Via rápida (instala o app ao integrar) | Sim | `viarapida.go:640` (`bash scripts/instalar-app-mac.sh`) | sem esse script | passo "instalar" por SO (no Windows: instalador gerado localmente ou desligado) | baixo |

Resumo: **49** funcionalidades; **37 afetadas**, **8 pouco** (3, 12, 13, 19, 22, 30, 39, 43) e **4 não** (20, 31, 47, 48). Por
risco: **10 altos** (2, 5, 8, 9, 11, 14, 17, 24, 25, 37), 20 médios e 19 baixos. O grosso do risco está em três núcleos: **PTY +
processos** (2, 14, 23, 32), **supervisão e ciclo de vida do daemon** (5-9) e **segurança que hoje se apoia em POSIX** (10, 17, 24,
25), mais o copiar/colar do terminal (37).

---

## 3. Terminal embutido

### 3.1 Onde fica o PTY

O PTY continua no **daemon Go**. `node-pty` (ConPTY no Windows, `forkpty` no Mac) só serve se o PTY morar no Electron, e isso quebra
a premissa do produto (sessões sobrevivem à janela, celular e app olham o mesmo PTY). Descartado.

No Go há três caminhos para ConPTY:

| Opção | Prós | Contras |
|---|---|---|
| **A. Própria, com `golang.org/x/sys/windows`** (recomendada) | sem dependência nova (`x/sys` já está no `go.sum`); controla `CreateProcess` suspenso + Job Object + `ResumeThread` na mesma chamada (item 14 sem corrida); ~300 linhas | código de Win32 nosso para manter |
| B. `github.com/aymanbagabas/go-pty` | mesma API nos dois SO; usada pelo ecossistema Charm | dependência nova; não expõe o `CreateProcess` para pôr no Job Object antes de o filho rodar |
| C. `github.com/UserExistsError/conpty` | pequena, só ConPTY | idem B; pouca manutenção |

Interface comum (`internal/plataforma/pty.go`): `Start(cmd, cols, rows) (Pty, error)`, `Pty.Read/Write/Resize/Close`, `Pty.Wait()`,
`Pty.Terminar(carencia)`. No Mac, `creack/pty` por trás; no Windows, a opção A. `session/process.go` só fala com a interface.

### 3.2 Diferenças do ConPTY que o produto sente

- O ConPTY **redesenha** a tela (não é passagem byte a byte): pode reordenar sequências, limpar ao redimensionar e engolir modos
  privados. O que o app usa da saída é o **bracketed paste** (`TerminalView.tsx:24`, colar com `\e[200~`): se o ConPTY não repassar
  o `\e[?2004h` do agente, o app não sabe que pode colar em bloco (**não confirmado**; prova no W2). Status não é afetado (é por
  evento).
- O xterm.js tem a opção `windowsPty: { backend: "conpty", buildNumber }` para ajustar o reflow; o daemon informa o número de build
  do Windows na sessão.
- Tamanho: `ResizePseudoConsole` no lugar de `Setsize` (`process.go:253`).
- Encerrar: `ClosePseudoConsole` manda `CTRL_CLOSE_EVENT` aos processos do console (equivale ao `SIGHUP`/`SIGTERM`); passada a
  carência, `TerminateJobObject` (equivale ao `SIGKILL` no grupo).
- Versão mínima: ConPTY existe desde o Windows 10 1809; as correções relevantes de passagem de sequências estão no Windows 11 (ver
  pergunta 2).

### 3.3 Shells suportados

O terminal das sessões **não abre um shell**: roda o agente direto (`launcher` monta `claude …`/`codex …`). Shell só aparece em três
lugares, e todos executam texto escrito pelo dono ou pelo projeto em sintaxe POSIX:
`Preparar` do worktree (`worktree_setup.go:359`), comando da prévia (`preview.go:183`) e coleta dos funcionários (`exec.go:274`),
mais o "Pronto quando" (`prontoquando.go:385-397`, argv sem shell: portátil).

| Shell | Uso no Podium | Decisão proposta |
|---|---|---|
| **Git Bash** (Git for Windows) | o Claude Code nativo já exige; roda os comandos POSIX que os projetos já têm | **obrigatório** e único shell dos comandos de usuário (pergunta 6) |
| PowerShell | o agente pode chamar; o dono pode querer escrever `Preparar` em PowerShell | só pelo classificador de risco (item 24); comando em PowerShell = o dono escreve `powershell -NoProfile -Command …` dentro do Git Bash |
| cmd | idem | idem |
| WSL | outro sistema (Linux) | fora do primeiro corte (3.4) |

### 3.4 `claude`/`codex` nativos × WSL

| Caminho | Como seria | Prós | Contras |
|---|---|---|---|
| **Nativo** (recomendado) | daemon Windows + `claude.exe` (exige Git for Windows: **doc**) + `codex` nativo (a OpenAI recomenda o nativo com sandbox próprio desde 2026; WSL2 só para fluxo Linux: **doc**) | o que um usuário comum de Windows tem; projetos em `C:\`; editores e Explorer abrem direto | todo o trabalho dos itens 2, 5-11, 14 |
| Daemon Linux dentro do WSL2 + Electron no Windows | o daemon vira build Linux (quase de graça com `_unix.go`: `creack/pty`, `flock`, sockets e `sh` funcionam), sobe por systemd no WSL; o Electron fala com `127.0.0.1:7420` (o WSL2 encaminha localhost do Windows para a VM) | pouco código novo; serve também para Linux de verdade | exige WSL2 instalado (admin, virtualização); projetos em `/mnt/c` são lentos e em `\\wsl$` confundem editores; a VM do WSL dorme quando ociosa; repouso, notificação e editor ficam do lado Windows; o celular passa pelo Tailscale do Windows |
| Híbrido: daemon nativo, sessão no WSL por adaptador | `wsl.exe -d <distro> -- claude …` dentro do ConPTY | quem já vive no WSL continua lá | o hook dentro do WSL2 não alcança AF_UNIX do Windows (só o WSL1 tinha essa ponte): exigiria hook por TCP loopback com token; caminhos `/mnt/c` × `C:\` nos dois sentidos |

Recomendação: **nativo primeiro**, porque "app para todos" no Windows é gente sem WSL. O build Linux sai como subproduto do
`_unix.go` (sem prometer suporte). Sessão em WSL vira plano opcional depois (W13), conforme a pergunta 1.

---

## 4. Estratégia de código num repositório só

1. **Um pacote de plataforma, nada espalhado.** `daemon/internal/plataforma/` com interfaces pequenas e dois arquivos por tema:
   `pty_unix.go`/`pty_windows.go`, `proc_unix.go`/`proc_windows.go` (`Iniciar(cmd)` com grupo/job, `Terminar(carencia)`, `Vivo(pid)`,
   `Inicio(pid)`), `trava_unix.go`/`trava_windows.go` (`LockFileEx`), `disco_*.go` (espaço livre), `acl_*.go` (`SoDoDono(path)` e
   `ConferirSoDoDono(path)`: `chmod 0700/0600` no Unix, DACL protegida no Windows), `acordado_*.go` (caffeinate ×
   `SetThreadExecutionState`), `pastas_*.go` (dados, logs, binários de agente), `escuta_*.go` (portas por PID), `shell_*.go`
   (`sh` × Git Bash resolvido), `supervisor_*.go` (plist × tarefa agendada, marcador, diagnóstico).
2. **Build tags por sufixo**: `_unix.go` (darwin e linux juntos; `//go:build unix`), `_windows.go`; `_darwin.go` só para o que é
   do macOS de fato (caffeinate, Keychain, launchd). O `umask_unix.go` de hoje ganha a tag que o nome sugere.
3. **O que fica comum**: tudo o resto (sessões, fila, ciclo, orquestração, custo, API, store, push, remoto). Os pacotes de domínio
   chamam `plataforma.*` e nunca `syscall` direto: um teste de arquitetura (`go list` + grep) falha se `syscall.Kill`,
   `Setpgid`, `Flock` ou `exec.Command("sh"` aparecerem fora de `internal/plataforma`.
4. **Caminhos**: proibir `HasPrefix(p, "/")` como teste de absoluto (lint simples no mesmo teste de arquitetura); helper único
   `plataforma.Expandir(p)` para `~`, `~/`, `~\`; comparação de caminhos por `plataforma.MesmoCaminho(a, b)`.
5. **Cliente**: `app/src/lib/plataforma.ts` (rótulo de atalho, separador, `ehAbsoluto`), alimentado por `GET /v1/health` (o daemon
   diz o SO) e pelo `preload.cjs` (o Electron diz o SO). Sem `navigator.platform` (o cliente web no celular não é o SO do daemon).
6. **Guarda contra regressão desde o primeiro plano**: `GOOS=windows go vet ./...` no `scripts/teste-afetado.sh` e no preflight
   (roda no Mac, sem máquina Windows, em segundos). Isso impede que código novo traga `syscall` Unix de volta.

---

## 5. Teste e CI

| Camada | Onde roda | Quando |
|---|---|---|
| `GOOS=windows go vet ./...` e `GOOS=windows go build ./cmd/podiumd` | Mac (preflight e teste-afetado) | todo PR, depois do W1 |
| `go test ./...` no Windows | GitHub Actions `windows-latest` (x64) | PR que toca `daemon/` (filtro de caminho) e todo dia na `main` |
| `pnpm test` (vitest) no Windows | idem | PR que toca `app/` |
| e2e Playwright + Electron no Windows | idem, com `SEM_E2E=0` | todo dia e antes de publicar versão; quarentena no mesmo `scripts/e2e-quarentena.txt` |
| Prova com agente real (`claude`/`codex` logados) | máquina Windows do dono ou VM | W2 e antes de cada versão; nunca no CI (conta e custo) |

Notas:
- Os scripts de verificação continuam em bash; no runner Windows rodam com `shell: bash` (Git Bash vem no `windows-latest`).
  O `preflight.json` ganha o campo `so`.
- Os 27 testes com `#!/bin/sh` migram para agente falso em Go (o próprio binário de teste reexecutado com uma variável) — isso
  também deixa os testes mais rápidos no Mac. Testes que são Unix por natureza (`Mkfifo`, `Stat_t`) ganham `//go:build unix`.
- Teste de contrato de plataforma (`internal/plataforma/*_test.go`) roda **nos dois** SO com as mesmas expectativas: criar filho
  que cria neto, `Terminar` mata os dois; PTY ecoa e redimensiona; trava não deixa segunda instância; ACL recusa arquivo aberto a
  outro principal.
- Custo do Actions: repositório privado consome minutos e o Windows conta em dobro; repositório público é grátis (pergunta 5).
- A suíte pesada no runner não passa pelas vagas do `suite-pesada.sh` (máquina dedicada).

### 5.1 Empacotamento e instalação

| | Mac (hoje) | Windows (proposto) |
|---|---|---|
| Ferramenta | script monta o `.app` (`scripts/lib/instalacao.sh`) | `electron-builder`, alvo NSIS **por usuário** (sem admin) |
| Onde instala | `/Applications/Podium.app`, daemon em `~/Library/Application Support/Podium/bin` | `%LOCALAPPDATA%\Programs\Podium` (app + `podiumd.exe`), dados em `%LOCALAPPDATA%\Podium` |
| Supervisão | LaunchAgent (plist regerado pelo `instalar.sh`) | tarefa agendada "ao fazer logon" do usuário, com reinício em falha, criada pelo instalador via XML (`schtasks /create /xml`) e removida pelo desinstalador |
| Arquiteturas | arm64 (e x64 com aviso) | x64 primeiro; arm64 na mesma esteira (Go e Electron compilam) — pergunta 2 |
| Assinatura | ad hoc | pergunta 4 |
| Atualização | manual pelo script | `electron-updater` (GitHub Releases); troca do `podiumd.exe` pelo caminho do item 9 e reinício só pela política do plano 93 |
| Desinstalar | manual | desinstalador remove app e tarefa; **nunca** apaga `%LOCALAPPDATA%\Podium` sem perguntar (banco e token) |

Recomendação: o Mac também migra para `electron-builder` (`.dmg` + `electron-updater`) no mesmo plano de empacotamento, para
"app para todos" ter um caminho só; o `scripts/instalar-app-mac.sh` segue como atalho de desenvolvimento do dono. Isso depende da
decisão já pendente sobre a conta Apple Developer (`para-o-dono.md`, item 3).

---

## 6. Planos de implementação (ordem, dependências, risco e modelo)

| Plano | Escopo | Arquivos principais | Depende de | Risco | Modelo |
|---|---|---|---|---|---|
| **W1. Plataforma e compilação** | pacote `internal/plataforma` com as interfaces da seção 4 e a implementação Unix de hoje movida para lá (comportamento idêntico no Mac); stubs Windows que devolvem "não suportado"; `umask_unix.go` com tag; teste de arquitetura; `GOOS=windows go vet` no teste-afetado e no preflight | `internal/plataforma/*` (novo), os 17 arquivos da 1.1, `scripts/teste-afetado.sh`, `scripts/preflight.sh` | — | baixo (refatoração sem mudança no Mac; testes atuais provam) | sonnet |
| **W2. Prova no Windows** | spike numa máquina Windows: ConPTY próprio (opção A) + Job Object; `claude.exe` e `codex` nativos dentro do ConPTY; hook do Claude chegando no AF_UNIX (`CloseWrite`, caminho, quoting do comando); bracketed paste; regra `Read(//C:/…)` com arquivo-isca; onde o Claude guarda o login. Saída: relatório **provado** que fecha os "não confirmado" deste documento | `docs/PROVA-WINDOWS.md`, código de prova fora do produto | W1, máquina Windows (pergunta 5) | médio (decide a viabilidade) | opus |
| **W3. PTY e processos no Windows** | `pty_windows.go` (ConPTY), `proc_windows.go` (job, `CTRL_BREAK`, `TerminateJobObject`), sessões em terminal, chat, prévias, rotinas, login, pronto-quando e conectores sobre a plataforma | `internal/plataforma/{pty,proc}_windows.go`, `session/process.go`, `session/chatrunner.go`, `preview/*`, `funcionario/{exec,analista,conversa}.go`, `accounts/loginflow.go`, `ciclo/prontoquando.go`, `conectores/login.go` | W2 | alto | opus |
| **W4. Caminhos e ambiente** | pastas por SO (dados, logs, binários, `PATHEXT`), `Expandir`, `MesmoCaminho`, autocompletar com unidades, env mínimo por SO, pasta de dados no Electron, caminho longo e aviso de `LongPathsEnabled`/`core.longpaths` | `plataforma/pastas_*.go`, `cmd/podiumd/main.go:48-160`, `agentbin/agentbin.go`, `fscomplete/fscomplete.go`, `session/pasta.go`, `launcher/launcher.go:25-40`, `funcionario/exec.go:404-410`, `app/electron/main.cjs:25`, `app/src/lib/pastas.ts` | W1 | médio | sonnet |
| **W5. Supervisão, trava e ciclo de vida** | tarefa agendada (XML), `--sob-supervisor`, `LockFileEx`, rota de encerramento gracioso, troca do `.exe` vivo e volta (plano 75c), diagnóstico do serviço no setup | `plataforma/supervisor_*.go`, `cmd/podiumd/{install,instancia,main}.go`, `reinicio/reinicio.go`, `versao/versao.go`, `setup/setup.go` | W2, W4 | alto (perda de sessões se errar o reinício) | opus |
| **W6. Hooks, sockets e ACL** | AF_UNIX com DACL só do dono na pasta, conferência na subida, comando de hook por shell, `hooks_ok` no Windows, cofre com ACL e conferência na leitura, `O_NOFOLLOW` equivalente | `hook/{hook,settings}.go`, `plataforma/acl_*.go`, `credencial/cofre.go`, `store/{store,migrate,backup_diario}.go`, `anexo/anexo.go`, `ciclo/coordenacao.go` | W2 | alto (segurança) | opus |
| **W7. Repouso e Tela acesa** | `SetThreadExecutionState` atrás da interface de `awake` | `awake/{awake,tela}.go`, `plataforma/acordado_*.go` | W1 | baixo | sonnet |
| **W8. Contas e cota sem Keychain** | `Token` por SO (arquivo do config dir no Windows), diagnóstico sem Keychain/Acesso Total ao Disco, textos "neste computador" | `accounts/keychain.go`, `cost/quota.go`, `setup/setup.go`, `app/src/lib/setup.ts`, `app/src/lib/api.ts` | W2 (onde fica o login) | médio | sonnet |
| **W9. Comandos de usuário e risco** | shell resolvido (Git Bash) em `Preparar`, prévia e rotinas; portas por PID (`GetExtendedTcpTable`); classificador de risco com regras Windows (PowerShell, cmd, `reg`, `sc`, `schtasks`, `Remove-Item`) e "desconhecido = precisa de você"; deny list do somente-leitura pelo SO (desligada se a prova do W2 falhar) | `session/worktree_setup.go`, `preview/{preview,escuta}.go`, `funcionario/exec.go`, `queue/{risk,risk_rm}.go`, `launcher/launcher.go:96-115` | W3, W4 | alto (segurança) | opus |
| **W10. App Electron no Windows** | AUMID e notificações, abrir editor sem `open -a`, `ms-settings:`, HEIC degradado, atalhos e rótulos por SO, copiar/colar no terminal (`Ctrl+Shift+C/V`, `Ctrl+C` com seleção), `windowsPty` no xterm.js, `lib/plataforma.ts` | `app/electron/{main,acoes,foto,preload}.cjs`, `app/src/App.tsx`, `app/src/components/TerminalView.tsx`, `app/src/lib/{plataforma,pastas,notify,tour}.ts` | W1 (o SO no `/v1/health`); o resto em paralelo | médio | sonnet |
| **W11. Empacotamento e atualização** | `electron-builder` (NSIS por usuário no Windows; `.dmg` no Mac conforme a pergunta 3), `podiumd` dentro do pacote, tarefa agendada no instalador, `electron-updater`, assinatura conforme a pergunta 4, via rápida por SO | `app/electron-builder.yml` (novo), `app/package.json`, `scripts/` (build), `ciclo/viarapida.go:640` | W3, W5, W6 | médio | sonnet |
| **W12. CI Windows e testes portáveis** | agente falso em Go no lugar dos 27 `#!/bin/sh`, `//go:build unix` nos testes Unix por natureza, workflow Actions (`windows-latest`: go test, vitest, e2e), `so` no `preflight.json` | `.github/workflows/windows.yml` (novo), `*_test.go` citados, `scripts/preflight.sh` | W1 (começa), W3 (e2e completo) | médio | sonnet |
| **W13. Sessões no WSL (opcional)** | adaptador `wsl.exe -d <distro> -- <agente>`, hook por TCP loopback com token, tradução de caminhos | `launcher`, `hook`, adaptador do plano 189 | W3, W6, pergunta 1 | alto | opus |

Paralelismo: **W1** primeiro (sozinho, rápido). Depois, juntos: **W2** (precisa da máquina Windows), **W4**, **W7**, **W10** e o
início do **W12**. Depois do W2: **W3**, **W6** e **W8** em paralelo; **W5** depois de W2+W4; **W9** depois de W3+W4; **W11** fecha
(W3, W5, W6). W13 só se o dono escolher.

Convivência com os outros desenhos: o **E** do plano 203 (hábitos da máquina: pasta de credenciais, fuso) e o núcleo do adaptador
do plano 189 (`agentbin` atrás de interface, `Cofre` atrás de interface) tocam os mesmos arquivos de W4/W6/W8: quem entrar primeiro
deixa a interface, o outro implementa o lado Windows. Coordenar pelo `COORDENACAO.md`.

---

## 7. Perguntas ao dono

Também em `.podium/artifacts/para-o-dono.md`.

1. **Windows nativo ou WSL?** (a) **nativo** (recomendado: é o que um usuário comum de Windows tem; mais trabalho); (b) daemon Linux
   no WSL2 + Electron no Windows (menos código, mas exige WSL e projetos dentro da VM); (c) nativo agora + sessões em WSL depois
   (W13). Recomendo (a), com (c) só se aparecer demanda.
2. **Windows mínimo e arquitetura.** (a) **Windows 11, x64 e arm64** (recomendado: ConPTY e AF_UNIX maduros; o Windows 10 saiu do
   suporte em 14/10/2025); (b) Windows 10 22H2 + 11, x64 (mais público, mais casos de ConPTY antigo para testar); (c) Windows 11 só
   x64 (menos build, perde Snapdragon). Recomendo (a).
3. **Instalador e atualização nos dois SO.** (a) **`electron-builder` nos dois** (`.dmg` + NSIS, com `electron-updater`; um caminho
   só para "app para todos"); (b) só o Windows com `electron-builder`, o Mac segue no script; (c) sem atualização automática (o usuário
   baixa de novo). Recomendo (a).
4. **Assinatura de código no Windows.** (a) **sem assinatura no beta** (SmartScreen mostra "O Windows protegeu o computador" →
   "Mais informações" → "Executar assim mesmo"; custo zero) e decidir quando houver usuários; (b) certificado OV/EV comprado de uma
   autoridade (centenas de dólares por ano, chave em token/HSM; desde 2024 o EV não dá reputação imediata no SmartScreen: **doc**);
   (c) Azure Artifact Signing (US$ 9,99/mês), mas, pelo que a pesquisa achou, a entrada nova está restrita a organizações dos EUA e
   do Canadá e a de pessoa física pausada (**não confirmado** na documentação oficial). Recomendo (a), junto da decisão da conta
   Apple Developer.
5. **Onde testar Windows de verdade.** (a) **GitHub Actions `windows-latest` para CI + uma VM ou PC Windows para a prova com agente
   logado** (recomendado); (b) só Actions (sem prova com `claude`/`codex` logados: W2 fica pela metade); (c) só máquina local (sem CI
   por PR). Pergunta junto: existe um PC Windows disponível, ou vale uma VM (Parallels/UTM roda Windows 11 arm64 no Mac)? Repositório
   privado gasta minutos do Actions (o Windows conta em dobro).
6. **Shell dos comandos do usuário no Windows.** (a) **Git for Windows obrigatório; `Preparar`, prévias e rotinas rodam no Git Bash**
   (o Claude Code nativo já exige o Git Bash; os projetos já têm comandos POSIX); (b) PowerShell como padrão no Windows (comandos por SO
   em cada projeto); (c) escolha por projeto. Recomendo (a).
7. **Ordem em relação aos outros desenhos.** (a) **W1 já** (barato, sem risco no Mac, impede regressão) e o resto do Windows depois
   dos planos A/B do 203 e do núcleo do 189; (b) Windows antes deles; (c) intercalado. Recomendo (a).

---

## 8. Riscos

1. **Prova não feita:** este documento não rodou nada no Windows. Os "não confirmado" (hook pelo Git Bash, AF_UNIX com
   `CloseWrite`, bracketed paste no ConPTY, regra `Read(//C:/…)`, login do Claude em arquivo) podem mudar W3, W6, W8 e W9. Mitigação:
   W2 antes de qualquer plano de risco alto.
2. **Segurança que hoje é POSIX:** `chmod 0600` no Windows não protege nada. Se W6 atrasar, o Windows não pode ser distribuído (a
   trava fica no instalador: sem a conferência de ACL verde, o daemon recusa subir).
3. **Interromper turno sem querer:** `Ctrl+C` no terminal é o gesto de copiar no Windows. W10 tem que entrar antes de qualquer uso
   real do terminal no Windows.
4. **Reinício no Windows:** sem `SIGTERM`, um "Encerrar tarefa" mata o daemon sem salvar. Mitigação: rota de encerramento e
   reinício só pela política do plano 93; o resume das sessões (plano de retomada) segue como rede.
5. **Antivírus:** o Defender pode segurar arquivos do worktree, do `-wal` e do `.exe` novo. Mitigação: tentativas com espera,
   mensagem clara e recomendação (não obrigação) de exclusão da pasta de dados.
6. **Duas plataformas, uma pessoa:** cada plano novo pode quebrar o Windows sem ninguém ver. Mitigação: `GOOS=windows go vet` em todo
   PR (W1) e o teste de arquitetura que barra `syscall` fora de `internal/plataforma`.
7. **Agentes mudam no Windows sem aviso** (Git Bash obrigatório, sandbox do Codex, onde fica o login): mesma mitigação do
   `docs/AGENTES.md` (versão provada por adaptador, agora também por SO).

Fontes externas consultadas (02/12/2026): Codex no Windows (developers.openai.com/codex/windows), issues do Claude Code sobre Git
Bash e hooks no Windows (github.com/anthropics/claude-code/issues/8674, 13202, 16602), preços do Artifact Signing
(azure.microsoft.com/pricing/details/artifact-signing) e a discussão de elegibilidade (learn.microsoft.com/en-us/answers, março de
2026).
