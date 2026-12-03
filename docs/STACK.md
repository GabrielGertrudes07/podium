# Podium: stack e decisões

Plataforma desktop e web para orquestrar sessões de agentes de terminal (Claude Code e Codex hoje; Gemini CLI e opencode, com OpenRouter e modelos locais, no desenho de `docs/AGENTES.md`): orquestradoras que só delegam, executoras que fazem, fila "Precisa de você", custo por conta e modelo. Substitui o uso de uma TUI em tmux por um painel com estado por evento.

**Visão (03/12/2026): app para todos.** Cada pessoa instala na própria máquina e o Podium usa os agentes e provedores que ela tiver; nada fica fixo à máquina do dono (contas, caminhos, provedores): o que existe é detectado.

Mockup de referência do layout: `docs/mockup-v9.html` (HTML único, dados de exemplo).

## Decisões

| Tema | Decisão | Motivo |
|---|---|---|
| Vida do produto | **App para todos**: cada pessoa instala o seu; 1 usuário por instalação, vários dispositivos dele | Sem multiusuário nem multi-tenant (decisão de 03/12/2026, substitui "produto interno") |
| Daemon | **Go**, sob launchd, dono dos PTYs e das sessões | Sessões sobrevivem à janela; resume automático |
| Terminal | **PTY próprio** (sem tmux) + xterm.js no cliente | Status por evento, sem depender de leitura de tela |
| Banco | **SQLite único em WAL**, só o daemon escreve | Um usuário, sem servidor; backup = copiar o arquivo |
| Cliente | **React + Tailwind + shadcn + GSAP**, um só código | Duas cascas, um cliente: não mantém dois |
| Casca desktop | **Electron** | Decidido pelo dono |
| Casca remota | **PWA** servida pelo daemon, instalada no Android | Mandar prompt, aprovar fila e ler chat no celular |
| Push | **Web Push (VAPID)** + service worker | Android recebe com o app fechado; conteúdo genérico na notificação |
| Rede remota | **Tailscale** (`tailscale serve`, HTTPS do MagicDNS) | Sem porta aberta na internet |
| Agentes | Claude Code e Codex na v1; **adaptadores plugáveis** (Gemini CLI, opencode, Antigravity CLI depois de provado) atrás de um contrato único, com capacidades por versão provada (`docs/AGENTES.md`) | Fugir do limite de conta, cortar custo, comparar modelos, privacidade/offline |
| Provedores | Perfis de acesso por instalação: login do agente, chave de API (no cofre, entregue por env) ou servidor local em loopback (Ollama, LM Studio, compatível com OpenAI); OpenRouter e modelos locais pelo opencode | Nada no banco em texto puro; o agente oficial é o único caminho para assinatura de consumidor |
| Status | **Por evento**: hooks do Claude e do Gemini; arquivo de sessão do Codex; SSE do servidor local do opencode. Agente sem evento para um estado = limitação registrada | Leitura de tela é frágil: foi a causa dos erros da abordagem anterior (TUI em tmux) |
| Custo | Coletor de custo dentro do daemon, mesmo banco | Gasto por modelo, sessão e tarefa em um lugar só |
| Contas | O dono escolhe a conta (perfil) ao abrir; sem balanceamento automático. Por limite: outra conta do mesmo provedor (planos 108/144) e, se o dono ligar, a cadeia de reserva entre agentes, com handoff pelo plano + `ESTADO_ATUAL`, nunca pela conversa | Balanceamento automático escolhia mal |

## Regras de status (contrato de produto)
- **Ativa:** turno em andamento ou agente em segundo plano vivo.
- **Precisa de você:** pedido de aprovação ou pergunta aberta.
- **Parada:** processo vivo sem turno e sem agente em segundo plano. Sessão parada nunca conta como ativa.
- **Encerrada:** processo morto; vai para o Histórico e pode ser reaberta.

## Fonte da verdade
- Estado de sessões, histórico, decisões e custo: `mesa.db` do daemon (SQLite).
- Transcrições: arquivos (ou API/export) de cada agente; o daemon indexa, não duplica. O banco interno de um agente (ex.: opencode) nunca é lido direto.
- Perfis e provedores: `accounts.json` (sem segredo); chaves no cofre `~/.config/credenciais/` (700/600).
- Cota por conta: API/arquivo de cada provedor, com cache e expiração; erro 429 não derruba o painel.

## Segurança
- O daemon **nunca** ouve em `0.0.0.0`: `127.0.0.1` (Electron) e interface do Tailscale (remoto).
- API com token por dispositivo, revogável, guardado só como hash.
- Ação de risco alto (apagar, push, deploy) exige confirmação extra, no celular também.
- Sem segredo em log, resposta ou commit. Notificação push sem conteúdo sensível.
- O escopo do MCP da orquestradora (token de escopo, Guard, pasta dentro da mãe) limita só o caminho **pelas ferramentas e pela API**: todas as sessões rodam com o mesmo usuário do sistema, então um agente com shell ainda alcançaria os arquivos do daemon (config do MCP, token mestre). Isolamento de SO (usuário/sandbox por sessão) fica fora da v1; decisão registrada em 28/11 (plano 04).
- Árvore de sessões: `parent_id` só aponta para orquestradora (senão 400) e a área é herdada da mãe (quebra do v1 aceita, 28/11). Orquestradora que sai sozinha não mata as executoras: ficam vivas, marcadas `orphan`, e o dono decide.
- O resumo do "Renovar" passa por revisão do dono antes de abrir a sessão nova.

## Infra
Roda na máquina de quem instala (hoje só macOS: launchd e Keychain; Linux/Windows ficam para depois), nunca numa VPS. Impedir repouso enquanto há sessão ativa. Logs rotacionados em `~/Library/Logs/Podium`. Dados em `~/Library/Application Support/Podium`.

## Alternativas descartadas
- **tmux como motor:** status por tela, o problema que originou o projeto.
- **PostgreSQL:** serviço extra no Mac para um usuário só.
- **Tauri:** decidido Electron.
- **App Expo no celular:** a PWA cobre o uso; a API não muda se um dia for preciso.

## Riscos e pontos de reavaliação
1. **Hooks/arquivo de sessão do Codex** podem não dar status confiável: provar na fase 1; se falhar, só arquivo de sessão, nunca tela.
2. **Remoto na v1** é o item que mais atrasa: entra depois de o núcleo estar provado; se a fase 1 atrasar, ele cede.
3. **Cota via API** pode dar 429: cache e degradar com aviso.
4. **Push no Android** sofre com economia de bateria: o dono libera o Chrome.
5. **Convivência** com a ferramenta anterior até o dono aceitar o roteiro de desligamento. O Podium lê os diretórios de conta do Claude Code/Codex (só leitura nos de transcrição): nunca apagar nem mover.
6. **Formatos não contratuais** dos agentes (rollout do Codex, sessões do Gemini, API V1×V2 do opencode) mudam sem aviso: versão provada por adaptador e aviso de "versão não provada".
7. **Gemini CLI** perdeu o acesso gratuito e Pro/Ultra em 18/06/2026 (só chave paga ou Code Assist Enterprise); o sucessor `agy` ainda não tem hooks nem transcrição documentados.
8. **Modelo local** fraco em ferramentas: nunca recebe executora sozinho fora de plano marcado leve.

## Fora da v1
Multiusuário/multi-tenant, VPS, app nativo no celular. (Outros agentes saíram desta lista em 03/12/2026: entram pelos adaptadores de `docs/AGENTES.md`.)

## Fases
1. Daemon + PTY + sessões + resume + SQLite (e prova do status do Codex).
2. Janela Electron com lista e terminal.
3. Contas, áreas, filtros e "perguntar a conta".
4. Orquestradora, MCP (`criar_sessao`, `enviar`, `ler`, `esperar`, `encerrar`) e árvore.
5. Fila "Precisa de você", lote com preview e notificações.
6. Custo e contexto: coletor, Dashboard, Resumo da sessão, medidor, teto, desperdício.
7. Renovar, Histórico, busca global, ⌘K, linha do tempo.
8. Git/PR e worktrees opcionais.
9. Web remota (PWA, token, Tailscale, push) e troca de conta na mesma sessão.
10. Paridade com a ferramenta anterior e desligamento dela.
11. Agentes e provedores plugáveis: núcleo do adaptador, perfis e cofre, Codex com paridade, opencode, Gemini CLI, cadeia de reserva (`docs/AGENTES.md`).

## Detalhes que viram retrabalho
Fuso `America/Sao_Paulo` na exibição, UTC no banco. Moeda: US$ (custos dos provedores). Identificadores: UUID v7 para sessões. Idioma da interface: português do Brasil.
