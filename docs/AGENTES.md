# Agentes e provedores plugáveis (desenho, plano 189)

Decisão do dono (03/12/2026): o Podium vira **app para todos**. Cada pessoa instala na própria máquina e o Podium usa os agentes e
provedores que ela tiver. Continua **1 usuário por instalação** (não é multi-tenant). Objetivos, todos válidos:
1. Fugir do limite de conta: executora parada por cota continua em outro agente ou provedor.
2. Cortar custo: tarefa leve em modelo barato ou local.
3. Comparar modelos: o mesmo plano em dois modelos.
4. Privacidade e uso offline.

Este documento é **só desenho**: inventário, pesquisa, contrato do adaptador, modelo de provedores, política de troca e riscos. A
implementação sai em planos separados (lista no "Resultado" do plano 189).

Regras que o desenho não negocia:
- Status **sempre por evento** (hook, arquivo de sessão, stream do próprio agente), nunca por leitura de tela.
- O daemon nunca ouve em `0.0.0.0`, e só o daemon escreve no SQLite.
- Credenciais ficam fora do repositório e fora do banco em texto puro, sem segredo em log nem no argv.
- Nada fixo à máquina do dono (contas, caminhos, provedores): o que existe na máquina é detectado.

Legenda de evidência: **provado** (rodado nesta máquina ou com teste), **contrato** (lido do schema/OpenAPI que o próprio binário
serve), **doc** (documentação oficial, não rodado), **não confirmado**.

---

## 1. Inventário: onde `claude`/`codex` estão fixos

Contagem em 02/12/2026, sem testes nem fake: `rg -n "AgentClaude|AgentCodex|'claude'|\"claude\"|'codex'|\"codex\""` aponta cerca de
**70 pontos no daemon** e **35 no app**. Agrupados pelo que cada um decide:

### 1.1 Daemon: identidade e validação
| Onde | O que fixa |
|---|---|
| `daemon/internal/api/types.go:19-20` | `AgentClaude`, `AgentCodex`: as únicas constantes de agente |
| `daemon/internal/api/types.go:129-130` | `ProviderAnthropic`, `ProviderOpenAI`: os únicos provedores |
| `daemon/internal/store/migrations/0001_core.up.sql:7` | `CHECK (agent IN ('claude','codex'))` na tabela `sessions`. Agente novo exige migration (SQLite recria a tabela) |
| `daemon/internal/session/manager.go:893,908` | mapa `agents` e a mensagem "use claude ou codex" |
| `daemon/internal/session/manager.go:921` | modo chat só no Claude |
| `daemon/internal/accounts/accounts.go:147` | `Check`: Codex exige conta `openai`, todo o resto exige `anthropic` |
| `daemon/internal/accounts/accounts.go:35-43` | `Entry` tem `ClaudeConfigDir` e `CodexHome`: um campo por agente |
| `daemon/cmd/gerar-contrato/dicas.txt:9`, `docs/types.ts:7` | `Agent = "claude" \| "codex"` no contrato gerado |

### 1.2 Daemon: lançamento e status
| Onde | O que fixa |
|---|---|
| `daemon/internal/launcher/launcher.go:50-51` | um campo de binário por agente |
| `daemon/internal/launcher/launcher.go:172-221` | `switch x.Agent`: argv de novo, resume e fork de cada agente, `CLAUDE_CONFIG_DIR`/`CODEX_HOME` |
| `daemon/internal/launcher/launcher.go:229-271` | só Claude: somente leitura, conectores, instrução de artifact, `DISABLE_AUTO_COMPACT`, laboratório, `ENABLE_TOOL_SEARCH` |
| `daemon/internal/launcher/launcher.go:307,320` | `--settings` com os hooks só no Claude |
| `daemon/internal/orchestrator/inject.go:167-194` | MCP do Podium: `--mcp-config` no Claude e `-c mcp_servers.*` + `developer_instructions` no Codex |
| `daemon/internal/hook/hook.go:45-78` | tradução dos hooks do Claude (a única fonte por hook) |
| `daemon/internal/codex/rollout.go:29-53` | tradução do rollout do Codex (polling 250 ms) |
| `daemon/internal/session/manager.go:1025` | `AgentSessionID = id` (o Claude aceita `--session-id`; o Codex só tem o id quando o rollout aparece) |
| `daemon/internal/session/manager.go:1104,1124-1145,1174,1193,1210` | `canResume`, fork, `startChat`, `follow` só no Codex, prompt inicial (SessionStart × terminal quieto) |
| `daemon/internal/session/orquestracao.go:276`, `sinalexterno.go:53` | Codex sem id de conversa não retoma |
| `daemon/internal/session/autoretomada.go:36,62` | classificação de erro por string do `StopFailure` do Claude (`rate_limit`, "You've hit your 5-hour limit") |

### 1.3 Daemon: funções que só existem para o Claude
`session/chat.go:27,40,379` (chat), `fork.go:19`, `subagentes.go:59`, `lateral.go:50` (pergunta lateral),
`compact.go:46-49` (Codex sempre rotação), `conectores.go:107,201,249,284,416,466`, `interromper.go:71,97`,
`chathistorico.go:170`, `atualizar.go:75`, `search/indexador.go:222` (busca), `cmd/podiumd/transcript.go:20` (transcrição),
`launcher/lab.go:39`.

### 1.4 Daemon: utilitários internos que chamam `claude` direto
Estes pontos não lançam uma sessão: o próprio daemon roda `claude` para uma tarefa interna. Numa máquina sem Claude, a função
morre. O desenho troca isso por um "agente utilitário" configurável.
- `cmd/podiumd/main.go:299`: conectores, descoberta e login.
- `cmd/podiumd/main.go:430`: pergunta lateral.
- `cmd/podiumd/main.go:468`: checagem do modo chat.
- `renew/renew.go:203`: resumo do Renovar com `claude -p` Haiku.
- `accounts/renovar.go:117`.
- `funcionario/conversa.go:557`, `funcionario/analista.go:200`.
- `cost/compare.go:153`: comparação só olha `agent='claude'`.

### 1.5 Daemon: contas, custo, setup
| Onde | O que fixa |
|---|---|
| `accounts/gerir.go:49-51,95,193` | provedor da conta pelo nome do agente; `criarPasta` dá `CodexHome` ou `ClaudeConfigDir` |
| `accounts/loginflow.go:88-90` | `claude auth login --claudeai` ou `codex login` |
| `accounts/keychain.go:24` | item do Keychain do Claude Code por config dir (cota OAuth) |
| `accounts/import_privado.go:52` | conta "Codex" do dono (build tag `privado`) |
| `cost/collector.go:91,96,239,384,463` | dois formatos de transcrição, `agent` gravado como "claude"/"codex" |
| `cost/codexquota.go:47-55` | cota do Codex lida do rollout mais novo |
| `cost/monitorimport.go:75`, `cost/nomes.go:166`, `cost/modelos.go:18,61` | Claude como padrão |
| `cost/prices.json` | campo `agente` por modelo (só `claude`/`codex`) |
| `setup/setup.go:53,109-142,179` | Primeiros passos: o "agente essencial" é claude OU codex |
| `agentbin/agentbin.go:17` | diretórios de busca pensados para claude/codex |

### 1.6 App
| Onde | O que fixa |
|---|---|
| `app/src/lib/accounts.ts:5` | `PROVEDOR_DO_AGENTE = { claude: "anthropic", codex: "openai" }` |
| `app/src/components/AgentIcon.tsx:6-16` | dois ícones e dois nomes |
| `app/src/components/NewSessionDialog.tsx:58,76,127,150,380,410` | padrão Claude; o agente sai do provedor da conta; opções só do Claude |
| `app/src/components/AdicionarContaDialog.tsx:9,68`, `ContasView.tsx:160-161` | `type Agente = "claude" \| "codex"`; um tipo de conta por agente |
| `app/src/lib/setup.ts:8,41,120`, `PrimeirosPassos.tsx:318` | item opcional "codex" |
| `app/src/lib/acoesSessao.ts:32`, `SessionMenu.tsx:83` | fork só no Claude |
| `app/src/components/chat/Compositor.tsx:598,604`, `ChatView.tsx:210` | chip de permissões, pergunta lateral e aviso de IA |
| `app/src/components/chat/SubagenteDetalhe.tsx:22,34` | subagente só no Claude |
| `app/src/lib/context.ts:14`, `lib/modelos.ts:68` | janela de 1M e escolha de Sonnet no chat |
| `app/src/App.tsx:413` | volta ao chat |
| `funcionarios/FuncionarioForm.tsx:47,66,75`, `chat/LinhaFerramenta.tsx:157`, `chat/Mensagens.tsx:182` | `"claude"` como padrão |

Conclusão: o fixo está espalhado em **capacidades** ("só o Claude tem X"), não em um ponto único. O núcleo do desenho troca cada
`agent === "claude"` por uma capacidade declarada pelo adaptador (`caps.Fork`, `caps.Chat`...), servida em `GET /v1/agentes`.

---

## 2. Matriz de paridade Codex × Claude

Codex `codex-cli 0.172.0` instalado nesta máquina (status provado em 0.171.0 com sessão real; tradução em `daemon/internal/codex/rollout.go`). Nos 40 rollouts mais novos, os tipos
de `event_msg` são só estes: `item_completed`, `token_count`, `thread_settings_applied`, `task_started`, `task_complete` e
`turn_aborted`. Não há nenhum `error`.

| Capacidade | Claude | Codex hoje | Falta para paridade |
|---|---|---|---|
| Abrir, encerrar | ok | ok | — |
| Resume | `--resume <id>` (id do Podium) | `codex resume <id>`; o id só existe depois que o rollout aparece | Sessão Codex sem mensagem não retoma (`orquestracao.go:276`). Aceitável |
| Fork | `--fork-session` | não | Verificar se a versão atual tem fork. Se não tiver, a capacidade fica falsa |
| Status ativa/parada | hooks | rollout `task_started`/`task_complete`/`turn_aborted` (provado) | — |
| Precisa de você (permissão) | `PermissionRequest` → fila, com aprovação pelo app/celular | **não**: roda yolo (`--dangerously-bypass-approvals-and-sandbox`) e não há evento | Hooks do Codex exigem trust no `config.toml`. **Achado:** as contas criadas pelo Podium têm `CODEX_HOME` dentro da pasta de dados do Podium (`gerir.go:185-193`), então o Podium pode escrever ali sem tocar no `~/.codex` do usuário. Plano F2 prova isso |
| Pergunta aberta / idle | `Notification idle_prompt`, `elicitation_dialog` | não | Mesmo caminho dos hooks |
| Subagentes / segundo plano | `SubagentStart`/`Stop` | não (transcrição do subagente não existe) | Capacidade falsa |
| Prompt inicial pronto | `SessionStart` + assentamento | terminal quieto por `PromptQuiet` (ritmo, não conteúdo) | Hook `SessionStart` do Codex resolveria |
| **Parada por limite de conta** | `StopFailure rate_limit` → `limite_conta` → troca de conta (plano 108) e retomada agendada (plano 144) | **não**: o rollout não tem evento de erro traduzido. 108 e 144 nunca disparam para o Codex | **Maior lacuna.** Fontes possíveis: `token_count.rate_limits` (uso ≥ 100%, já lido em `codexquota.go`) ou um `event_msg` de erro, se existir na versão atual. Plano F1 |
| Modo chat | `claude -p` stream-json | não (`manager.go:921`) | Candidatos: `codex exec --json` com resume, ou `codex app-server`. Plano F2 pesquisa |
| MCP do Podium / orquestradora | `--mcp-config` + `--append-system-prompt` | `-c mcp_servers.*` + `developer_instructions` (`inject.go:183`) | Funciona, mas a mãe Codex nunca vê `precisa_voce` das filhas pelo próprio status (depende da lacuna de permissão) |
| Planejadora somente leitura | hook de permissão + veto do ciclo | `sandbox_mode="read-only"` | Equivalente |
| Conectores (MCP do usuário por sessão) | sim | não (`conectores.go:107`) | `-c mcp_servers.<nome>` por sessão, mesmo mecanismo do MCP do Podium |
| Transcrição no chat, busca e histórico | sim | não (`transcript.go:20`, `indexador.go:222`, `chathistorico.go:170`) | Leitor do rollout (`response_item` de mensagem e ferramenta) |
| Custo | coletor | coletor (`collector.go:463`) | Preço de todos os modelos Codex em `prices.json` |
| Cota da conta | API OAuth | leitura local do rollout (`codexquota.go`) | — |
| Contas e login | `CLAUDE_CONFIG_DIR`, `claude auth login` | `CODEX_HOME`, `codex login` | — |
| Rotação por contexto | `/compact` ou rotação | sempre rotação (`compact.go:46`) | Aceitável |
| Interromper | Esc + conferência pela transcrição | Esc, sem conferência (`interromper.go:71`) | Conferir pelo `turn_aborted` |
| Mover de conta com turno (plano 52) | provado | não provado (depende de `turn_aborted` depois do Esc) | Prova no plano F1 |
| Revisão de PR | sim | sim: a revisora herda `x.Agent` (`revisao.go:265`) | — |
| Pergunta lateral, laboratório, tool search, lean/skills/chrome, artifact | sim | não | Capacidades falsas: a UI esconde |

---

## 3. Pesquisa: Gemini CLI, opencode e Antigravity

### 3.1 Achado que muda a premissa: Gemini CLI × Antigravity CLI
Post do Google de **19/05/2026** ([developers.googleblog.com](https://developers.googleblog.com/en/an-important-update-transitioning-gemini-cli-to-antigravity-cli/)):
desde **18/06/2026** o Gemini CLI parou de atender o plano gratuito ("Gemini Code Assist for individuals") e o Google AI Pro/Ultra.
Ele continua com **chave de API paga** e com **Code Assist Standard/Enterprise**. O Google concentra o esforço no
**Antigravity CLI** (binário `agy`, [docs headless](https://antigravity.google/docs/cli/headless.md)).

O plano dizia "Antigravity é IDE sem CLI"; isso deixou de ser verdade. Consequência no desenho:
- O Gemini CLI entra como adaptador para quem tem chave paga ou Enterprise (público menor).
- O `agy` ganha um plano de pesquisa e prova antes de virar adaptador: hooks e formato de transcrição não estão documentados, e há
  relato de travamento sem TTY ([issue #318](https://github.com/google-antigravity/antigravity-cli/issues/318)).
- O modelo Gemini também é alcançável **pelo opencode** com chave do Google. Para quem só quer o modelo, isso cobre o caso sem um
  adaptador a mais.

### 3.2 opencode (instalado aqui: `opencode 1.18.34`, Homebrew)
Prova feita em 02/12/2026, sem gastar chamada de modelo:
- Rodei `opencode serve --port 17489` com `XDG_*` em pasta temporária e li o OpenAPI que o próprio binário serve (`GET /doc`).
- Assinei `GET /event` e recebi `server.connected`.
- `GET /api/health` respondeu `{"healthy":true}`.
- O processo foi encerrado pelo PID.

| Item | Achado | Evidência |
|---|---|---|
| Sessão em disco | SQLite em `~/.local/share/opencode/opencode.db` (desde 1.2.0; antes, JSON em `storage/`). Com `XDG_DATA_HOME` temporário, o banco nasceu na pasta temporária: **o diretório de dados é isolável** | provado |
| Schema do banco | Não é contrato. Ler por `opencode export <id>` (JSON) ou pela API, nunca pelas tabelas | doc |
| Eventos | Servidor HTTP local com SSE em `/event` e `/api/event`. Eventos: `session.status` (`busy` \| `idle` \| `retry{attempt,message,action.reason,next}`), `session.idle`, `session.error` (`APIError{statusCode,isRetryable}`, `ProviderAuthError`, `ContextOverflowError`, `MessageAbortedError`...), `permission.asked`/`replied`, `question.asked`/`replied`/`rejected`, `session.created`, `session.next.step.ended` (`cost` em US$ + `tokens{input,output,reasoning,cache{read,write}}`), `session.next.tool.called`/`failed` | contrato |
| TUI com servidor | O comando padrão (TUI) aceita `--port` e `--hostname` (padrão `127.0.0.1`), então **o TUI no PTY expõe o mesmo SSE** | contrato (`--help`); falta prova com turno real |
| Autenticação do servidor | `OPENCODE_SERVER_PASSWORD` (basic auth). Sem ela, qualquer processo local comanda o agente | doc; se o TUI honra a senha está **não confirmado** |
| Resposta à permissão | `POST /api/session/{id}/permission/{req}/reply` (`once` \| `always` \| `reject`): **a fila "Precisa de você" pode aprovar pelo app e pelo celular**, como no Claude | contrato |
| Resume / fork | `-s/--session <id>`, `-c`, `--fork`; o id vem do evento `session.created` | contrato (`run --help`) |
| Não interativo | `opencode run --format json`, `--auto` (aprova o que não está negado), `-m provider/model`, `--variant` (esforço), `--attach <url>` | contrato |
| MCP | `mcp` em `opencode.json`; a config pode entrar inline por `OPENCODE_CONFIG_CONTENT` (env), sem arquivo na pasta do usuário | doc |
| Provedor | `provider.<id>` com `@ai-sdk/openai-compatible` + `baseURL`. Ollama em `127.0.0.1:11434/v1`, LM Studio em `127.0.0.1:1234/v1`; OpenRouter por `OPENROUTER_API_KEY` e `openrouter/<modelo>`; `{env:NOME}` na config; credenciais em `auth.json` no diretório de dados | doc |
| Custo | Calculado pelo próprio opencode por passo (`step.ended.cost`) e no `opencode stats` | contrato |
| Instruções | `AGENTS.md` automático; `instructions` na config | doc |
| Versões | Duas gerações de docs (V1 e V2) com nomes de config divergentes. O 1.18.34 já serve as rotas `/api/*` | contrato. **Fixar a versão provada no adaptador** |

Também existe `opencode acp` (Agent Client Protocol). Fica registrado como caminho possível para um **modo chat genérico**; ver
risco 12.

**Status por evento: dá.** Mapeamento para a máquina de estados:

| Evento do opencode | Evento do Podium |
|---|---|
| `busy` | `UserPrompt` (ativa) |
| `idle` / `session.idle` | `Stop` (parada) |
| `permission.asked` / `question.asked` | `Permission` (precisa de você) |
| `tool.called` / fim da ferramenta | `PreTool` / `PostTool` |
| `session.error` com `APIError.statusCode=429` ou `retry.action.reason` de limite | `Stop{Err:"rate_limit"}` (limite_conta) |

### 3.3 Gemini CLI (não instalado aqui; só documentação)
| Item | Achado | Evidência |
|---|---|---|
| Sessão em disco | `~/.gemini/tmp/<hash>/chats/session-*.json` (≤ 0.38) ou `.jsonl` (novas). Campos: `sessionId`, `messages[]{type: user\|gemini\|info, content, toolCalls[], tokens{input,output,cached,thoughts,tool,total}, model}`. Apaga sessões com mais de 30 dias por padrão | doc / terceiros |
| Hooks | `SessionStart`, `SessionEnd`, `BeforeAgent`, `AfterAgent`, `BeforeModel`, `AfterModel`, `BeforeTool`, `AfterTool`, `PreCompress`, `Notification` (`ToolPermission`). Config em `settings.json` → `hooks.<Evento>[{matcher, hooks:[{type:"command", command}]}]`. Stdin JSON com `session_id`, `transcript_path`, `cwd`, `hook_event_name` | doc |
| Config isolável | `GEMINI_CLI_HOME` define a raiz do config e do storage (`<raiz>/.gemini`). Funciona como o `CLAUDE_CONFIG_DIR` por conta | doc |
| Resume | `--resume <UUID>`; o UUID vem do `session_id` do hook `SessionStart` | doc |
| MCP | `mcpServers` no `settings.json` (`command` \| `url` \| `httpUrl`) | doc |
| Não interativo | `-p` com `-o json\|stream-json` (eventos `init`, `message`, `tool_use`, `tool_result`, `error`, `result`); `-i` = prompt inicial e segue interativo | doc |
| Permissões | `--approval-mode default\|auto_edit\|yolo\|plan`. O pedido só **gera** `Notification`; a aprovação acontece no TUI | doc |
| Tokens/custo | tokens por mensagem e na telemetria local (`telemetry.outfile`); **sem custo em US$**: o Podium precisa de preço próprio | doc |
| Credenciais | `GEMINI_API_KEY`, `GOOGLE_API_KEY` + Vertex, login Google (Code Assist) | doc |

**Status por evento: dá, com limites.** Mapeamento:

| Hook do Gemini | Evento do Podium |
|---|---|
| `SessionStart` | `SessionStart`, guarda o `session_id` |
| `BeforeAgent` | `UserPrompt` |
| `BeforeTool` / `AfterTool` | `PreTool` / `PostTool` |
| `Notification ToolPermission` | `Permission` |
| `AfterAgent` | `Stop` |
| `SessionEnd` | processo terminando |

Limitações:
- A aprovação **não** passa pela fila do app: o dono responde no terminal, como no Claude antes do `PermissionRequest`.
- **Limite de cota por evento: não confirmado.** O `AfterAgent` não documenta erro. Candidatos são o evento de erro da telemetria
  local e a mensagem `info` na transcrição. Sem prova, a sessão cai para `parada` sem `limite_conta`; nunca se infere pela tela.

### 3.4 Antigravity CLI (`agy`)
Fatos de documentação:
- `-p` com `--output-format stream-json`: eventos `init`, `step_update` (`ACTIVE`/`DONE`) e `result` (`SUCCESS`, `ERROR`,
  `WAITING`, ...).
- `--input-format stream-json` mantém vários turnos num processo só, o mesmo desenho do chat do Claude.
- Resume por `--conversation <id>` e `-c`.
- `agy plugin import gemini` importa a config do Gemini CLI.

O que falta saber:
- Hooks e formato das conversas em `~/.gemini/antigravity-cli/conversations/` não estão documentados.
- **No modo chat (stream-json), o status sai do stdout do próprio agente, que é um evento. No terminal (TUI) não há fonte provada.**
- Abrir pasta na IDE por comando: **não confirmado**. O item "abrir na IDE" só entra se houver comando documentado.

---

## 4. Contrato do adaptador de agente

Pacote novo `daemon/internal/agente`: um **registro** de adaptadores, cada um com uma interface pequena obrigatória e interfaces
opcionais. A capacidade nasce de **implementar a interface E de a versão instalada estar provada**. A UI só lê capacidades e nunca
compara nome de agente.

```go
package agente

type ID string // "claude", "codex", "gemini", "opencode", "agy"

// Agente: o mínimo para abrir uma sessão no terminal com status por evento.
type Agente interface {
	ID() ID
	Rotulo() string                  // "Claude Code", "opencode"...
	Detectar(ctx context.Context) Instalacao   // binário + versão; timeout curto; cache com expiração
	Provedores() []ProvedorID        // com quem esse agente fala (seção 5)
	Comando(s Lancamento) (session.Command, error) // novo ou resume; env do perfil; MCP do Podium; instruções. Prompt NUNCA no argv (plano 57)
	Eventos(ctx context.Context, s Seguir) (<-chan status.Event, error) // hook, arquivo de sessão ou SSE; NUNCA tela
	ClassificarErro(e status.Event) ClasseErro // limite_conta | instavel | definitivo | nenhum
	Capacidades(v Versao) Capacidades          // só o provado para essa versão
}

type Instalacao struct {
	Path, Versao   string
	Ok             bool
	VersaoProvada  bool   // fora da faixa provada: abre, com aviso "versão não provada" na tela
	Motivo, ComoInstalar string
}

type Capacidades struct {
	Resume, Fork, Chat, MCP, Orquestradora bool
	PermissaoPorEvento   bool // pedido de aprovação vira item da fila
	AprovarPeloApp       bool // e dá para responder sem o terminal (Claude, opencode)
	Pergunta, Subagentes bool
	LimitePorEvento      bool // parada por cota chega como evento (requisito da troca automática)
	Compact, Conectores, Transcricao bool
	CustoInformado       bool // o agente calcula US$ (opencode); senão o Podium usa prices
	SomenteLeitura       string // "hook" | "sandbox" | "" (planejadora)
	PromptPronto         string // "evento" (SessionStart) | "ritmo" (terminal quieto)
}

// Opcionais (type assertion no registro):
type ComTranscricao interface { Transcricao(s store.Session) (Leitor, error) } // chat, busca, histórico
type ComUso        interface { Uso(raizes []string, desde time.Time, fn func(cost.Mensagem)) error } // fonte ÚNICA de custo do agente
type ComCota       interface { Cota(ctx context.Context, p Perfil) (cost.Usage, error) }
type ComModelos    interface { Modelos(ctx context.Context, p Perfil) ([]Modelo, error) } // estático + descoberto
type ComLogin      interface { Login(p Perfil) (FluxoLogin, error) }
type ComChat       interface { ComandoChat(s Lancamento) (session.Command, ProtocoloChat, error) } // stream-json, HTTP, ACP
type ComFork       interface { ComandoFork(s Lancamento, origem string) (session.Command, error) }
type ComPermissao  interface { Responder(ctx context.Context, s store.Session, pedido string, decisao Decisao) error } // opencode: POST .../reply
```

Fontes de evento por agente (o `session.Manager` não sabe qual é):

| Agente | Fonte | Id da conversa | Prompt pronto |
|---|---|---|---|
| claude | socket de hooks (`podiumd hook`) | o do Podium (`--session-id`) | evento `SessionStart` |
| codex | rollout por polling (`codex.Follow`) | `session_meta.payload.id` | ritmo do terminal (ou hook `SessionStart`, se F2 provar) |
| gemini | socket de hooks (`podiumd hook --agente gemini`), `settings.json` dentro do `GEMINI_CLI_HOME` do perfil | `session_id` do `SessionStart` | evento `SessionStart` |
| opencode | SSE do servidor do próprio TUI (`--port` livre em 127.0.0.1 + senha aleatória por sessão) | `session.created` filtrado pela pasta | `server.connected` + `session.created` |
| agy | stdout stream-json (só modo chat) | `init` | `init` |

Como fica o código de hoje:
- O `switch x.Agent` de `launcher.go:172` vira `registro.Get(x.Agent).Comando(...)`.
- O `follow` do Codex (`manager.go:1174`) vira `Eventos(...)` para todos.
- `hook.Translate` passa a ser o tradutor do adaptador Claude, e o socket ganha o campo `agente` (o Gemini usa o mesmo `podiumd hook`).
- `validateCreate` consulta o registro: agente instalado e `caps.Chat` quando `mode=chat`.
- `accounts.Check` usa a compatibilidade agente × provedor.

Testes de contrato: cada adaptador tem testes de tabela com **linhas reais** gravadas da versão provada (como `codex/rollout_test.go`).
Ao migrar Claude e Codex para o contrato, os testes atuais do launcher garantem o **mesmo argv**.

---

## 5. Provedores, perfis e modelos por instalação

### 5.1 Conceitos
- **Agente:** o binário que roda a sessão (claude, codex, gemini, opencode, agy).
- **Provedor:** quem serve o modelo: `anthropic`, `openai`, `google`, `openrouter`, `ollama`, `lmstudio`, `openai_compat:<nome>`.
- **Perfil de acesso:** a "conta" de hoje, generalizada. Combina provedor, forma de acesso (`login` do agente \| `api_key` \| `local`
  sem chave), pasta do agente quando houver (`CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `GEMINI_CLI_HOME`, `XDG_DATA_HOME` do opencode),
  `base_url` (local e compatível) e referência ao segredo.
- **Modelo:** id no provedor, preço (ou 0 se local), janela de contexto, esforços e **se é apto a ferramentas**.

Compatibilidade agente × provedor (o que o `Check` aceita):

| Agente | Provedores | Observação |
|---|---|---|
| claude | anthropic (login ou chave) | — |
| codex | openai (login ou chave) | `--oss` com Ollama/LM Studio existe, mas fica fora: o opencode é a porta única para modelo local |
| gemini | google (chave paga, Vertex, Code Assist Enterprise) | Plano gratuito e Pro/Ultra encerrados em 18/06/2026 |
| opencode | openrouter, ollama, lmstudio, openai_compat, e anthropic/openai/google **só por chave de API** | Assinatura (Claude Max, ChatGPT) só pelo agente oficial: usar assinatura por cliente de terceiro fere os termos do provedor |
| agy | google (login Google) | Depende do plano K |

### 5.2 Onde fica cada coisa
| Dado | Onde | Por quê |
|---|---|---|
| Perfis (sem segredo) | `accounts.json` na pasta de dados, evoluído com `auth`, `base_url`, `agent_home`, `segredo` (só o nome da referência). Escrito só pelo daemon; o campo ausente vale `login`, então o arquivo atual continua válido | É a fonte de hoje; não duplica no SQLite |
| Segredo (chave de API) | Cofre do Podium (`daemon/internal/credencial`): `~/.config/credenciais/podium-<perfil>.env`, pasta 700 e arquivo 600, atrás de uma interface `Cofre` que permite trocar por Keychain depois | Já é a convenção do projeto. O Keychain via `security add-generic-password -w` poria o segredo no argv |
| Entrega do segredo ao agente | **Env do processo** (`OPENROUTER_API_KEY`, `GEMINI_API_KEY`...), nunca argv nem arquivo na pasta do usuário. Para o opencode, a config entra por `OPENCODE_CONFIG_CONTENT` com `{env:NOME}` | O argv é público (`ps`, plano 57). O env é legível pelo mesmo usuário, risco já aceito no `STACK.md` (mesmo usuário alcança os arquivos) |
| Config de hooks e MCP de agentes novos | Pasta do perfil criada pelo Podium (`<dados>/contas/<id>/`): `settings.json` do Gemini dentro do `GEMINI_CLI_HOME`; `config.toml` do Codex no `CODEX_HOME` das contas criadas pelo Podium | Nunca escrever no `~/.gemini`, no `~/.codex` ou no repositório do usuário |
| Catálogo de modelos | `prices.json` (embutido) + descoberto: Ollama `GET /api/tags`, LM Studio e llama.cpp `GET /v1/models`, OpenRouter `GET /api/v1/models` (traz preço). Cache de 24 h; falha não derruba a tela | Preço por provedor; local custa 0 |

### 5.3 Detecção automática (só leitura, timeout curto, paralela, como o `setup` do plano 56)
- **Binários:** `agentbin` generalizado (PATH do daemon + diretórios comuns + `~/.opencode/bin`), versão por `--version` com 3 s de timeout.
- **Logins existentes:** `~/.claude*`, `~/.codex/auth.json`, `opencode auth list`. O Podium só lê; importar vira perfil novo, nunca move nada.
- **Servidores locais:** só loopback (`127.0.0.1:11434`, `:1234`, `:8080`), 500 ms. **Nunca varre a rede.**
- **Chaves no ambiente** (`OPENROUTER_API_KEY`, `GEMINI_API_KEY`): o Podium avisa que existem e oferece guardar no cofre. Não copia
  sozinho.

### 5.4 Tela
**Configurações › Agentes e provedores** (seguir `ux-essencial` e `ui-design` no plano da tela):
- Um cartão por agente: instalado ou não, versão, "versão provada" ou aviso, capacidades em linguagem simples, como instalar.
- Um cartão por provedor: detectado, perfis, "Adicionar chave" (campo senha que vai direto ao cofre, sem eco), "Testar conexão" e
  modelos.
- **Cadeia de reserva** (seção 6).

Primeiros passos: o essencial passa a ser "um agente instalado + um perfil válido para ele", qualquer agente.

---

## 6. Política de troca por limite e custo

### 6.1 Gatilhos
- **Limite de conta:** `stopped_reason = limite_conta`, que vem de `ClassificarErro` do adaptador. Por isso `caps.LimitePorEvento` é
  requisito para a troca automática. Sem evento, a sessão fica parada e o dono decide.
- **Teto de orçamento** da sessão (plano 59A): a troca **nunca** é automática para provedor pago; pode ser proposta para modelo
  local ou mais barato.

### 6.2 Ordem de destino
1. **Mesmo agente, outro perfil do mesmo provedor com folga.** Já existe (plano 108), e o resume preserva a conversa. Retomada
   agendada quando não há perfil livre: plano 144.
2. **Cadeia de reserva da instalação:** lista ordenada `{agente, perfil, modelo}` que o dono monta na tela. Exemplo: Claude conta 2 →
   Codex → opencode/OpenRouter (modelo X) → opencode/Ollama (modelo local, só para plano marcado leve). Cada item é validado na
   hora: instalado, perfil com folga, `caps.MCP` e modelo apto a ferramentas.

### 6.3 Como o contexto passa
A troca entre agentes **abre uma sessão nova** no padrão da rotação: a nova abre primeiro e, só se abrir, a antiga é encerrada.
**Não transfere a conversa**: os formatos são incompatíveis e reler a conversa custa caro. Passa:
- O **arquivo do plano** (itens marcados).
- O **`ESTADO_ATUAL`** (handover da rotação).
- A mesma pasta, worktree e branch.
- Uma mensagem de retomada que diz de onde veio e por quê.

Problema: a sessão sem cota **não consegue escrever o ESTADO**, e o gerador de hoje usa `claude -p` (o mesmo provedor sem cota). A
política exige um **estado mecânico, sem LLM**, montado de:
- itens do plano marcados;
- `git status` e `git diff --stat` da branch;
- último `reportar_status`;
- últimas N mensagens do dono e últimas falas do agente, lidas pela transcrição do adaptador.

### 6.4 Travas
- Só **executora com arquivo de plano**. A orquestradora não troca de agente sozinha: recebe um cartão ao dono, e o destino precisa
  de `caps.Orquestradora`.
- No máximo **uma troca entre agentes por sessão por janela** (`JanelaTrocaCota`). Backoff e aviso como em `rotacao_troca.go`.
- Plano com **Risco Alto** não cai para modelo local ou "leve" automaticamente.
- Decisão pelo motor de automações num tipo novo, **`trocar_agente`** (nunca \| perguntar \| sempre), com padrão **perguntar**.
- Sem volta automática quando a cota original reabre (evita pingue-pongue); o dono decide.
- Evento `troca_agente` na linha do tempo, com origem, destino e motivo; o custo da sessão nova soma no orçamento do plano.

### 6.5 Custo e comparação
- O plano ganha campos opcionais em "Execução": `Agente:` e `Reserva: permitida|não`. Uma classe "leve" permite rotear para modelo
  barato ou local já na abertura.
- **Comparar modelos:** a ação "duplicar plano em outro agente/modelo" abre uma sessão irmã em outro worktree e usa a comparação de
  entregas que já existe.

---

## 7. Riscos e limitações

1. **Agente sem evento para algum estado.** Codex não tem evento de permissão nem de limite; Gemini não tem evento de limite;
   `agy` no TUI não tem fonte. Registrar como limitação: o estado cai para `parada` por timeout, nunca é inferido da tela. A
   capacidade fica falsa e a UI explica.
2. **Formatos não contratuais mudam sem aviso.** Rollout do Codex; JSON→JSONL do Gemini; banco do opencode; API V1×V2 do opencode.
   Mitigação: `VersaoProvada` por adaptador, testes com linhas reais por versão e aviso de "versão não provada". O banco do opencode
   nunca é lido direto.
3. **Público do Gemini CLI encolheu** (só chave paga ou Enterprise). O sucessor `agy` não tem hooks nem transcrição documentados.
4. **Modelo local fraco em ferramentas** (contexto curto no Ollama, `num_ctx`) faz a executora falhar "em silêncio". Mitigação:
   modelo marcado apto a ferramentas e nunca reserva automática para local em plano que não é leve.
5. **Termos de uso:** assinatura de consumidor só pelo agente oficial; no opencode, Anthropic, OpenAI e Google só por chave de API.
6. **Servidor local do opencode** sem senha deixa qualquer processo do usuário comandar o agente. Mitigação: porta livre em
   127.0.0.1 e `OPENCODE_SERVER_PASSWORD` aleatória por sessão, guardada só na memória do daemon. Se o TUI não honrar a senha,
   rodar `opencode serve` (com senha) + `opencode attach` no PTY. O SSE traz conteúdo: nunca vai para log.
7. **Custo contado duas vezes** (o opencode calcula e o coletor relê). Mitigação: fonte única por agente (`ComUso`). Custo
   informado pelo agente é marcado como tal.
8. **Migration da tabela `sessions`** para tirar o `CHECK`: SQLite recria a tabela central. Exige backup, reversão e teste com a
   cópia do banco real. Plano separado, risco alto.
9. **Utilitários internos presos ao Claude** (Renovar, analista, lateral, chat padrão, conectores): numa instalação sem Claude,
   somem. Mitigação: "agente utilitário" escolhido na instalação e degradação com aviso.
10. **Só macOS hoje** (launchd, Keychain, caminhos). "App para todos" vai pedir Linux e Windows; fica fora deste desenho, mas o
    `Cofre` e o `agentbin` nascem atrás de interface.
11. **Matriz de testes cresce** (agentes × versões × modos). Mitigação: testes de contrato por fixture; prova real só na versão
    provada, com modelo local (custo zero) para o opencode.
12. **ACP** (Agent Client Protocol: `opencode acp`, Gemini e outros) pode virar o protocolo único do modo chat. Fica como pesquisa,
    sem dependência: o terminal (PTY) continua por adaptador.
