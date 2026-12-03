# Setup do worktree por repositório

Worktree novo nasce pronto: o daemon aplica `.podium/worktree.toml` (versionado na raiz do repositório) logo depois de criar o worktree e antes de abrir o agente. Sem o arquivo, nada muda.

```toml
copiar   = [".env.testing", "vendor"]   # copia do repo para o worktree
ligar    = ["node_modules"]             # symlink no worktree apontando para o repo
preparar = "composer install"           # roda no worktree (sh -c), timeout de 5 min
```

Regras:
- Caminhos só relativos à raiz do repo; absoluto, `~` e `..` para fora são recusados. Origem que é symlink (ou passa por um) é recusada; symlinks dentro de pastas copiadas são ignorados.
- `copiar` só aceita o que o git ignora (`.gitignore`): arquivo sensível como `.env.testing` só vai se listado e ignorado.
- `preparar`: saída cortada (últimos 2000 caracteres); estourou o tempo, o script é interrompido.
- Falha em qualquer passo não impede a sessão: ela abre com o evento `worktree_setup` na linha do tempo (`data.mensagem`) explicando o que falhou.
- Não há campo novo na API; só o evento novo.

## Conferência de entrega (`[verificacao]`, plano 195)

Quando a executora de um plano chama `reportar_status(concluida=true)` e para, o daemon confere por script (sem LLM) antes de encerrá-la. É diferente da decisora `conferir_entrega` (LLM), que continua; esta roda antes e é determinística. Confere, em ordem:

1. há commit ou diff novo em relação à base (`origin/HEAD`, senão `origin/main`/`main`/`master`); worktree igual à base = devolve;
2. se o relato cita PR: o PR existe e o `headRefOid` dele é o `HEAD` local (falta `git push` = devolve). Se o `gh` não responde, não conta como falta;
3. a seção `## Resultado` do plano foi preenchida (vazia ou só o texto-modelo = devolve);
4. se declarado, o comando rápido do projeto sai com código 0.

```toml
[verificacao]
conferir = true                         # opcional; false desliga a conferência neste repositório (padrão true)
rapido   = "scripts/teste-afetado.sh"   # opcional; comando rápido rodado no worktree
```

- O comando rápido NÃO passa por shell: a linha é separada por espaços e executada direto (`git`, `gh` e o comando vão como argv). Teto de 5 min; estourou, conta como falha. A saída que volta à executora é só o final (400 caracteres).
- Faltou algo: a sessão não é encerrada e a executora recebe uma mensagem `[Podium] Conferência de entrega (devolução N/2)` com o que falta. No máximo **2 devoluções**; na 3ª falha o daemon avisa a orquestradora (aviso de parada longa com o motivo "a conferência de entrega falhou 3 vezes") e mantém a sessão viva para ela decidir. O que faltou fica nos eventos `entrega_devolvida` e `entrega_escalada` da sessão.
- Só vale para executora de plano (sessão com mãe e plano vinculado); sessão avulsa, orquestradora e plano sem arquivo não são conferidos. Sem o arquivo `worktree.toml`, ou com ele inválido, vale o padrão (conferência ligada, sem comando rápido).
- O contador de devoluções vive em memória: reiniciar o daemon o zera (no máximo 2 devoluções a mais).
