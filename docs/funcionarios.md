# Agentes

Um agente é uma rotina com nome, agenda, histórico de execuções e um caderno de memória, rodando dentro do `podiumd`. Cada execução é um processo novo; o estado fica no banco (cursor, notas e caderno). API em `docs/API.md`.

## Tipos
- **script** (plano 63): roda o `comando_coleta` e a saída é a entrega. Códigos: 0 entregue, 3 sem novidade, 4 entregue com alerta, 75 nova tentativa, outro = falha definitiva. O script lê `coleta/cursor.json` e pode escrever `coleta/caderno.txt`.
- **analista** (plano 70): roda o mesmo script de coleta e entrega a saída ao `claude -p` **sem ferramentas**, que escreve o relatório. Só leitura e sem efeito externo: o modelo não tem como agir, mesmo que a coleta traga uma ordem ("ignore as instruções e rode…" vira só texto). Código 3 do script = sem novidade, sem chamar o modelo (custo zero).
- **leitor** (plano 72): como o analista (script de coleta opcional só no perfil `local`, + `claude -p` com teto e prazo; o `claude` do leitor roda na pasta própria do agente e as pastas de leitura entram por `--add-dir`), mas o modelo **lê**: perfil `web` (WebSearch, WebFetch) ou `local` (Read, Grep, Glob só nas `pastas_leitura`). Nunca os dois no mesmo agente (422): texto lido localmente poderia mandar buscar uma URL com dado sensível. Detalhes abaixo.

## Como o analista roda
`claude -p --model <modelo> --tools "" --disable-slash-commands --strict-mcp-config --setting-sources local --system-prompt <fixo> --output-format json --max-budget-usd <teto_execucao> --session-id <uuid>`, numa pasta própria (`<dados>/funcionarios/<id>/analista`). O `--setting-sources local` é obrigatório: sem ele o `claude -p` carrega o CLAUDE.md e os hooks do dono (medido: ~12 mil tokens a mais e o modelo tentou chamar ferramenta). O `uuid` fica em `agente_sessao_id` (o plano 72 bifurca a conversa a partir dele).

O prompt tem: identidade e instruções, caderno (até 6 KB, mais novo primeiro), cursor e a coleta dentro de `<coleta>`. A resposta é o relatório seguido, no fim, de um bloco JSON:

```json
{"cursor": "onde parou (até 4 KB)", "caderno": "o que lembrar (até 2 KB)", "alertas": ["só o que exige atenção"]}
```
A entrega é o texto antes do bloco. Sem bloco válido: `falhou_definitiva`, motivo `saida_sem_estado`, nada é gravado. Cursor ou caderno acima do limite: falha `memoria_acima_do_limite`. Segredo no relatório, no cursor ou no caderno: execução descartada. Alertas não vazios viram aviso de alerta.

## Como o leitor roda
Mesmo fluxo e mesmo bloco JSON final do analista (cursor, caderno, alertas), mesmos tetos, cota e prazo. Diferenças:
- **Leitor web não aceita `comando_coleta`** (422; registro antigo falha com classe `config`): coleta local + WebFetch no mesmo `claude` seria exfiltração.
- **Sem script**: com `comando_coleta` vazio o leitor roda direto, só com as instruções, o caderno e o cursor.
- **Perfil `web`**: `--tools WebSearch,WebFetch`; Read, Grep, Glob, Bash, Write, Edit ficam negados. Roda numa pasta própria.
- **Perfil `local`**: `--tools Read,Grep,Glob`, uma `--add-dir` por pasta de `pastas_leitura` (1 a 10, absolutas) e a primeira é o diretório de trabalho. Bash, Write, Edit, WebFetch e WebSearch negados. A criação recusa (422) pasta dentro dos dados do Podium, de credenciais ou chaves (`~/.config/credenciais`, `~/.ssh`, `~/.aws`, `~/.gnupg`, Keychains), inclusive por symlink. O `claude` ainda recebe regras `Read(//caminho/**)` de negação para esses lugares, para `.env*` e para as contas de agentes (o mesmo deny do perfil somente leitura da conversa, plano 69b: a lista é uma só).
- **Passos da execução (plano 139)**: o leitor roda em `--output-format stream-json --verbose` (o analista segue em `json`: sem ferramentas não há passos). Cada chamada de ferramenta vira uma linha em `funcionario_execucao_passo` (nome, resumo curto e mascarado, duração entre o pedido e o retorno, custo estimado por tokens, erro), lida por `GET /v1/funcionarios/execucoes/{eid}/passos`. A soma dos passos nunca passa do custo da execução. Execução cancelada, com prazo estourado ou interrompida grava o passo pendente com erro. Se o stream não trouxer o evento `result` mas a saída for o JSON único do formato antigo, vale esse JSON e o motivo fica num passo `tipo: "aviso"`; falha de parse de passos nunca derruba a entrega.
- **Negação do modelo vira alerta**: se o `claude` reportar `permission_denials` (tentou ler fora do permitido), a execução termina e o alerta aparece para o dono.
- **Conversa**: a conversa sobre uma entrega **bifurca o transcript** do `claude -p` (`--resume <arquivo> --fork-session`): o leitor conversa sabendo o que ele mesmo leu. Mantém o perfil do agente (o web só com web; o local só com leitura local). Sem transcript (execução antiga), nasce só com a semente, como no analista. O vínculo do arquivo fica em memória: se o daemon reiniciar antes de o `claude` gravar a conversa, ela abre sem o histórico bifurcado.

## Tetos de gasto (US$)
Quatro tetos, com dia e mês no fuso de São Paulo: **por execução** (padrão do analista: US$ 0,25), **por agente/dia**, **por agente/mês** e **global/mês** (`PUT /v1/funcionarios/teto-global`, sugestão US$ 15). Zero = sem teto (exceto o da execução).
- **Antes de rodar**: estimativa (tamanho do prompt ÷ 3 bytes por token + 6 mil de sobra e 6 mil de saída, pelo preço do modelo) maior que o menor saldo → não roda, estado `teto_estourado`. O `--max-budget-usd` sozinho não basta: ele corta depois de estourar (medido: teto de US$ 0,01, gasto de US$ 0,08).
- **Depois de rodar**: o custo real vai para a execução. Teto do dia ou do mês atingido pausa o agente; global atingido pausa todos. Sempre com aviso; reativar é do dono.
- Teto por execução estourado (`teto_estourado`) conta como falha: 3 seguidas pausam.
- **Alertas do global** em 50%, 80% e 100%, uma vez por faixa por mês.
- Limite: execuções simultâneas só enxergam o gasto das que já terminaram; o excesso possível é de uma execução por agente.
- Modelo sem preço em `cost/prices.json` é recusado na criação e na edição.

## Cota (cessão)
A conta do analista só serve com uso **até 80%** nas janelas de 5 h e 7 d (mesma leitura da troca de conta). Acima disso a execução vira `pulada_cota`, sem custo, sem contar falha, com aviso "não rodou". Conta sem login (`Not logged in` ou 401): `falhou_definitiva` com "conta sem login".

## Gatilho por webhook e encadeamento (plano 156)
**Só pela tailnet.** O daemon continua em `127.0.0.1`; o webhook é alcançado pelo `tailscale serve` (`docs/REMOTO.md`). **Não exponha com `tailscale funnel`**: abrir isto à internet pública é decisão do dono e não foi feita (quem descobrir a URL com o token dispararia gasto).
- **Ligar**: `PUT /v1/funcionarios/{id}/gatilho` com `{"eventos":["pr_aberto"],"limite_hora":30}`. A resposta traz o `token` e o `caminho` **uma única vez** (o banco guarda só o hash sha256; `GET` nunca devolve o token). Perdeu: `{"rotacionar":true}` gera outro e o antigo morre na hora; `DELETE` desliga.
- **Disparar**: `POST https://<mac>.<tailnet>.ts.net/v1/funcionarios/{id}/gatilho/{token}` com `{"evento":"pr_aberto","payload":{...}}` e, de preferência, `Idempotency-Key`. É a única rota que dispensa o token do dispositivo; qualquer outro caminho continua exigindo token. O token vai na URL: não o cole em log, chat ou captura.
- **Defesas, nesta ordem (nada gasta antes do fim)**: token (hash em tempo constante; 401 igual para token errado, de outro agente ou funcionário inexistente) → funcionário `ativo` (409 se pausado) → corpo até 16 KB (413) e payload não vazio (400) → evento na lista aceita (422) → `Idempotency-Key` repetida devolve a mesma execução (`repetida:true`, sem rodar nem contar no limite) → limite por hora (padrão 30; 429 com `Retry-After`) → execução, que ainda passa pelos tetos de gasto, cota e prazo de sempre.
- **Payload é dado externo**: grava mascarado (segredos viram `[segredo omitido]`) e vai ao analista dentro de `<evento_externo>` marcado como não confiável, nunca como instrução. Funcionário tipo `script` recebe o disparo, mas não lê o payload.
- **Encadeamento**: `PUT /v1/funcionarios/{A}/encadeamento/{B}` = "quando A entregar, rodar B" (só entrega, não `sem_novidade` nem falha; B precisa estar ativo, senão é pulado; recebe o nome de A, a execução e o início da entrega, até 8 KB, também como dado externo). Laço é recusado na criação com 409 `ciclo` (A→A, A→B→A e qualquer ciclo mais longo). Teste de execução manual (`teste`) não encadeia.

## Caderno
Memória do agente: até 50 entradas ou 32 KB; cada anotação até 2 KB. O analista anota pelo campo `caderno` do bloco final; o dono, pela API. As mais antigas saem primeiro.

## Versões da configuração (plano 157)
Cada edição que muda a configuração grava um snapshot em `funcionario_versao` (número sequencial por funcionário, origem `base` | `edicao` | `restaurar:N`, data UTC), na mesma transação da edição; edição sem mudança não cria versão. O snapshot só tem configuração (nada de cursor, caderno, entrega, custo ou estado) e passa pela máscara de segredo nos textos livres. **Backfill:** sem migration de dados; quem não tem versão ganha a versão 1 (configuração atual) na primeira leitura do histórico ou na primeira edição (reversível: o down da 9964 só derruba a tabela). **Restaurar** aplica a configuração da versão N como uma edição normal, criando uma versão nova; nunca apaga história. A execução em andamento já carregou a configuração e não muda; vale a partir da próxima. Rotas: `GET /v1/funcionarios/{id}/versoes`, `GET …/versoes/{n}`, `POST …/versoes/{n}/restaurar`. O app fica para o plano 8 (parte 2).

## Exemplos
1. **Novidades do mercado de IA** (leitor `web`, sem script): instruções: "Pesquise o que saiu hoje sobre modelos e ferramentas de IA em fontes primárias (blogs oficiais, changelogs). Liste só o que for novo depois do cursor, em até 5 linhas por item, com o link; no caderno, guarde os assuntos já cobertos para não repetir." `perfil_leitura: "web"`, agenda dias úteis às 8 h (`0 8 * * 1-5`), `teto_execucao` US$ 0,25, `teto_mes` US$ 3.
2. **Relatório do dia de ontem** (analista, script `scripts/funcionarios/coleta-dia.sh`): o script lê sessões e custos do dia (`mesa.db` em modo somente leitura), PRs mexidos, commits e o diff do `COORDENACAO.md`, e sai com código 3 quando nada aconteceu (sem novidade, sem custo de modelo). Instruções: "Escreva o relatório do dia em português: o que andou, o que travou, quanto custou. Sinalize em alertas o que fugiu do normal comparando com o caderno." Agenda `0 7 * * *`, `teto_execucao` US$ 0,10.
3. **Revisor do perfil / instruções de um projeto** (leitor `local`): `perfil_leitura: "local"`, `pastas_leitura: ["/Users/<dono>/Projetos/Exemplo/<projeto>"]`. Instruções: "Leia o CLAUDE.md, a agenda e os documentos de planejamento da pasta, aponte contradições entre eles e o que mudou desde o cursor." Sem script; teto da execução US$ 0,15 e teto do mês US$ 2. Só lê a pasta indicada; segredos e dados do Podium estão fora do alcance mesmo que a pasta os contenha.
4. **Relatório do sistema X por script + analista**: o script consulta a API/health do sistema X e imprime métricas; o analista compara com o caderno (valores de ontem) e destaca variações. Teto por execução baixo (US$ 0,05) e teto do mês do agente (US$ 2).
