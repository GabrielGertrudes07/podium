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
