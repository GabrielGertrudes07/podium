# Podium: stack e decisões

Plataforma desktop e web para orquestrar sessões de agentes (Claude Code e Codex): orquestradoras que só delegam, executoras que fazem, fila "Precisa de você", custo por conta e modelo. Substitui o uso de uma TUI em tmux por um painel com estado por evento.

Mockup de referência do layout: `docs/mockup-v9.html` (HTML único, dados de exemplo).

## Decisões

| Tema | Decisão | Motivo |
|---|---|---|
| Vida do produto | Produto interno, 1 usuário, vários dispositivos dele | Sem multiusuário nem multi-tenant na v1 |
| Daemon | **Go**, sob launchd, dono dos PTYs e das sessões | Sessões sobrevivem à janela; resume automático |
| Terminal | **PTY próprio** (sem tmux) + xterm.js no cliente | Status por evento, sem depender de leitura de tela |
| Banco | **SQLite único em WAL**, só o daemon escreve | Um usuário, sem servidor; backup = copiar o arquivo |
| Cliente | **React + Tailwind + shadcn + GSAP**, um só código | Duas cascas, um cliente: não mantém dois |
| Casca desktop | **Electron** | Decidido pelo dono |
| Casca remota | **PWA** servida pelo daemon, instalada no Android | Mandar prompt, aprovar fila e ler chat no celular |
| Push | **Web Push (VAPID)** + service worker | Android recebe com o app fechado; conteúdo genérico na notificação |
| Rede remota | **Tailscale** (`tailscale serve`, HTTPS do MagicDNS) | Sem porta aberta na internet |
| Agentes | Claude Code e Codex já na v1 | Decidido pelo dono |
| Status | **Por evento**: hooks do Claude; arquivo de sessão do Codex | Leitura de tela é frágil: foi a causa dos erros da abordagem anterior (TUI em tmux) |
| Custo | Coletor de custo dentro do daemon, mesmo banco | Gasto por modelo, sessão e tarefa em um lugar só |
| Contas | O dono escolhe a conta ao abrir; sem balanceamento automático | Balanceamento automático escolhia mal |

## Regras de status (contrato de produto)
- **Ativa:** turno em andamento ou agente em segundo plano vivo.
- **Precisa de você:** pedido de aprovação ou pergunta aberta.
- **Parada:** processo vivo sem turno e sem agente em segundo plano. Sessão parada nunca conta como ativa.
- **Encerrada:** processo morto; vai para o Histórico e pode ser reaberta.

## Fonte da verdade
- Estado de sessões, histórico, decisões e custo: `mesa.db` do daemon (SQLite).
- Transcrições: arquivos de cada agente (Claude e Codex); o daemon indexa, não duplica.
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
Roda no Mac do dono (não vai para a VPS). Impedir repouso enquanto há sessão ativa. Logs rotacionados em `~/Library/Logs/Podium`. Dados em `~/Library/Application Support/Podium`.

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

## Fora da v1
Multiusuário, VPS, app nativo no celular, outros agentes além de Claude e Codex.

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

## Detalhes que viram retrabalho
Fuso `America/Sao_Paulo` na exibição, UTC no banco. Moeda: US$ (custos dos provedores). Identificadores: UUID v7 para sessões. Idioma da interface: português do Brasil.
