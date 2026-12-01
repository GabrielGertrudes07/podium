# Atualizar o Podium no Mac

Instalação do zero (pré-requisitos, LaunchAgent, Gatekeeper): `docs/INSTALAR.md` e `scripts/instalar.sh`. Este documento é do **atualizar** (`scripts/instalar-app-mac.sh`), que desde o plano 54 usa a mesma montagem do app (`scripts/lib/instalacao.sh`).

O Podium instalado em `/Applications/Podium.app` não se atualiza sozinho: ele carrega o cliente (`app/dist` e `app/electron/*.cjs`) copiado para dentro do `.app`, e o daemon roda como serviço do usuário (`com.podium.podiumd`) a partir de `~/Library/Application Support/Podium/bin/podiumd`. Depois de mergear uma mudança, rode:

```
scripts/instalar-app-mac.sh
```

O script é idempotente (pode repetir). Ele:

1. compila `bin/podiumd` e `app/dist` (use `SEM_BUILD=1` para só usar o que já está compilado; instala as dependências do app e baixa o Electron se faltar);
2. **remonta o `Podium.app`** a partir de `app/node_modules/electron/dist/Electron.app` (Info.plist próprio sem câmera/Bluetooth e com o microfone só para o ditado por voz do chat (plano 88), ícone `app/build/Podium.icns`, `app/electron/*.cjs` e `app/dist` em `Resources/app`), com o **mesmo `CFBundleIdentifier`** do app instalado (ou `PODIUM_BUNDLE_ID`): se o app já instalado tiver outro identificador, ele é preservado sozinho, para não perder permissões e atalhos. O app anterior fica em `~/Library/Application Support/Podium/backup-app/Podium-app-anterior` (só o último) e a troca é por `mv`, então um app aberto continua funcionando até ser fechado;
3. troca o binário do daemon em `~/Library/Application Support/Podium/bin/podiumd` (cópia assinada ad hoc com identificador `<id do app>.podiumd` + `mv`, nunca sobrescreve o executável em uso) e copia o cliente web;
4. roda `mdimport` no app (o Spotlight indexa `/Applications`; `~/Applications` não, neste Mac) e **só com `--reiniciar-daemon`** reinicia o serviço (`launchctl kickstart -k gui/<uid>/com.podium.podiumd`). Sem a opção o daemon **não** é reiniciado: o script conta as sessões vivas, avisa que elas perderiam o turno em andamento e o daemon novo só vale quando o dono decidir reiniciar (`scripts/instalar-app-mac.sh --reiniciar-daemon`).

O app é atualizado no lugar, sem criar cópia. Se sobrar um `~/Applications/Podium.app` de uma instalação antiga, o script avisa (não apaga): remova-o à mão para não ficar com dois Podium.

Depois, feche e abra o Podium.app para carregar o cliente novo.

## O que o script não faz

- Não toca no LaunchAgent (quem gera e carrega o LaunchAgent é `scripts/instalar.sh`).
- Não apaga nada em `~/Library/Application Support/Podium`: lá ficam o token e o banco (SQLite). Se a pasta não existir, o script para em vez de criá-la.
- Reiniciar o serviço encerra as sessões que o daemon mantém abertas; rode quando não houver trabalho importante em andamento.

## Conferir

```
curl -s -o /dev/null -w '%{http_code} %{time_total}s\n' \
  -H "Authorization: Bearer $(cat "$HOME/Library/Application Support/Podium/token")" \
  http://127.0.0.1:7420/v1/cost/summary?days=30
```

Esperado: `200` em menos de 2 s (se ainda estiver importando o histórico, a resposta vem parcial com `"importing": true`).

Variáveis (só para teste): `PODIUM_APP` (caminho do `.app`; o padrão é `/Applications/Podium.app`) e `PODIUM_DADOS` (pasta de dados).

## Smoke pós-merge (plano 93)
Depois de instalar sem reiniciar, `scripts/smoke-pos-merge.sh` sobe o binário instalado (`<dados>/bin/podiumd`; `PODIUM_BIN=` troca) em modo `--fake`, em porta livre e pasta de dados **temporária** (nunca a pasta real nem o daemon real), e imprime OK/FALHA para: `GET /healthz` e versão, `GET /v1/status`, `POST /v1/daemon/restart` (409 sem versão nova), e uma sessão de chat fake criada e encerrada. Sai com 0 só se tudo estiver OK. A integradora o roda no fim da rodada, com o binário que o preflight compilou (`PODIUM_BIN=$PWD/bin/podiumd`).

## Só o cliente (`--so-cliente`, plano 78)

`scripts/instalar-app-mac.sh --so-cliente` é o que a **via rápida** do daemon roda depois de mergear um PR só de `app/src`. Compila só o cliente (`pnpm install` + `pnpm build`; `SEM_BUILD=1` usa o `app/dist` que já existe), troca `Contents/Resources/app/dist` do app instalado, reassina o bundle com o **mesmo** id e atualiza o cliente web (PWA). **Não** copia o daemon, **não** remonta o app, **não** copia `app/electron/*.cjs`, **não** toca no launchd: o app mostra "Atualizar agora" (plano 77) e o daemon segue como está. Mudança em `app/electron/`, no daemon ou em dependência continua exigindo a instalação completa. Não combina com `--reiniciar-daemon` (sai com erro). O teste é o passo 5 de `scripts/testar-instalar.sh`.
