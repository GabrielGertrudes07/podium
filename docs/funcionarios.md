# Funcionários

Um funcionário é uma rotina com nome, agenda, histórico de execuções e um caderno de memória, rodando dentro do `podiumd`. Cada execução é um processo novo; o estado fica no banco (cursor, notas e caderno). API em `docs/API.md`.

## Tipos
- **script** (plano 63): roda o `comando_coleta` e a saída é a entrega. Códigos: 0 entregue, 3 sem novidade, 4 entregue com alerta, 75 nova tentativa, outro = falha definitiva. O script lê `coleta/cursor.json` e pode escrever `coleta/caderno.txt`.
- **analista** (plano 70): roda o mesmo script de coleta e entrega a saída ao `claude -p` **sem ferramentas**, que escreve o relatório. Só leitura e sem efeito externo: o modelo não tem como agir, mesmo que a coleta traga uma ordem ("ignore as instruções e rode…" vira só texto). Código 3 do script = sem novidade, sem chamar o modelo (custo zero).
- **leitor** (plano 72): como o analista (script de coleta opcional só no perfil `local`, + `claude -p` com teto e prazo; o `claude` do leitor roda na pasta própria do funcionário e as pastas de leitura entram por `--add-dir`), mas o modelo **lê**: perfil `web` (WebSearch, WebFetch) ou `local` (Read, Grep, Glob só nas `pastas_leitura`). Nunca os dois no mesmo funcionário (422): texto lido localmente poderia mandar buscar uma URL com dado sensível. Detalhes abaixo.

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
- **Negação do modelo vira alerta**: se o `claude` reportar `permission_denials` (tentou ler fora do permitido), a execução termina e o alerta aparece para o dono.
- **Conversa**: a conversa sobre uma entrega **bifurca o transcript** do `claude -p` (`--resume <arquivo> --fork-session`): o leitor conversa sabendo o que ele mesmo leu. Mantém o perfil do funcionário (o web só com web; o local só com leitura local). Sem transcript (execução antiga), nasce só com a semente, como no analista. O vínculo do arquivo fica em memória: se o daemon reiniciar antes de o `claude` gravar a conversa, ela abre sem o histórico bifurcado.

## Tetos de gasto (US$)
Quatro tetos, com dia e mês no fuso de São Paulo: **por execução** (padrão do analista: US$ 0,25), **por funcionário/dia**, **por funcionário/mês** e **global/mês** (`PUT /v1/funcionarios/teto-global`, sugestão US$ 15). Zero = sem teto (exceto o da execução).
- **Antes de rodar**: estimativa (tamanho do prompt ÷ 3 bytes por token + 6 mil de sobra e 6 mil de saída, pelo preço do modelo) maior que o menor saldo → não roda, estado `teto_estourado`. O `--max-budget-usd` sozinho não basta: ele corta depois de estourar (medido: teto de US$ 0,01, gasto de US$ 0,08).
- **Depois de rodar**: o custo real vai para a execução. Teto do dia ou do mês atingido pausa o funcionário; global atingido pausa todos. Sempre com aviso; reativar é do dono.
- Teto por execução estourado (`teto_estourado`) conta como falha: 3 seguidas pausam.
- **Alertas do global** em 50%, 80% e 100%, uma vez por faixa por mês.
- Limite: execuções simultâneas só enxergam o gasto das que já terminaram; o excesso possível é de uma execução por funcionário.
- Modelo sem preço em `cost/prices.json` é recusado na criação e na edição.

## Cota (cessão)
A conta do analista só serve com uso **até 80%** nas janelas de 5 h e 7 d (mesma leitura da troca de conta). Acima disso a execução vira `pulada_cota`, sem custo, sem contar falha, com aviso "não rodou". Conta sem login (`Not logged in` ou 401): `falhou_definitiva` com "conta sem login".

## Caderno
Memória do funcionário: até 50 entradas ou 32 KB; cada anotação até 2 KB. O analista anota pelo campo `caderno` do bloco final; o dono, pela API. As mais antigas saem primeiro.

## Exemplos
1. **Novidades do mercado de IA** (leitor `web`, sem script): instruções: "Pesquise o que saiu hoje sobre modelos e ferramentas de IA em fontes primárias (blogs oficiais, changelogs). Liste só o que for novo depois do cursor, em até 5 linhas por item, com o link; no caderno, guarde os assuntos já cobertos para não repetir." `perfil_leitura: "web"`, agenda dias úteis às 8 h (`0 8 * * 1-5`), `teto_execucao` US$ 0,25, `teto_mes` US$ 3.
2. **Relatório do dia de ontem** (analista, script `scripts/funcionarios/coleta-dia.sh`): o script lê sessões e custos do dia (`mesa.db` em modo somente leitura), PRs mexidos, commits e o diff do `COORDENACAO.md`, e sai com código 3 quando nada aconteceu (sem novidade, sem custo de modelo). Instruções: "Escreva o relatório do dia em português: o que andou, o que travou, quanto custou. Sinalize em alertas o que fugiu do normal comparando com o caderno." Agenda `0 7 * * *`, `teto_execucao` US$ 0,10.
3. **Revisor do perfil / instruções de um projeto** (leitor `local`): `perfil_leitura: "local"`, `pastas_leitura: ["/Users/<dono>/Projetos/Exemplo/<projeto>"]`. Instruções: "Leia o CLAUDE.md, a agenda e os documentos de planejamento da pasta, aponte contradições entre eles e o que mudou desde o cursor." Sem script; teto da execução US$ 0,15 e teto do mês US$ 2. Só lê a pasta indicada; segredos e dados do Podium estão fora do alcance mesmo que a pasta os contenha.
4. **Relatório do sistema X por script + analista**: o script consulta a API/health do sistema X e imprime métricas; o analista compara com o caderno (valores de ontem) e destaca variações. Teto por execução baixo (US$ 0,05) e teto do mês do funcionário (US$ 2).
