# Podium no celular (PWA) — passo a passo do dono

O Podium no Android é um **PWA**: o mesmo app, aberto no Chrome e instalado na tela inicial, falando com o `podiumd` do seu Mac **pelo Tailscale**. Nada fica aberto na internet e nenhum serviço de terceiro guarda suas sessões.

> O plano 09 entrega o **PWA instalado**; o plano 48 acrescenta o **APK** (Trusted Web Activity com Bubblewrap, apontando para este mesmo endereço, sem reescrever o app): veja "Instalar o APK" abaixo.

## Como funciona (resumo)

- O daemon continua em `127.0.0.1:7420` (nunca em `0.0.0.0`). O acesso de fora é o **`tailscale serve`**, que entrega HTTPS do seu nome MagicDNS (`<mac>.<tailnet>.ts.net`) só para os aparelhos da sua tailnet.
- Cada celular tem **o próprio token** (guardado só no navegador dele). O token do Mac continua só no Mac. Revogar um aparelho derruba o acesso dele na hora.
- Pareamento por **link/QR de uso único** (vale 5 minutos). Quem não está na sua tailnet nem chega ao endereço.
- O daemon só aceita pedidos cujo `Host` esteja na lista `PODIUM_ALLOWED_HOSTS` (protege contra DNS rebinding).
- Avisos (Web Push) saem do daemon com **texto fixo** ("Precisa de você", "Sessão terminou"): o aviso nunca carrega comando, caminho ou trecho de conversa.

## O que fazer (uma vez)

1. **Tailscale no Mac e no celular**, os dois logados na mesma conta. Descubra o nome do Mac: `tailscale status` (ex.: `meu-mac.tail1234.ts.net`). No painel do Tailscale, confirme que **HTTPS Certificates** está ligado (DNS → Enable HTTPS).
2. **Publicar o daemon só na tailnet** (não mexe no daemon, só o proxy do Tailscale):
   ```
   tailscale serve --bg --https=443 http://127.0.0.1:7420
   ```
   Para desfazer: `tailscale serve --https=443 off`.
3. **Liberar o nome e o link** nas variáveis do daemon (o serviço `launchd` do Podium):
   ```
   PODIUM_ALLOWED_HOSTS=meu-mac.tail1234.ts.net
   PODIUM_PUBLIC_URL=https://meu-mac.tail1234.ts.net
   ```
   (`PODIUM_WEB_DIR` é opcional: o padrão é `<pasta de dados>/web`.)
4. **Copiar o cliente web**: `scripts/instalar-app-mac.sh` já copia o build para `~/Library/Application Support/Podium/web`.
5. **Reiniciar o daemon uma vez** para ele ler as variáveis e a pasta `web`: `scripts/instalar-app-mac.sh --reiniciar-daemon`. **Decisão sua:** reiniciar mata os `claude`/`codex` das sessões vivas (elas voltam com resume). Faça com as sessões paradas. As próximas atualizações do app web só precisam do `instalar-app-mac.sh` (sem reinício).
6. No **app do Mac**, abra **Dispositivos** (ícone de celular no cabeçalho), dê um nome ("Pixel") e toque em **Gerar QR e link**.
7. No **celular** (Tailscale ligado), leia o QR ou abra o link no Chrome e toque em **Parear este dispositivo**. O código vale uma vez e 5 minutos.
8. No Chrome: menu ⋮ → **Instalar app** (ou **Adicionar à tela inicial**). O Podium vira um ícone.
9. Em **Aparelho** (aba de baixo) toque **Ligar avisos** e aceite a permissão. Só com o seu toque o navegador pede isso.

## Instalar o APK (plano 48)

O APK é só uma casca (Trusted Web Activity) que abre a PWA acima em tela cheia, sem barra do Chrome. Ele **não** funciona sozinho: precisa do mesmo caminho do PWA (Tailscale + `tailscale serve` + daemon reiniciado). Pacote `com.podium.app`, origem fixa: `PODIUM_APK_ORIGEM` ou, sem ela, o nome do Mac lido de `tailscale status --json` (sem nenhum dos dois o script para).

1. **Gerar** (no Mac, quando o código ou o nome do Mac mudar): `scripts/gerar-apk.sh`. A primeira vez demora (o Bubblewrap baixa o próprio JDK 17 e o Android SDK em `~/.bubblewrap`, sem mexer no sistema); depois leva poucos minutos. Na primeira vez, rode com `PODIUM_APK_CRIAR_CHAVE=1`: cria a chave de assinatura em `~/.config/podium/android/podium-android.keystore` (ou em `PODIUM_APK_CREDENCIAIS`); sem a variável e sem chave existente o script para, porque um APK com chave nova não atualiza o instalado (+ `.env` com as senhas): **faça backup dela**; sem a mesma chave, um APK novo não atualiza o instalado (teria de desinstalar). Saída: `~/Downloads/Podium.apk` e `<dados>/assetlinks.json`. Outro nome de Mac: `PODIUM_APK_ORIGEM=https://outro.ts.net scripts/gerar-apk.sh`.
2. **Reiniciar o daemon uma vez** (decisão sua, com as sessões paradas: mata os `claude`/`codex` vivos) para ele servir `/.well-known/assetlinks.json`. Sem isso o app abre **com a barra de endereço** (funciona, só é feio). Confira: `curl -s https://<seu-mac>.ts.net/.well-known/assetlinks.json` deve devolver o JSON com o pacote e o SHA-256.
3. **Passar o arquivo para o celular**: AirDrop não existe no Android; use um cabo (Transferência de arquivos), `adb install ~/Downloads/Podium.apk` ou mande por um canal seu (Drive, Telegram "Salvos"). O arquivo não tem segredo (a chave de assinatura fica só no Mac), mas não o publique: ele só abre o seu endereço.
4. **Permitir a instalação**: ao tocar no `Podium.apk`, o Android pede para liberar "Instalar apps desconhecidos" para o app que abriu o arquivo (Arquivos, Chrome...). Libere só para ele e instale.
5. **Tailscale no Android**: instale o app Tailscale, entre **na mesma conta** do Mac e deixe ligado (VPN ativa). Sem isso o endereço não abre.
6. **`tailscale serve` ligado no Mac** (passo 2 de "O que fazer"); se não estiver, `tailscale serve --bg --https=443 http://127.0.0.1:7420`. Nunca `funnel`.
7. **Abrir o Podium** pelo ícone novo. Se aparecer a barra de endereço, o passo 2 (reinício do daemon) ainda não foi feito ou o nome do Mac mudou.
8. **Parear**: no app do Mac, Dispositivos → nome → **Gerar QR e link**; no celular, leia o QR com a câmera (abre no Chrome) ou cole o link no navegador, toque em **Parear este dispositivo** (o token fica no armazenamento do navegador do Chrome, que o app compartilha). Depois, em Aparelho → **Ligar avisos**.

Problemas comuns: "Não consegui falar com o Mac" = Tailscale desligado no celular ou `tailscale serve` parado; "app não instalado" por conflito = há outra versão assinada com outra chave (desinstale e instale de novo); o link de pareamento abre no Chrome e não no app = normal na primeira vez, abra o app e toque em "Parear" colando o link.

## Dia a dia

- **Sessões**: as que precisam de você aparecem primeiro. Toque para ver a conversa e mandar uma mensagem.
- **Botões do aviso (Aprovar/Recusar)**: só valem para risco baixo/médio e o aviso só confirma "Aprovado" ou "Recusado" quando o daemon aplicou a decisão. Se o Mac já tratou o pedido (terminal assumiu, outro aparelho decidiu de outro jeito) ou o toque falhou, o aviso diz "Não deu para decidir daqui: abra o Podium" e abre o app no item: nada foi enviado ao agente.
- **Fila**: aprovar ou negar. Aprovar algo de **risco alto** pede um segundo toque. Pergunta (não aprovação) só se responde no terminal da sessão.
- **Sem conexão**: o app avisa e mostra o último estado; não finge fila nem envia nada.
- **Revogar** um celular (perdido, trocado): app do Mac → Dispositivos → Revogar → confirmar. Vale na hora.
- **Esquecer** neste celular: Aparelho → Esquecer este dispositivo (só apaga o acesso guardado no celular; para cortar o acesso de verdade, revogue no Mac).

## Quando algo não abre

| Sintoma | Causa provável | O que fazer |
|---|---|---|
| "Não consegui falar com o Mac" | Tailscale desligado no celular ou `tailscale serve` parado | Ligue o Tailscale; no Mac `tailscale serve status` |
| "Este endereço não está liberado" (421) | Nome fora de `PODIUM_ALLOWED_HOSTS` | Confira o nome exato em `tailscale status` |
| "Código já usado ou venceu" (410) | Passou de 5 min ou já foi usado | Gere outro em Dispositivos |
| "Tentativas demais" (429) | Mais de 5 tentativas por minuto | Espere 1 minuto |
| Link de pareamento com `127.0.0.1` | `PODIUM_PUBLIC_URL` não configurada | Passo 3 |
| Sem opção de notificações | Chrome sem instalar o app, ou HTTP puro | Passo 8; use sempre o endereço `https://` |
| Avisos bloqueados | Permissão negada | Android → Apps → Chrome → Notificações |

## O que NÃO fazer

- **Não use `tailscale funnel`**: ele abre o Podium para a internet inteira. Aqui só `tailscale serve`.
- Não mude o daemon para ouvir em `0.0.0.0` nem exponha a porta 7420 no roteador.
- Não compartilhe o link/QR de pareamento (quem abrir primeiro pareia) nem o token do Mac.
- Não cole o token do Mac no celular: use sempre o pareamento.
- Não reinicie o daemon com sessões em andamento sem decidir isso conscientemente.

## Para quem mantém o código

- Contrato: `docs/API.md` (`/v1/devices`, `/v1/pair`, `/v1/push/*`). Banco: migration `0900_dispositivos` (só o hash do token, nunca o token).
- APK: `scripts/gerar-apk.sh` (Bubblewrap `@bubblewrap/cli` fixado em 1.28.0 via `npx`; projeto gerado em `android/`, ignorado pelo git; trava `/tmp/podium-pesado.lock`). Rota pública `GET /.well-known/assetlinks.json` na borda (`daemon/internal/remoto/borda.go`, teste `TestAssetLinks`), lê `<dados>/assetlinks.json`.
- Borda: `daemon/internal/remoto` (Host, tokens, pareamento, limite) e `daemon/internal/push` (Web Push RFC 8291/8292).
- Cliente: `app/src/components/MobileShell.tsx` (layout do celular), `PairScreen.tsx`, `DispositivosDialog.tsx`; service worker em `app/public/sw.js` (guarda só o casco; nada de `/v1`).
- Push real (celular de verdade) depende de um Android pareado: veja o "Resultado" do plano 09.
