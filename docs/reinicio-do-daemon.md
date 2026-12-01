# Reinício do daemon e o trabalho das sessões (plano 18)

Defeito de 28/11: cada reinício do `podiumd` mata os `claude`/`codex` filhos; no início seguinte o daemon os relançava com resume, mas ninguém mandava mensagem e a sessão voltava "parada" no meio do trabalho. Um pedido da fila "Precisa de você" também era negado em nome do dono.

## O que o daemon faz agora (`RestoreOnStart`)
| Estado antes do reinício | Ao voltar | Motivo mostrado |
|---|---|---|
| `ativa` (turno em andamento) | recebe, no próprio `--resume`, a mensagem "O daemon reiniciou e a sessão foi retomada; continue de onde parou." e volta `ativa` | — |
| `precisa_voce` (aprovação aberta) | recebe a mensagem de reapresentar o pedido (o reinício o cancelou; o dono não o negou) | — |
| `parada` | volta como estava, sem mensagem | o que já tinha (ex.: `fim_do_turno`) |
| qualquer uma com 3 retomadas automáticas na última hora | volta `parada`, sem mensagem | `limite_retomadas` |

- Uma vez por reinício (o `RestoreOnStart` roda uma vez por processo); cada envio grava um `session_event` `auto_resume`, e o limite de 3 por hora por sessão conta esses eventos (a janela é de 1 h, não há contador novo).
- A mensagem vai como prompt posicional do `--resume`/`codex resume`: nada é digitado no terminal antes de o agente estar de pé (sem corrida).

## Motivo da parada (item A)
`session.stopped_reason` (migration 1800, aditiva) é gravado junto com o status `parada`, a partir do evento que causou a parada: `Stop`/`IdlePrompt`/`SubagentStop` → `fim_do_turno`; `PendingTimeout` → `sem_confirmacao`; relançamento do reinício → `daemon_reiniciou`; limite → `limite_retomadas`. Some quando a sessão volta a trabalhar. A lista e o cabeçalho mostram no tooltip "parou: …". Sessão encerrada já tinha `end_reason` ("processo terminou (código N)").

**Erro de API e limite de conta (plano 42):** o hook `StopFailure` já era assinado, mas virava um `Stop` comum. Agora leva o erro e a parada ganha `erro_api`, `erro_api_definitivo` ou `limite_conta`; o `erro_api` dispara a retomada automática com recuo (30 s, 2 min, 5 min) e o mesmo limite de 3 por hora. Ver `docs/RETOMADA-AUTOMATICA.md`.

## Pedido pendente da fila (item C, decisão)
O schema da fila só tem `pendente|aprovado|negado` (CHECK). Recriar a tabela para um status "cancelado" é migration pesada por pouco ganho, então: o item aberto é fechado ao subir o daemon como `negado` com motivo `daemon_reiniciou` (a tela diz "cancelado: não foi você", nunca "negado por você"), a sessão retomada é instruída a repetir a ação e o pedido repetido vira um item **novo e pendente** (o índice de pendente igual só vale enquanto está pendente). O agente não recebe uma negativa que o dono nunca deu. Teste: `TestPedidoCanceladoPeloReinicioVoltaPendenteQuandoASessaoRepete`.

## Reinício sem matar (item D, análise; não implementado)
Manter os `claude` vivos entre reinícios exige que o processo e o PTY não sejam filhos do daemon: um supervisor separado (ex.: `podium-pty`, dono dos PTYs, falando por socket Unix com o daemon) ou `tmux`/`screen` como dono do PTY. Custos: protocolo novo entre dois processos, reanexar scrollback (ring) e fila de input, ciclo de vida do supervisor (quem o reinicia, e ele passa a ser o ponto único de falha), segurança do socket, e mudança no `launchd` (o supervisor precisa sobreviver ao `kickstart -k`, que mata o grupo de processos). É trabalho de uma fase própria, não deste plano. Enquanto isso, a regra é não reiniciar com sessões vivas (item E); B e C reduzem o dano quando o reinício acontece.

## Regra para quem reinstala (item E)
`scripts/instalar-app-mac.sh` não reinicia o daemon sem `--reiniciar-daemon` e avisa quantas sessões vivas seriam afetadas (`scripts/testar-instalador.sh`, no preflight). Está no `CLAUDE.md` do repo; os prompts de planos futuros não devem mandar `launchctl kickstart`.

## Aviso da filha para a mãe e o reinício (plano 21)

- `session.stopped_at` (migration 2100) guarda quando a sessão parou; o reinício **não** o zera (a filha segue parada há N minutos) e o alerta `child_stalled` usa a chave `stalled:<filha>:<stopped_at>`, então não repete depois de subir de novo.
- Os avisos (`child_event`) e o cursor de cada orquestradora ficam no SQLite: reiniciar o daemon não perde aviso não lido nem entrega o mesmo duas vezes.
- A parada que o próprio reinício causa **e** que reenvia a mensagem de retomada (a sessão volta `ativa` em segundos) não avisa a mãe; só avisa quando a retomada não acontece (`limite_retomadas`).

## Filha que se fecha e mãe acordada, e o reinício (plano 29)

- A filha com `concluida=true` e parada se encerra pelo timer **ou** pela varredura do watcher (a cada 30 s, a partir de `stopped_at` e `concluded`, ambos no SQLite): o reinício não a deixa aberta para sempre.
- A **fila de avisos na mãe é de memória**: o que ainda não saiu como linha `[Podium] …` no prompt da mãe se perde no reinício (os `child_event` continuam no banco e `podiumd filhas`/`esperar_filhas` os leem).
- As ferramentas MCP somem da mãe que não recarrega depois do reinício; `podiumd filhas --config <arquivo>` não depende delas (o arquivo de config é regravado ao relançar a mãe, mesmo caminho).

## Reinício pendente e reinício quando ocioso (plano 93)

- **Aviso (`GET /v1/status`)**: ao subir, o daemon guarda o hash do próprio executável; `restart_pending: true` quando o arquivo em disco passa a ter outro conteúdo (o instalador troca o binário sem reiniciar). Touch ou cópia idêntica não conta; arquivo sumido (instalação no meio) também não. Nada reinicia por causa disso.
- **Reinício quando ocioso** é a automação `reiniciar_ocioso` (preferência em Ajustes, como as outras do plano 91.1). `perguntar` (padrão) = nunca reinicia sozinho: depois de N minutos (10) sem sessão `ativa` nem `precisa_voce` e com binário novo, o daemon faz UMA pergunta ao dono (cartão `automacao` numa sessão viva); aprovar reinicia e grava `sempre`, recusar grava `nunca`. `sempre` = reinicia quando a condição vale; `nunca` = desligado. Sem sessão viva não há onde mostrar o cartão, então só vale o aviso em "Para você".
- **Garantias**: a contagem dos N minutos zera a cada sessão ativa ou esperando o dono; na hora de sair o daemon confere de novo as sessões (turno que começou no intervalo cancela); a saída é o SIGTERM limpo e o launchd (`KeepAlive`) o sobe, com `RestoreOnStart` retomando as sessões. O motivo fica em `session_event` `automation` e no log. Fora do launchd (execução manual) o daemon apenas sai.
- **Reinício com dreno (plano 75)**: `reiniciar_ocioso = dreno` (opção nova; o padrão continua `perguntar`). Com binário novo instalado o daemon entra em dreno (só se não há `precisa_voce`): avisa ("reinício em dreno: turnos novos esperam") em "Para você" e nas orquestradoras; mensagens do dono, linhas `[Podium]` e `enviar` (`Manager.Input` e `ChatSend`, os dois únicos pontos onde entrada vira turno) vão para uma fila gravada na `meta` (`dreno_fila`) em vez de começar turno; sessão em `precisa_voce` nunca é segurada. Reinicia quando não há sessão `ativa` (orquestradora parada no `esperar_filhas` conta como entre turnos: é retomável) nem `precisa_voce` nem ocupante extra (`Vigia.AdicionarExtra`, usado pelo plano 66). Teto 15 min (`meta reinicio_dreno_teto_s`, em segundos): estourou, sai do dreno, libera a fila na ordem e tenta de novo em 30 min. No máximo 1 reinício por 30 min (`meta reinicio_dreno_ultimo`). Depois da subida, a fila retida é entregue e o daemon confere `hooks_ok` e versão rodando = instalada em até 60 s; falhou, restaura `podiumd.anterior` (o `scripts/instalar.sh` o guarda quando o conteúdo muda) e reinicia de novo; sem binário anterior só avisa. Cada reinício é conferido uma vez (sem laço).
- **Manual**: `POST /v1/daemon/restart` ([Reiniciar agora] em "Para você") exige versão nova e nenhuma sessão `ativa`.

## Backup diário do `mesa.db` e como restaurar (plano 51)
- **Onde:** `~/Library/Application Support/Podium/backups/mesa-diario-AAAAMMDD.db` (data de São Paulo, modo 600). Na subida e a cada hora o daemon confere se a cópia mais nova tem mais de 24 h (o Mac dorme; um ticker de 24 h deriva) e, se tiver, copia com `VACUUM INTO` (uma conexão só: escritas esperam alguns instantes, não falham).
- **Verificação:** o `PRAGMA quick_check` roda **na cópia**, não no banco vivo; se falhar, a cópia é apagada, a retenção não roda e o erro vai ao log do daemon e a `GET /v1/health` → `backup` (`ok=false`, `erro`).
- **Espaço:** antes de copiar o daemon exige espaço livre ≥ 2× o tamanho do `mesa.db` (+ `-wal`). Sem isso não copia e registra "sem espaço para o backup diário: X MB livres, preciso de Y MB". Com o banco em ~90 MB, 7 cópias ocupam ≈ 650 MB.
- **Retenção:** mantém as 7 cópias `mesa-diario-*` mais recentes e apaga as mais antigas. **Só** esse padrão é podado: os backups de migration (`mesa-<UTC>.db`) e qualquer outro arquivo de `backups/` nunca são apagados (apague à mão se precisar de espaço).
- **Restaurar (decisão e ação do dono):** 1) pare o daemon (com a regra de não reiniciar com sessões vivas); 2) guarde o estado atual: `mv mesa.db mesa.db.quebrado; rm -f mesa.db-wal mesa.db-shm` (o `-wal`/`-shm` do banco antigo não valem para a cópia); 3) `cp backups/mesa-diario-AAAAMMDD.db mesa.db && chmod 600 mesa.db`; 4) suba o daemon. O que foi gravado depois da data da cópia se perde.
