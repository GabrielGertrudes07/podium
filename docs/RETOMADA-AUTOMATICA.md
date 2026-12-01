# Retomada automática após erro de API (plano 42)

Quando o turno de uma sessão do Claude acaba por **erro de API** (instabilidade, rede), o daemon manda `continue` sozinho, com recuo e limite. Antes disso a sessão ficava parada até o dono perceber (o vigia antigo, `vigia-sessao.sh`, estava morto).

## Detecção (só por evento, nunca pela tela)
O Claude chama o hook **`StopFailure`** quando o turno termina por erro de API (no lugar do `Stop`). O payload traz `error` (`rate_limit`, `authentication_failed`, `billing_error`, `invalid_request`, `server_error`, `max_output_tokens`, `unknown`), `error_details` (texto) e `last_assistant_message`; o esquema foi lido no binário do Claude 2.1.332. `hook.Translate` entrega `status.Event{Kind: Stop, Err, ErrDetail}`; o fim normal e o Esc chegam como `Stop` **sem** `Err` e nunca retomam.

Exemplos reais (transcripts `.jsonl` em `<config da conta>/projects`, só leitura; a linha tem `isApiErrorMessage:true`, `error` e `apiError`; amostra de 29/11/2026):

| `error` | `apiError` | texto | conta na amostra | decisão |
|---|---|---|---|---|
| `server_error` | `computer_slept` | `API Error: Your computer went to sleep mid-response…` | 60 | retoma |
| `server_error` | `connection_failed` | `API Error: Connection lost mid-response…` | 48 | retoma |
| `server_error` | `connection_failed` | `API Error: Can't reach the API server — check your internet or DNS (ENOTFOUND)` | 12 | retoma |
| `server_error` | `stream_idle_timeout` | `API Error: The response stopped arriving…` | 6 | retoma |
| `rate_limit` | `usage_limit_reached` | `You've hit your 5-hour limit · resets 7:50am…` / `…weekly limit…` | 240+ | **não retoma**: só avisa |
| `authentication_failed` | — | `Not logged in · Please run /login` | 6 | não retoma |

Classificação (`classificarErroDeAPI`): `server_error` = instabilidade; `rate_limit` = cota; `unknown` só conta como instabilidade se o texto citar 500/502/503/504/529, overloaded, timeout, conexão/DNS…, e como cota se citar 429/limit; o resto (login, cobrança, pedido inválido, limite de saída) = definitivo, um `continue` não resolve.

## Ação
1. O `apply` vê o `Stop` com erro, grava o evento `api_error` (fica no histórico) e decide o motivo da parada: `erro_api` (instabilidade, recuando), `limite_conta`, `erro_api_definitivo` ou `limite_retomadas`.
2. Instabilidade com a chave ligada e limite livre: arma **um** timer por processo (30 s, 2 min, 5 min conforme as retomadas já feitas na hora).
3. Quando o timer dispara, reconfere: processo vivo, sessão ainda `parada`, nenhum evento de atividade desde a falha (prompt, input, ferramenta, aprovação), **nenhuma tecla no PTY** desde o armamento (`Process.LastWrite`: pega o dono digitando no terminal sem dar Enter) e chave ainda ligada. Só então grava `auto_resume` (n, max, erro) **antes** de enviar e manda `continue` pelo mesmo caminho do `Input`.
4. Limite: o mesmo contador do plano 18 (`session_event` `auto_resume`, 3 por hora por sessão), compartilhado com a retomada do reinício. Estourou: não envia, motivo `limite_retomadas`, evento `auto_resume_limit`, a sessão fica `parada` para o dono (o aviso de parada/precisa de você já existente cobre).

## Idempotência e reinício
- Evento repetido: o mesmo `StopFailure` com a sessão já `parada` não muda o status e não arma de novo (e `armarRetomada` recusa um segundo timer).
- Reinício do daemon no meio do recuo: o timer em memória some, mas o motivo `erro_api` está no banco; `RestoreOnStart` rearma o recuo do zero (a sessão parada não recebe a mensagem do plano 18). O limite de 3 por hora vale igual.
- `Shutdown`, encerramento e a chave desligada cancelam os timers.

## Visibilidade e chave
- SSE `session.auto_resume` `{session_id, n, max, error, message}`; o app mostra o selo "Retomada automática n/3 após erro de API (…)" no cabeçalho da sessão (some após 1 h) e o motivo da parada no tooltip do status.
- Chave **global** "Retomada automática" no cabeçalho do app (padrão ligada), `GET`/`PUT /v1/auto-resume`, salva na tabela `meta` (`retomada_auto`, sem migration). Desligada: detecta e registra `api_error`, mas não envia nada. Escolhi global (a mais simples); por sessão fica para quando houver pedido.

## Testes
`daemon/internal/session/autoretomada_test.go` (cada erro retoma; cota/login/cobrança/pedido inválido/unknown sem sinal não; Esc e fim normal não; dono digitou no recuo cancela, por prompt e por tecla no PTY; limite; laço de 3; evento duplicado; chave desligada, antes e durante o recuo; reinício no meio do recuo; encerrar no meio; SSE e histórico), `hook_test.go` (payload do `StopFailure`), `autoretomada_http_test.go`, contrato em `fake/contract_test.go`; app: `retomada.test.ts`, `RetomadaToggle.test.tsx`, `CabecalhoSessao.test.tsx`.
