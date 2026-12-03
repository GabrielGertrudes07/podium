// Package session gerencia as sessões de agente: processo em PTY, status por evento, persistência
// e reinício com resume. Não conhece HTTP; a API usa o Manager.
package session

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/artifact"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
	"github.com/GabrielGertrudes07/podium/daemon/internal/git"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Erros de domínio; a API os traduz para o envelope do contrato.
var (
	ErrNotFound       = store.ErrNotFound
	ErrEnded          = errors.New("sessão encerrada")
	ErrNotEnded       = store.ErrNotEnded
	ErrActiveChildren = errors.New("há sessões filhas ainda ativas")
	ErrIdemConflict   = store.ErrIdemConflict
	ErrBusy           = errors.New("a sessão está no meio de um turno")
)

// InvalidError é entrada inválida (400).
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

// RateLimitedError é cota esgotada (429).
type RateLimitedError struct {
	RetryAfter int
	Msg        string
}

func (e *RateLimitedError) Error() string { return e.Msg }

// Spec descreve o que o Launcher deve montar.
type Spec struct {
	Session store.Session
	Resume  bool   // true: continuar a conversa existente (--resume / codex resume)
	Prompt  string // primeiro prompt, só na criação
	// ForkFrom (plano 41, só Claude, só na criação): caminho do arquivo de sessão da conversa de origem; o launcher monta
	// `--resume <caminho> --fork-session --session-id <id da sessão>` e a conversa nova nasce com o histórico da origem.
	ForkFrom string
}

// Launcher traduz uma sessão no comando do agente. O real fala com claude/codex; os testes usam sh.
type Launcher interface {
	Command(Spec) (Command, error)
}

// Options configura o Manager.
type Options struct {
	Launcher     Launcher
	CheckAccount func(account, agent string) error // nil = aceita qualquer conta não vazia
	// ResolverConta (plano 258, opcional): troca o nome de exibição da conta pelo id antes de validar e gravar; nil = só o id vale.
	ResolverConta func(conta string) string
	ContaLivre    ContaLivre             // plano 108 (opcional): conta elegível para continuar após a cota acabar; nil = não troca
	ContaNome     func(id string) string // plano 108 (opcional): nome de exibição da conta
	// ReaberturaConta (plano 144, opcional): quando a janela de cota da conta reabre (ok=false: horário desconhecido, nada é agendado).
	ReaberturaConta func(ctx context.Context, account string) (time.Time, bool)
	// Relogio (plano 144, opcional): o "agora" do agendamento da retomada por cota (testes); nil = time.Now.
	Relogio func() time.Time
	// FolgaReabertura (plano 144): espera depois do horário de reabertura antes do "continue" (padrão 90 s).
	FolgaReabertura time.Duration
	RingSize        int           // bytes de scrollback por sessão (padrão 256 KiB)
	Cols, Rows      uint16        // tamanho inicial do terminal (padrão 120x32)
	PendingAfter    time.Duration // quanto esperar a confirmação do agente após um input (padrão 10 s)
	EnterDelay      time.Duration // pausa entre o texto e o Enter (padrão 120 ms)
	StopGrace       time.Duration // SIGTERM → SIGKILL (padrão 3 s)
	// ChatFimGrace (plano 19): quanto esperar o hook Stop depois do `result` do stream-json antes de o daemon encerrar o turno do chat
	// sozinho (padrão 4 s). O hook é a fonte principal (traz o erro de API); o result cobre o hook que não chega.
	ChatFimGrace time.Duration
	// Follow, se definido, segue o arquivo de sessão do agente (Codex) e entrega eventos de status.
	// Roda em goroutine até ctx acabar (fim do processo). setID grava o id da conversa descoberto.
	Follow func(ctx context.Context, x store.Session, since time.Time, resume bool, emit func(status.Event), setID func(string))
	// OnLink, se definido, é chamado quando a ligação sessão ↔ conversa do agente nasce ou muda
	// (criar, id do Codex descoberto, renomear, retomar). Alimenta o custo; não pode bloquear.
	OnLink func(x store.Session)
	// OnEnded, se definido, é chamado quando uma sessão passa a encerrada (fila: pendentes viram negados).
	OnEnded func(id string)
	// OnGatilho (plano 91.10), se definido, avisa o ciclo de um evento de sessão que pode pedir uma decisora: "bloqueio" (pedido que
	// a política não resolveu e sobrou para a mãe ou o dono) e "orcamento" (orçamento da sessão esgotado). Não pode bloquear.
	OnGatilho func(ctx context.Context, gatilho, sessionID, texto string)
	// OnRevoke, se definido, é chamado quando a sessão termina ou deixa de ser orquestradora:
	// o token de escopo dela deixa de valer (plano 04). Não pode bloquear.
	OnRevoke func(id string)
	// Transcript, se definido, devolve o caminho do arquivo de sessão do agente (Claude) da conversa,
	// ou "" se não houver. Alimenta o `ler` da orquestradora com a conversa, não com a repintura da tela.
	Transcript func(x store.Session) string
	// PrecoSubagente (plano 151) calcula o US$ do uso de um modelo para a leitura do subagente; nil = custo 0.
	PrecoSubagente func(model string, in, out, cacheRead, w5, w1 int64) (float64, bool)
	// Pergunta lateral (plano 153): binário do claude por conta e limites (0 = padrão de lateral.go).
	LateralBin                              LateralBin
	LateralMaxUSD, LateralTetoEstimativaUSD float64
	LateralTimeout                          time.Duration
	// MaxChildren: executoras vivas por orquestradora (padrão 8). MaxDepth: profundidade máxima da
	// árvore, raiz = 0 (padrão 2).
	MaxChildren int
	MaxDepth    int
	// StallAfter (plano 21): quanto tempo uma filha pode ficar parada, sem reportar concluida, antes de a mãe
	// receber um child_stalled (padrão 10 min).
	StallAfter time.Duration
	// BgStallAfter (plano 62): quanto uma sessão pode ficar "esperando segundo plano" antes de a mãe receber um
	// child_stalled com esse motivo, uma vez (padrão 45 min).
	BgStallAfter time.Duration
	// ConcluirGrace (plano 29): quanto a filha que reportou concluida=true e parou espera antes de o daemon
	// encerrá-la (o relatório final precisa aparecer; padrão 20 s).
	ConcluirGrace time.Duration
	// PrazoHandover (plano 91.5): quanto a orquestradora tem, depois da ordem de gravar o handover, antes de o daemon gerar um mínimo
	// (padrão 15 min).
	PrazoCompact  time.Duration // plano 133: prazo do /compact reduzir o contexto antes de cair na rotação (0 = PrazoCompactPadrao)
	PrazoHandover time.Duration
	// Automacao (plano 91.2, opcional): motor das ações automáticas. nil = faz a ação sem perguntar (testes).
	Automacao Automacao
	// PRState (plano 91.2, opcional): o PR da branch da pasta (gh). nil e Git != nil = Git.PRState. Sem nenhum dos dois, o
	// encerramento por "PR aberto" nunca confirma o PR e portanto nunca encerra.
	PRState func(ctx context.Context, dir string) (*git.PRInfo, error)
	// Plano 195 (conferência de entrega ao concluir; todos opcionais). ResultadoPlano diz se o "Resultado" do plano da executora foi preenchido
	// (aplica=false: não é executora de plano ou não deu para ler; nil = a conferência inteira fica desligada); EntregaRodar roda git, gh e o
	// comando rápido (nil = exec real, sem shell); EntregaEnviar devolve a mensagem à executora (nil = Input); EntregaTimeout é o teto do
	// comando rápido (0 = 5 min).
	ResultadoPlano func(ctx context.Context, id string) (preenchido, aplica bool)
	EntregaRodar   ciclo.Rodar
	EntregaEnviar  func(ctx context.Context, id, texto string) error
	EntregaTimeout time.Duration
	// PRTimeout: prazo da confirmação do PR com o gh (padrão 8 s).
	PRTimeout time.Duration
	// Coordenar (plano 91.2, opcional): acrescenta uma linha ao COORDENACAO.md do esforço da sessão (esforco = slug, "" = sem esforço).
	Coordenar func(ctx context.Context, sessionID, esforco, linha string) error
	// Ciclo (plano 59B, opcional): papel do ciclo do esforço ao criar a sessão (valida, preenche padrões e vincula).
	Ciclo Ciclo
	// PastaEstado (plano 59B, opcional): pasta onde o handover/estado da sessão fica (a do esforço, para sessões do ciclo).
	// "" ou nil = a pasta de sempre.
	PastaEstado func(ctx context.Context, x store.Session) string
	// Plano 29, aviso na mãe: PushDebounce junta eventos próximos numa linha só (padrão 20 s); PushMinGap é o
	// intervalo mínimo entre dois avisos da MESMA filha no MESMO estado (padrão 60 s, quebra o laço
	// mãe↔filha); PushCapHour é o teto de avisos por mãe por hora (padrão 30). PushHint devolve o comando que a
	// mãe roda para ler os avisos sem as ferramentas MCP; nil = só a rota da API.
	PushDebounce time.Duration // plano 104: janela do lote de avisos (padrão 90 s; meta aviso_janela_s)
	PushUrgente  time.Duration // planos 104/17: espera dos avisos imediatos (concluída, permissão, erro/limite; padrão 1 s; meta aviso_urgente_s)
	PushMinGap   time.Duration
	PushCapHour  int
	PushHint     func(maeID string) string
	// Plano 28: mãe "presa em ativa" (o hook Stop não chegou: socket morto, daemon velho). Aviso pendente há AvisoPresaApos (padrão 2 min)
	// com a mãe ativa e sem saída nova por esse mesmo tempo é entregue assim mesmo; AvisoPresaChecagem (padrão 30 s) é de quanto em
	// quanto tempo o daemon reconfere uma mãe ativa com aviso na fila.
	AvisoPresaApos     time.Duration
	AvisoPresaChecagem time.Duration
	// HooksVivos (plano 33) diz se o canal de hooks atende. Falso: o estado das sessões é desconhecido e o daemon NÃO digita nada no
	// terminal da mãe (o aviso fica retido). nil = sempre vivo.
	HooksVivos func() bool
	// PerguntaTurnoMax (plano 97): quanto o aviso de pergunta de executora espera a mãe ter um turno antes de ser retirado (a pergunta
	// fica só com o dono, no cartão da executora); padrão 10 min.
	PerguntaTurnoMax time.Duration
	// Conectores (plano 25, opcional): descoberta de conectores MCP, login e skills. Zero = as rotas respondem 501 e o launcher não restringe.
	Conectores ConectoresOpt
	// Git e Worktrees (plano 08, opcionais): estado de git/PR por sessão e worktree por sessão (`worktree:true`).
	Git       *git.Service
	Worktrees *git.Store
	// Home é o limite de `create_folder` (plano 13); vazio = home do usuário. Só testes mudam.
	Home string
	// Summarizer e Series (plano 07, opcionais): resumo por agente do Renovar e série de custo da linha do
	// tempo. Sem Summarizer o Renovar usa sempre o resumo mecânico; sem Series o custo acumulado fica em 0.
	Summarizer Summarizer
	Series     func(ctx context.Context, root string, until time.Time) ([]CostPoint, error)
	// RecuoRetomada (plano 42): esperas antes da retomada automática após erro de API (1ª, 2ª, 3ª; a última vale
	// para as seguintes). Padrão 30 s, 2 min, 5 min; só os testes mudam.
	RecuoRetomada []time.Duration
	// MoverEspera e MoverPoll (plano 52): prazo (padrão 60 s) e passo da espera de a sessão parar depois do Esc.
	MoverEspera time.Duration
	MoverPoll   time.Duration
	// Plano 57 (G): o prompt inicial é entregue pelo PTY, não pelo argv. PromptReady é o prazo para o agente ficar pronto
	// (padrão 30 s; passou, entrega assim mesmo); PromptSettle, a pausa depois do SessionStart do Claude (padrão 500 ms);
	// PromptQuiet, quanto a saída do terminal precisa ficar parada para valer "pronto" (Claude: depois do SessionStart; Codex: sozinho; padrão 1,5 s).
	PromptReady  time.Duration
	PromptSettle time.Duration
	PromptQuiet  time.Duration
	// PermissionGrace (plano 57): depois de um pedido de permissão de executora, quanto esperar a fila registrar o item antes de
	// concluir que o diálogo é nativo (não passa pela fila); padrão 2 s. TemPedidoNaFila diz se a sessão teve algum item na
	// fila; sem ela a detecção de diálogo nativo fica desligada.
	PermissionGrace time.Duration
	TemPedidoNaFila func(sessionID string, desde time.Time) bool
	// DecidirFila (plano 92) decide um item da fila em nome do daemon (política da mãe): id, decisão (api.Decisao*), decided_by e nota.
	DecidirFila func(ctx context.Context, id, decision, by, note string) error
	// PedirVirar (plano 71) cria o pedido ao dono de virar orquestradora (item virar_orquestradora da fila). nil = a sessão não consegue pedir.
	PedirVirar func(ctx context.Context, sessionID, motivo string) (api.QueueItem, bool, error)
	// Plano 109 (vigia de CI): GH roda o gh (nil = gh real; borda dos testes), CITimeout é o prazo de cada chamada (padrão 30 s),
	// CIRecuos os primeiros intervalos (padrão 2, 5, 15 min), CIPeriodo o intervalo depois deles (30 min) e CIJanela quanto tempo
	// vigiar (24 h). PedirReaberturaCI cria o cartão "CI falhou: reabrir?" na mãe (nil = executora encerrada não é avisada).
	PRComentarios     bool // plano 145: o vigia também leva comentários de revisão novos à executora (e não para no CI verde)
	PRVigias          bool // liga o vigia de CI e a revisão automática (ganchos de PR reportado)
	GH                git.Runner
	CITimeout         time.Duration
	CIRecuos          []time.Duration
	CIPeriodo         time.Duration
	CIJanela          time.Duration
	PedirReaberturaCI func(ctx context.Context, mae, comando, chave string) (api.QueueItem, bool, error)
	// Plano 112 (revisão automática do PR): teto em US$ por revisão (padrão 0,50), prazo total (10 min) e intervalo de leitura (2 s).
	RevisaoTetoUSD float64
	RevisaoPrazo   time.Duration
	RevisaoPoll    time.Duration
	// PedirPastaExterna (plano 99) cria o pedido ao dono de aprovar um repositório fora da pasta da orquestradora (item pasta_externa da
	// fila; root = raiz canônica). nil = não há como pedir e a pasta externa é recusada.
	PedirPastaExterna func(ctx context.Context, sessionID, root string) (api.QueueItem, bool, error)
	// AprovacaoPendente diz se a sessão tem pedido de aprovação pendente na fila (o Guard recusa o input da mãe nela).
	AprovacaoPendente func(sessionID string) bool
	// PromptRetry, quanto esperar o agente confirmar o prompt inicial antes de reforçar (só o Enter e depois colar de novo); padrão 6 s.
	PromptRetry time.Duration
	// Plano 68: entrega confirmada do aviso à mãe. AvisoConfirma é a 1ª espera pelo hook UserPromptSubmit antes de reforçar só com o
	// Enter (dobra a cada reforço); padrão 6 s. AvisoReforcos é o máximo de Enter extras (padrão 3; nunca recola o texto).
	// AvisoDonoQuieto: o aviso espera o dono ficar tanto tempo sem digitar na mãe (não mistura com o campo dele); padrão 5 s.
	AvisoConfirma   time.Duration
	AvisoReforcos   int
	AvisoDonoQuieto time.Duration
	// AvisoRecuoBase (plano 54): o aviso cuja digitação falhou volta ao lote e tenta de novo depois de AvisoRecuoBase, 2x, 4x... até 30x; padrão 1 min.
	AvisoRecuoBase time.Duration
	// ChatEnabled (plano 67a): o daemon aceita sessões em modo chat (ligado por padrão desde o 67c; PODIUM_CHAT=0 desliga). Desligado,
	// criar ou trocar para mode "chat" dá 424 chat_unsupported.
	ChatEnabled bool
	// ModeloValido (plano 88): diz se o modelo existe no catálogo do agente (tabela de preços). nil = só exige modelo não vazio.
	ModeloValido func(model, agent string) bool
	// ModelosDoAgente (plano 103): ids do catálogo do agente, para o erro de modelo inválido listar as opções. nil = sem lista.
	ModelosDoAgente func(agent string) []string
	// EsforcosDoModelo (plano 14): os esforços que o modelo aceita no catálogo; ok=false = modelo fora do catálogo (só exige nível conhecido).
	EsforcosDoModelo func(model, agent string) (lista []string, ok bool)
	// ChatPadrao (plano 67c, Q5): sessão NOVA de Claude sem `mode` nasce em chat (manuais, orquestradoras e filhas do criar_sessao).
	// A função diz se dá agora (nil = não: o padrão segue terminal; erro = o claude instalado não tem o protocolo, e a sessão
	// nova abre em terminal com a causa no log). Só vale com ChatEnabled; `mode: "terminal"` explícito continua valendo e as
	// sessões que já existem não mudam de modo.
	ChatPadrao func() error
	// ChatCheck confere, antes de subir uma sessão em modo chat, se o agente (caminho do binário) tem o protocolo que o chat precisa
	// (ClaudeChatCheck); erro *ChatUnsupportedError. ChatAsker abre os pedidos do chat na fila "Precisa de você" (queue.Service).
	ChatCheck func(path string) error
	ChatAsker ChatAsker
	// AvisoDonoMax: com texto do dono parado no campo sem Enter por tanto tempo (padrão 2 min), o aviso é abandonado (não cola por
	// cima; os eventos seguem em child-events/esperar_filhas) e o motivo vai para o log.
	AvisoDonoMax time.Duration
}

type live struct {
	proc  Runner
	state status.State
	wmu   sync.Mutex // serializa texto+Enter de inputs concorrentes
	amu   sync.Mutex // serializa apply inteiro (calcular, gravar, publicar): ordem do banco = ordem da memória
	timer *time.Timer
	// guarded: processo lançado ao virar orquestradora. Se morrer logo (antes de earlyExit), a sessão
	// volta ao estado anterior em vez de ser encerrada sem aviso.
	guarded bool
	started time.Time
	// restored: processo relançado pelo reinício do daemon (plano 18); a parada que isso causa leva o motivo
	// "daemon_reiniciou" em vez de ficar sem explicação.
	restored bool
	// quiet: o relançamento do reinício já trouxe mensagem de retomada; a parada passageira que isso causa
	// não vira aviso para a mãe (plano 21), porque a sessão volta a trabalhar em seguida.
	quiet bool
	// mcpPending (plano 33, guardado por Manager.mu): marcada orquestradora no meio de um turno; o MCP só
	// carrega quando a sessão parar (aplicarPendencia).
	mcpPending bool
	// ready fecha no SessionStart do agente (plano 57): a TUI está de pé e o prompt inicial pode ser colado.
	ready     chan struct{}
	readyOnce sync.Once
	// atividade e retry (plano 42, guardados por Manager.mu): atividade conta os eventos que mostram alguém
	// mexendo na sessão; retry é o recuo armado após um erro de API. Mexeu na sessão = recuo cancelado.
	atividade uint64
	// turnoVisto conta os eventos que provam que o agente processou o que o daemon digitou (guardado por Manager.mu): a entrega do
	// prompt inicial confere por ele se o texto entrou de verdade.
	turnoVisto uint64
	// fimVisto (plano 55, guardado por Manager.mu) conta só Stop e UserPrompt: os hooks que decidem o fim de turno do chat.
	fimVisto uint64
	// ultimoHook (plano 33, guardado por Manager.mu): quando chegou o último hook de turno desta sessão (zero = nenhum ainda).
	ultimoHook time.Time
	// promptsVistos conta só os UserPromptSubmit (o texto virou pedido; guardado por Manager.mu): é a prova de entrega do aviso à mãe.
	promptsVistos uint64
	// enviados (plano 53c, guardado por Manager.mu): textos (normalizados) que o DAEMON digitou e ainda não voltaram no hook
	// UserPromptSubmit. Prompt que chega sem estar aqui veio do dono digitando no terminal: é trabalho novo e zera `concluded`.
	enviados []string
	// nativo (plano 57, guardado por Manager.mu): a executora está num diálogo de permissão do Claude Code que não passa pela fila.
	nativo bool
	// mcpMsg: mensagem de retomada entregue quando a pendência de MCP for aplicada (sessão interrompida para virar orquestradora, plano 57).
	mcpMsg string
	retry  *time.Timer
	// cota (plano 144, guardado por Manager.mu): retomada agendada para a reabertura da janela de cota da conta.
	cota *time.Timer
	// bg (plano 62): detector de tarefas de segundo plano pendentes, lido do jsonl da conversa (só Claude).
	// bgParada (guardado por amu): a sessão está parada com motivo "background".
	bg       *bgTracker
	bgParada bool
	// regravar (plano 55, guardado por Manager.mu): o último SetStatus falhou e o banco ficou atrás da memória.
	regravar *regravo
	// resultSemHook (plano 55, guardado por Manager.mu): chat que fechou um turno (`result`) sem nenhum hook nele; zero = não.
	// baseTurno é o turnoVisto na última entrada de input, para saber se algum hook veio depois.
	resultSemHook time.Time
	baseTurno     uint64
}

// regravo é o que o reconciliador precisa para refazer a parte do apply que não chegou ao banco.
type regravo struct{ prev, cause, reason string }

// earlyExit é a janela em que a morte de um processo recém-promovido conta como falha do relançamento.
const earlyExit = 30 * time.Second

// Manager é o dono das sessões vivas.
type Manager struct {
	st   *store.Store
	opt  Options
	mu   sync.Mutex
	live map[string]*live
	// forkArq (plano 72): id da sessão → arquivo de sessão do Claude de que ela nasce (conversa do funcionário que bifurca o `claude -p`). Só em
	// memória: se o daemon reiniciar antes de o claude gravar a conversa própria, a sessão abre sem o histórico (a semente do prompt continua).
	forkArq sync.Map

	// entradaAviso (plano 54): como a linha do aviso entra na mãe; nil = Input. Só os testes trocam (para falhar a digitação).
	entradaAviso func(ctx context.Context, id, text string) error

	artVersoes atomic.Pointer[artifact.Versoes] // plano 67d: conteúdo de cada versão dos artifacts do chat (memória, com teto)

	closing bool

	// suspeitas (plano 55, guardado por recMu): divergências banco × memória vistas na varredura anterior do reconciliador.
	recMu     sync.Mutex
	suspeitas map[string]string

	// listTiming liga o cronômetro por etapa de List (PODIUM_LIST_TIMING=1; lido em New).
	listTiming bool

	// lifeMu serializa o que muda a forma da árvore: criar executora, marcar/desmarcar, encerrar.
	// Sem ele, desmarcar poderia passar enquanto uma filha nasce.
	lifeMu sync.Mutex

	evMu sync.Mutex
	subs map[chan api.Event]struct{}

	ganchosEncerrar []func(id string) // plano 181: expira a autorização de deploy da sessão

	ganchosPR   []func(PRReportado) // plano 109: gancho "PR reportado" (vigia de CI e revisão automática)
	ciMu        sync.Mutex
	ciCtx       context.Context
	ciCancel    context.CancelFunc
	ciAtivos    map[string]bool
	revMu       sync.Mutex
	prRelato    sync.Map      // plano 91.2: id da filha → relatoPR (último relato com PR pronto; sai quando ela volta a trabalhar)
	relatoFinal sync.Map      // plano 195: id da filha → api.ReportRequest do último relato concluida=true (o PR citado)
	entrega     entregaEstado // plano 195: devoluções da conferência de entrega por executora
	push        *acordador    // plano 29: avisos na entrada da mãe
	dreno       drenoEstado   // plano 75: reinício com dreno (entradas novas esperam na fila)

	// guardMu serializa a vigia de orçamento e contexto (plano 59A): entrega e marca de cada aviso são um passo só.
	guardMu   sync.Mutex
	compactMu sync.Mutex // plano 133: serializa a decisão/envio do /compact
	// rotMu serializa as rotações (plano 91.3): uma por vez, e a chamada repetida enxerga a sessão nova da primeira.
	rotMu sync.Mutex
	// rascunhos (plano 22, guardado por rascMu): sessões em que o dono tem texto não enviado no campo → quando avisou (adia a troca).
	rascMu    sync.Mutex
	rascunhos map[string]time.Time
	// rascTimers: um timer por sessão que reavalia a troca quando o aviso de rascunho vence (reiniciado a cada aviso; guardado por rascMu).
	rascTimers map[string]*time.Timer
	// trocaMu guarda trocando (sessões em troca agora: entrega de texto espera o fim) e trocaFalhas (backoff da troca automática).
	trocaMu     sync.Mutex
	trocando    map[string]chan struct{}
	trocaFalhas map[string]*falhaTroca
	// aposNovaMae (só testes, plano 91.5): roda logo depois de a orquestradora nova abrir, antes de as executoras passarem.
	aposNovaMae func(ctx context.Context, novaID string)

	// moving (plano 52, guardado por mu): conta de destino das sessões que estão sendo movidas agora.
	moving map[string]string
	// recusouVirar (plano 71, guardado por mu): sessões cujo pedido de virar orquestradora o dono recusou; vale até o próximo prompt dele.
	recusouVirar map[string]bool
	// ajustes (plano 103, guardado por mu): troca de esforço agendada para a próxima parada da sessão (só um por sessão).
	ajustes map[string]api.UpdateSessionRequest
	// recusouPasta (plano 99, guardado por mu): "sessão\x00raiz" cuja aprovação de pasta externa o dono recusou; vale até o próximo prompt dele.
	recusouPasta map[string]bool
	// conectoresPend (plano 25, guardado por mu): sessões com troca de conector esperando a próxima parada (o turno em andamento nunca é cortado).
	conectoresPend map[string]bool
}

// New cria o Manager. O store já deve estar migrado.
func New(st *store.Store, opt Options) *Manager {
	if opt.RingSize <= 0 {
		opt.RingSize = 256 << 10
	}
	if opt.Cols == 0 {
		opt.Cols = 120
	}
	if opt.Rows == 0 {
		opt.Rows = 32
	}
	if opt.PendingAfter <= 0 {
		opt.PendingAfter = 10 * time.Second
	}
	if opt.PromptReady <= 0 {
		opt.PromptReady = 30 * time.Second
	}
	if opt.PromptSettle <= 0 {
		opt.PromptSettle = 500 * time.Millisecond
	}
	if opt.PermissionGrace <= 0 {
		opt.PermissionGrace = 2 * time.Second
	}
	if opt.PromptRetry <= 0 {
		opt.PromptRetry = 6 * time.Second
	}
	if opt.PromptQuiet <= 0 {
		opt.PromptQuiet = 1500 * time.Millisecond
	}
	if opt.AvisoConfirma <= 0 {
		opt.AvisoConfirma = 6 * time.Second
	}
	if opt.AvisoRecuoBase <= 0 {
		opt.AvisoRecuoBase = time.Minute
	}
	if opt.AvisoReforcos <= 0 {
		opt.AvisoReforcos = 3
	}
	if opt.AvisoDonoQuieto <= 0 {
		opt.AvisoDonoQuieto = 5 * time.Second
	}
	if opt.AvisoDonoMax <= 0 {
		opt.AvisoDonoMax = 2 * time.Minute
	}
	if opt.EnterDelay <= 0 {
		opt.EnterDelay = 120 * time.Millisecond
	}
	if opt.StopGrace <= 0 {
		opt.StopGrace = 3 * time.Second
	}
	if opt.MaxChildren <= 0 {
		opt.MaxChildren = 8
	}
	if opt.MaxDepth <= 0 {
		opt.MaxDepth = 2
	}
	if opt.StallAfter <= 0 {
		opt.StallAfter = 10 * time.Minute
	}
	if opt.BgStallAfter <= 0 {
		opt.BgStallAfter = 45 * time.Minute
	}
	if opt.PRTimeout <= 0 {
		opt.PRTimeout = 8 * time.Second
	}
	if opt.PrazoHandover <= 0 {
		opt.PrazoHandover = 15 * time.Minute
	}
	if opt.ConcluirGrace <= 0 {
		opt.ConcluirGrace = 20 * time.Second
	}
	metaSeg := func(k string) time.Duration { // plano 104: janela configurável em meta (segundos)
		v, err := st.GetMeta(context.Background(), k)
		n, e2 := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || e2 != nil || n <= 0 {
			return 0
		}
		return time.Duration(n) * time.Second
	}
	if opt.PushDebounce <= 0 {
		opt.PushDebounce = metaSeg("aviso_janela_s")
	}
	if opt.PushUrgente <= 0 {
		opt.PushUrgente = metaSeg("aviso_urgente_s")
	}
	if opt.PushDebounce <= 0 {
		opt.PushDebounce = 90 * time.Second
	}
	if opt.PushUrgente <= 0 || opt.PushUrgente > opt.PushDebounce {
		opt.PushUrgente = min(time.Second, opt.PushDebounce)
	}
	if opt.PushMinGap <= 0 {
		opt.PushMinGap = time.Minute
	}
	if opt.AvisoPresaApos <= 0 {
		opt.AvisoPresaApos = 2 * time.Minute
	}
	if opt.AvisoPresaChecagem <= 0 {
		opt.AvisoPresaChecagem = 30 * time.Second
	}
	if opt.PerguntaTurnoMax <= 0 {
		opt.PerguntaTurnoMax = 10 * time.Minute
	}
	if opt.PushCapHour <= 0 {
		opt.PushCapHour = 30
	}
	m := &Manager{st: st, opt: opt, live: map[string]*live{}, subs: map[chan api.Event]struct{}{}, listTiming: listTimingFromEnv()}
	m.push = newAcordador()
	m.carregarLotes()
	if opt.PRVigias { // plano 109/112: ligado pelo podiumd; desligado por padrão para o gh real não rodar nos testes
		m.AoPRReportado(m.vigiarCI)
		m.AoPRReportado(m.revisarPR)
	}
	return m
}

// ---- eventos (/v1/events) ----

// Events assina os eventos; cancel desfaz. Entrega melhor-esforço: assinante lento perde eventos.
func (m *Manager) Events() (<-chan api.Event, func()) {
	ch := make(chan api.Event, 64)
	m.evMu.Lock()
	m.subs[ch] = struct{}{}
	m.evMu.Unlock()
	return ch, func() {
		m.evMu.Lock()
		defer m.evMu.Unlock()
		if _, ok := m.subs[ch]; ok {
			delete(m.subs, ch)
			close(ch)
		}
	}
}

// link avisa o gancho OnLink com a linha atual da sessão (só se já houver id de conversa).
func (m *Manager) link(ctx context.Context, id string) {
	if m.opt.OnLink == nil {
		return
	}
	if x, err := m.st.GetSession(ctx, id); err == nil && x.AgentSessionID != "" {
		m.opt.OnLink(x)
	}
}

// ApplyCost grava custo e contexto de uma sessão e publica cost.updated.
func (m *Manager) ApplyCost(ctx context.Context, d api.CostUpdatedData, contextTokens int64) error {
	if err := m.st.SetStats(ctx, d.SessionID, d.CostUSD, contextTokens); err != nil {
		return err
	}
	d.ContextTokens = contextTokens
	m.emit(api.EventCostUpdated, d)
	m.notifyAncestors(ctx, d.SessionID) // o custo somado da sessão e das mães muda junto (plano 16, item G)
	m.avaliarLimites(ctx, d.SessionID)  // plano 59A: orçamento (80%/100%) e teto de contexto
	return nil
}

// Publish entrega um evento de outro componente (a fila) ao mesmo stream de /v1/events.
func (m *Manager) Publish(typ string, data any) { m.emit(typ, data) }

func (m *Manager) emit(typ string, data any) {
	e := api.Event{Type: typ, At: store.Now(), Data: data}
	m.evMu.Lock()
	defer m.evMu.Unlock()
	for ch := range m.subs {
		select {
		case ch <- e:
		default:
		}
	}
}

// ---- conversão ----

func toAPI(x store.Session) api.Session {
	frioDesde, custo := cost.ColdResume(x.Model, x.ContextTokens, x.StoppedAt, cost.DefaultCacheTTLSeconds)
	return api.Session{CacheColdSince: frioDesde, ResumeCostUSD: custo, ID: x.ID, Title: x.Title, Subtitle: x.Subtitle, Area: x.Area, Agent: x.Agent, Model: x.Model,
		Effort: x.Effort, Account: x.Account, Folder: x.Folder, Status: x.Status, Orchestrator: x.Orchestrator,
		ParentID: x.ParentID, ContextTokens: x.ContextTokens, CostUSD: x.CostUSD, CreatedAt: x.CreatedAt,
		UpdatedAt: x.UpdatedAt, EndedAt: x.EndedAt, RenewedFrom: x.RenewedFrom, StoppedReason: x.StoppedReason, StoppedAt: x.StoppedAt,
		Lean: x.Lean, Skills: !x.NoSkills, Chrome: x.Chrome, ForkedFrom: x.ForkedFrom, OrchestratorReason: x.OrchestratorReason, Mode: modoDe(x)}
}

// modoDe lê o modo da sessão; vazio (linha antiga, teste) é terminal.
func modoDe(x store.Session) string {
	if x.Mode == "" {
		return api.ModeTerminal
	}
	return x.Mode
}

// toAPIOrphan é toAPI com o campo orphan: sessão viva cuja mãe já foi encerrada (a orquestradora saiu
// sozinha). As filhas não são mortas junto; ficam vivas até o dono decidir. movendo (plano 10): mãe em troca de conta fica
// encerrada por instantes entre o End e o Resume do mover, mas volta logo: a filha dela nunca é órfã nessa janela.
func toAPIOrphan(x store.Session, parent *store.Session, movendo map[string]string) api.Session {
	out := toAPI(x)
	out.Orphan = x.Status != api.StatusEncerrada && parent != nil && parent.Status == api.StatusEncerrada
	if out.Orphan {
		if _, trocando := movendo[parent.ID]; trocando {
			out.Orphan = false
		}
	}
	return out
}

func (m *Manager) get(ctx context.Context, id string) (api.Session, error) {
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.Session{}, err
	}
	out := m.withOrphan(ctx, x)
	out.OrchestratorPending = m.pendingSet()[x.ID]
	out.MovingTo = m.movingSet()[x.ID]
	out.PendingChange = m.ajusteDe(x.ID)
	out.PermissionMode = m.permModeOf(x.ID)
	if out.StoppedReason == StopBackground {
		out.StoppedDetail = m.detalhesBg()[x.ID]
	}
	if all, err := m.st.ListSessions(ctx); err == nil {
		out.CostTotalUSD = custoTotais(all)[x.ID]
		if x.Orchestrator {
			out.ChildrenActive = childrenActive(all)[x.ID]
			out.ChildrenStopped = childrenStopped(all)[x.ID]
			out.AliveChildren = childrenAlive(all, time.Now(), m.opt.StallAfter)[x.ID]
		}
	}
	return out, nil
}

// childrenActive conta, por mãe, as filhas vivas que trabalham: ativa, ou parada esperando tarefa de segundo plano
// (preflight, Monitor; plano 128: é trabalho, a mãe não pode parecer parada). Filha parada sem tarefa de fundo, esperando o
// dono (precisa_voce) ou encerrada não conta: contar fazia a mãe parecer ativa (verde) com a frente bloqueada; elas seguem
// em alive_children/children_stopped (plano 16).
func childrenActive(all []store.Session) map[string]int {
	n := map[string]int{}
	for _, x := range all {
		if x.ParentID == nil || x.EndedAt != nil {
			continue
		}
		if x.Status == api.StatusAtiva || (x.Status == api.StatusParada && x.StoppedReason == StopBackground) {
			n[*x.ParentID]++
		}
	}
	return n
}

// childrenAlive conta, por mãe, as filhas vivas em qualquer status (plano 07, N), exceto a estagnada: parada além de
// `estagna`, sem reportar concluida e sem tarefa de fundo. Essa não está sendo acompanhada, está largada; contá-la deixava
// a mãe verde ("acompanhando N") com a filha parada há horas. Ela segue em `childrenStopped` (aviso âmbar).
func childrenAlive(all []store.Session, agora time.Time, estagna time.Duration) map[string]int {
	n := map[string]int{}
	for _, x := range all {
		if x.ParentID == nil || x.EndedAt != nil {
			continue
		}
		if x.Status == api.StatusParada && !x.Concluded && x.StoppedReason != StopBackground && estagna > 0 {
			if t, err := time.Parse(time.RFC3339, x.StoppedAt); err == nil && agora.Sub(t) >= estagna {
				continue
			}
		}
		n[*x.ParentID]++
	}
	return n
}

// childrenStopped conta, por mãe, as filhas vivas paradas que não reportaram concluida (plano 21).
func childrenStopped(all []store.Session) map[string]int {
	n := map[string]int{}
	for _, x := range all {
		if x.ParentID != nil && x.Status == api.StatusParada && !x.Concluded && x.StoppedReason != StopBackground {
			n[*x.ParentID]++
		}
	}
	return n
}

// custoTotais devolve, por sessão, o custo próprio + o de todas as descendentes (filhas, netas; encerradas
// incluídas), cada sessão contada uma vez. É a fonte única da soma do cartão (plano 16, item G). O conjunto de
// visitadas protege contra ciclo de parent_id em dado corrompido.
func custoTotais(all []store.Session) map[string]float64 {
	custo := make(map[string]float64, len(all))
	for _, x := range all {
		custo[x.ID] = x.CostUSD
	}
	out := make(map[string]float64, len(all))
	for raiz, ids := range arvores(all) {
		soma := 0.0
		for _, id := range ids {
			soma += custo[id]
		}
		out[raiz] = soma
	}
	return out
}

// arvores devolve, para cada sessão, os ids dela e de todas as descendentes por parent_id (filhas, netas;
// encerradas incluídas), cada sessão uma vez, sem ciclo. É o critério único das somas do cartão
// (cost_total_usd).
func arvores(all []store.Session) map[string][]string {
	filhas := map[string][]int{}
	for i, x := range all {
		if x.ParentID != nil {
			filhas[*x.ParentID] = append(filhas[*x.ParentID], i)
		}
	}
	out := make(map[string][]string, len(all))
	for _, raiz := range all {
		visto := map[string]bool{raiz.ID: true}
		ids := []string{raiz.ID}
		for fila := []string{raiz.ID}; len(fila) > 0; {
			id := fila[0]
			fila = fila[1:]
			for _, i := range filhas[id] {
				if f := all[i]; !visto[f.ID] {
					visto[f.ID] = true
					ids = append(ids, f.ID)
					fila = append(fila, f.ID)
				}
			}
		}
		out[raiz.ID] = ids
	}
	return out
}

// notifyAncestors republica a sessão e as ancestrais (session.updated) com o custo somado novo.
func (m *Manager) notifyAncestors(ctx context.Context, id string) {
	visto := map[string]bool{}
	for cur := id; cur != "" && !visto[cur]; {
		visto[cur] = true
		out, err := m.get(ctx, cur)
		if err != nil {
			return
		}
		m.emit(api.EventSessionUpdated, out)
		if out.ParentID == nil {
			return
		}
		cur = *out.ParentID
	}
}

// notifyParent republica a mãe (session.updated) quando o estado de uma filha muda, para o cliente ver
// children_active ao vivo sem polling. Só orquestradora ainda viva é republicada.
func (m *Manager) notifyParent(ctx context.Context, childID string) {
	c, err := m.st.GetSession(ctx, childID)
	if err != nil || c.ParentID == nil {
		return
	}
	if p, err := m.get(ctx, *c.ParentID); err == nil && p.Orchestrator && p.Status != api.StatusEncerrada {
		m.emit(api.EventSessionUpdated, p)
	}
}

// withOrphan converte uma sessão procurando a mãe no banco (uso pontual; listas usam o mapa).
func (m *Manager) withOrphan(ctx context.Context, x store.Session) api.Session {
	if x.ParentID == nil {
		return toAPI(x)
	}
	p, err := m.st.GetSession(ctx, *x.ParentID)
	if err != nil {
		return toAPI(x)
	}
	return toAPIOrphan(x, &p, m.movingSet())
}

// ---- consultas ----

// Filter são os filtros de GET /v1/sessions.
type Filter struct {
	Status       map[string]bool // vazio: tudo menos encerradas
	All          bool
	Area         string
	Account      string
	ParentID     string
	Orchestrator *bool
}

// List devolve as sessões que passam no filtro, da mais nova para a mais antiga.
func (m *Manager) List(ctx context.Context, f Filter) ([]api.Session, error) {
	tm := newListTimer(m.listTiming, m.st.DB())
	all, err := m.st.ListSessions(ctx)
	if err != nil {
		return nil, err
	}
	tm.etapa("list_sessions")
	byID := make(map[string]*store.Session, len(all))
	for i := range all {
		byID[all[i].ID] = &all[i]
	}
	ativas := childrenActive(all)
	paradas := childrenStopped(all)
	vivas := childrenAlive(all, time.Now(), m.opt.StallAfter)
	totais := custoTotais(all)
	pend := m.pendingSet()
	movendo := m.movingSet()
	bgdet := m.detalhesBg()
	tm.etapa("agregados")
	out := []api.Session{}
	for _, x := range all {
		switch {
		case f.All:
		case len(f.Status) > 0:
			if !f.Status[x.Status] {
				continue
			}
		default:
			if x.Status == api.StatusEncerrada {
				continue
			}
		}
		if f.Area != "" && x.Area != f.Area {
			continue
		}
		if f.Account != "" && x.Account != f.Account {
			continue
		}
		if f.ParentID != "" && (x.ParentID == nil || *x.ParentID != f.ParentID) {
			continue
		}
		if f.Orchestrator != nil && x.Orchestrator != *f.Orchestrator {
			continue
		}
		var parent *store.Session
		if x.ParentID != nil {
			parent = byID[*x.ParentID]
		}
		o := toAPIOrphan(x, parent, movendo)
		o.CostTotalUSD = totais[x.ID]
		o.OrchestratorPending = pend[x.ID]
		o.MovingTo = movendo[x.ID]
		o.PermissionMode = m.permModeOf(x.ID)
		o.StoppedDetail = bgdet[x.ID]
		if x.Orchestrator {
			o.ChildrenActive = ativas[x.ID]
			o.ChildrenStopped = paradas[x.ID]
			o.AliveChildren = vivas[x.ID]
		}
		out = append(out, o)
	}
	tm.etapa("filtro")
	m.withGit(ctx, out, false, gitListBudget)
	tm.etapa("git")
	tm.fim()
	return out, nil
}

// Get devolve uma sessão, com o estado de git e o PR (consulta o gh, no máximo a cada 30 s por branch).
func (m *Manager) Get(ctx context.Context, id string) (api.Session, error) {
	s, err := m.get(ctx, id)
	if err != nil {
		return s, err
	}
	one := []api.Session{s}
	m.withGit(ctx, one, true, gitDetailBudget)
	return one[0], nil
}

// Tree devolve a sessão e as descendentes.
func (m *Manager) Tree(ctx context.Context, id string) (api.TreeNode, error) {
	all, err := m.st.ListSessions(ctx)
	if err != nil {
		return api.TreeNode{}, err
	}
	byParent := map[string][]store.Session{}
	byID := make(map[string]*store.Session, len(all))
	var root *store.Session
	for i, x := range all {
		byID[x.ID] = &all[i]
		if x.ID == id {
			root = &all[i]
		}
		if x.ParentID != nil {
			byParent[*x.ParentID] = append(byParent[*x.ParentID], x)
		}
	}
	if root == nil {
		return api.TreeNode{}, ErrNotFound
	}
	ativas := childrenActive(all)
	paradas := childrenStopped(all)
	vivas := childrenAlive(all, time.Now(), m.opt.StallAfter)
	totais := custoTotais(all)
	pend := m.pendingSet()
	movendo := m.movingSet()
	bgdet := m.detalhesBg()
	var build func(x store.Session, depth int) api.TreeNode
	build = func(x store.Session, depth int) api.TreeNode {
		var parent *store.Session
		if x.ParentID != nil {
			parent = byID[*x.ParentID]
		}
		n := api.TreeNode{Session: toAPIOrphan(x, parent, movendo), Children: []api.TreeNode{}}
		n.Session.CostTotalUSD = totais[x.ID]
		n.Session.OrchestratorPending = pend[x.ID]
		n.Session.MovingTo = movendo[x.ID]
		n.Session.PermissionMode = m.permModeOf(x.ID)
		n.Session.StoppedDetail = bgdet[x.ID]
		if x.Orchestrator {
			n.Session.ChildrenActive = ativas[x.ID]
			n.Session.ChildrenStopped = paradas[x.ID]
			n.Session.AliveChildren = vivas[x.ID]
		}
		if depth > 32 { // proteção contra ciclo de dados corrompidos
			return n
		}
		kids := byParent[x.ID]
		for i := len(kids) - 1; i >= 0; i-- { // ListSessions vem do mais novo; a árvore, do mais antigo
			n.Children = append(n.Children, build(kids[i], depth+1))
		}
		return n
	}
	return build(*root, 0), nil
}

// ---- criação ----

var (
	areas  = map[string]bool{api.AreaPessoal: true, api.AreaTrabalho: true}
	agents = map[string]bool{api.AgentClaude: true, api.AgentCodex: true}
)

// resolverConta troca o nome de exibição pelo id da conta (plano 258); sem o gancho, devolve a entrada.
func (m *Manager) resolverConta(conta string) string {
	if m.opt.ResolverConta == nil {
		return conta
	}
	return m.opt.ResolverConta(conta)
}

// checkAccount resolve o nome da conta para o id e valida; devolve o id, que é o que se grava na sessão.
func (m *Manager) checkAccount(account, agent string) (string, error) {
	account = m.resolverConta(account)
	if m.opt.CheckAccount == nil {
		return account, nil
	}
	return account, m.opt.CheckAccount(account, agent)
}

func validateCreate(r api.CreateSessionRequest) error {
	switch {
	case !areas[r.Area]:
		return &InvalidError{"area inválida: use pessoal ou trabalho"}
	case !agents[r.Agent]:
		return &InvalidError{"agent inválido: use claude ou codex"}
	case !api.EffortValido(r.Effort):
		return &InvalidError{"effort inválido: use low, medium, high, xhigh ou max"}
	case strings.TrimSpace(r.Model) == "":
		return &InvalidError{"model é obrigatório"}
	case strings.TrimSpace(r.Account) == "":
		return &InvalidError{"account é obrigatória: escolha a conta"}
	case strings.TrimSpace(r.Folder) == "":
		return &InvalidError{"folder é obrigatório"}
	case len([]rune(r.Title)) > 200:
		return &InvalidError{"title tem no máximo 200 caracteres"}
	case r.Mode != "" && r.Mode != api.ModeTerminal && r.Mode != api.ModeChat:
		return &InvalidError{"mode inválido: use terminal ou chat"}
	case r.Mode == api.ModeChat && r.Agent != api.AgentClaude:
		return &InvalidError{"mode chat só existe no Claude: o Codex segue no terminal"}
	case r.BudgetUSD != nil && (!(*r.BudgetUSD > 0) || *r.BudgetUSD > OrcamentoMax):
		return &InvalidError{"budget_usd deve ser maior que 0 e no máximo 100000"}
	}
	if r.CreateFolder {
		return nil // a pasta é conferida (e criada, se faltar) por ensureFolder, depois da conta
	}
	st, err := os.Stat(r.Folder)
	if err != nil || !st.IsDir() {
		return &InvalidError{"folder não existe ou não é uma pasta"}
	}
	return nil
}

// Create abre uma sessão. Com idemKey repetida e mesmo corpo devolve a antiga (existed=true).
func (m *Manager) Create(ctx context.Context, req api.CreateSessionRequest, idemKey, bodyHash string) (api.Session, bool, error) {
	return m.create(ctx, req, idemKey, bodyHash, nil, nil)
}

// create é o Create com o vínculo do Renovar (renewedFrom = sessão de que esta nasce) ou do Fork (forkedFrom, plano 41).
func (m *Manager) create(ctx context.Context, req api.CreateSessionRequest, idemKey, bodyHash string, renewedFrom, forkedFrom *string) (api.Session, bool, error) {
	if len(idemKey) > 200 {
		return api.Session{}, false, &InvalidError{"Idempotency-Key tem no máximo 200 caracteres"}
	}
	var vinc *ciclo.Vinculo
	replay := false
	if req.ParentID != nil {
		m.lifeMu.Lock() // contar as filhas e inserir a nova são um passo só
		defer m.lifeMu.Unlock()
		if idemKey != "" {
			replay, _ = m.st.HasIdempotencyKey(ctx, idemKey)
		}
		area, err := m.checkParent(ctx, *req.ParentID, replay)
		if err != nil {
			return api.Session{}, false, err
		}
		req.Area = area // a executora herda a área da mãe (antes de validar: o chamador pode omiti-la)
		// plano 59B: papel do ciclo. Repetição da mesma Idempotency-Key não passa pelo ciclo (devolve a sessão de antes).
		if m.opt.Ciclo != nil && !replay {
			if vinc, err = m.opt.Ciclo.Preparar(ctx, &req); err != nil {
				return api.Session{}, false, err
			}
		}
	} else if req.Papel != "" || req.Ciclo != "" || req.PlanN != 0 {
		return api.Session{}, false, &InvalidError{"papel, ciclo e plano_n só valem em sessão filha de uma orquestradora"}
	}
	if err := validateCreate(req); err != nil {
		return api.Session{}, false, err
	}
	if err := m.checkEsforcoModelo(strings.TrimSpace(req.Model), req.Agent, req.Effort); err != nil {
		return api.Session{}, false, err
	}
	// a conta é validada antes de consultar a chave: repetição com conta que sumiu do accounts.json também dá 400
	conta, err := m.checkAccount(req.Account, req.Agent)
	if err != nil {
		return api.Session{}, false, err
	}
	req.Account = conta
	conectoresIniciais, err := m.conectoresDaCriacao(ctx, req, replay, renewedFrom, forkedFrom)
	if err != nil {
		return api.Session{}, false, err
	}
	modo := req.Mode
	if modo == "" {
		modo = m.modoPadrao(req)
	}
	if modo == api.ModeChat && !m.opt.ChatEnabled {
		return api.Session{}, false, &ChatUnsupportedError{"o modo chat está desligado neste daemon (o podiumd foi iniciado com PODIUM_CHAT=0 ou é uma versão antiga: reinicie-o sem isso)"}
	}
	if req.CreateFolder { // plano 13: cria a pasta nova (só no home) antes do worktree e da sessão
		if err := m.ensureFolder(&req); err != nil {
			return api.Session{}, false, err
		}
	}
	// plano 99: worktree automático quando outra sessão viva já usa a mesma pasta/repositório (só se o pedido veio de uma orquestradora e
	// não pediu worktree:true nem worktree:false). lifeMu preso (há ParentID): duas executoras simultâneas não passam juntas sem ver uma à outra.
	// Repetição da mesma Idempotency-Key não decide de novo: devolve a sessão de antes.
	if worktreeAuto(ctx) && req.ParentID != nil && !req.Worktree && !req.NoWorktree && !replay && m.opt.Git != nil && m.opt.Worktrees != nil {
		if conc, err := m.outraSessaoNaPasta(ctx, *req.ParentID, req.Folder); err != nil {
			return api.Session{}, false, err
		} else if conc {
			req.Worktree = true
			m.logWorktreeAuto(*req.ParentID, req.Folder)
		}
	}
	now := store.Now()
	id := api.NewUUIDv7()
	if req.IDFixo != "" {
		id = req.IDFixo
	}
	folder := req.Folder
	wt, wtFolder, setupMsg, err := m.prepareWorktree(ctx, req) // plano 08: só com worktree:true; falha a meio já se desfaz
	if err != nil {
		return api.Session{}, false, err
	}
	if wt != nil {
		folder = wtFolder
	}
	x := store.Session{ID: id, Title: strings.TrimSpace(req.Title), Area: req.Area, Agent: req.Agent, Model: req.Model,
		Effort: req.Effort, Account: req.Account, Folder: folder, Status: api.StatusParada, Orchestrator: req.Orchestrator,
		ParentID: req.ParentID, RenewedFrom: renewedFrom, FirstPrompt: firstPrompt(req.Prompt), CreatedAt: now, UpdatedAt: now,
		Lean: req.Lean, NoSkills: req.Skills != nil && !*req.Skills, Chrome: req.Chrome, ForkedFrom: forkedFrom, Mode: modo}
	if req.Agent == api.AgentCodex && (x.Lean || x.NoSkills || x.Chrome) {
		log.Printf("podiumd: sessão %s (Codex): lean/skills/chrome não existem no Codex; registrados na sessão e ignorados", id)
	}
	if x.Agent == api.AgentClaude {
		x.AgentSessionID = id // claude --session-id <id>: o id do Podium é o da conversa
	}
	got, existed, err := m.st.InsertSession(ctx, x, idemKey, bodyHash)
	if err != nil {
		m.undoWorktree(ctx, wt)
		return api.Session{}, false, err
	}
	if existed {
		m.undoWorktree(ctx, wt) // repetição da mesma Idempotency-Key: o worktree da primeira vez é o que vale
		return toAPI(got), true, nil
	}
	if req.ForkArquivo != "" && req.Agent == api.AgentClaude {
		m.forkArq.Store(id, req.ForkArquivo)
	}
	_ = m.st.AddEvent(ctx, id, "created", createdData(got, motivoConta(ctx)), now) // linha do tempo (plano 07)
	// plano 23: opção de laboratório (tabela à parte; o launcher a lê a cada lançamento)
	if req.Lab && req.Agent == api.AgentClaude {
		if err := m.st.SetLab(ctx, id, now); err != nil {
			log.Printf("podiumd: sessão %s: não gravei a opção de laboratório de tokens: %v", id, err)
		}
	}
	if setupMsg != "" {
		_ = m.st.AddEvent(ctx, id, "worktree_setup", setupEventData(setupMsg), now) // plano 107
	}
	// plano 59A: orçamento da sessão (a base é o que o chamador pediu)
	if req.BudgetUSD != nil {
		if err := m.st.SetBudget(ctx, id, *req.BudgetUSD, true, now); err != nil {
			m.endWithReason(ctx, id, "falha ao gravar o orçamento: "+err.Error())
			_ = m.st.ForgetIdempotency(ctx, id)
			m.undoWorktree(ctx, wt)
			return api.Session{}, false, fmt.Errorf("gravar o orçamento: %w", err)
		}
	}
	if err := m.gravarConectoresIniciais(ctx, id, conectoresIniciais, now); err != nil { // antes do launch: o launcher lê a lista
		m.endWithReason(ctx, id, "falha ao gravar os conectores: "+err.Error())
		_ = m.st.ForgetIdempotency(ctx, id)
		m.undoWorktree(ctx, wt)
		return api.Session{}, false, fmt.Errorf("gravar os conectores: %w", err)
	}
	if vinc != nil { // antes do launch: o Injector lê o papel para montar o texto e as permissões
		if err := m.opt.Ciclo.Vincular(ctx, id, *vinc); err != nil {
			m.endWithReason(ctx, id, "falha ao vincular ao esforço: "+err.Error())
			_ = m.st.ForgetIdempotency(ctx, id)
			m.undoWorktree(ctx, wt)
			return api.Session{}, false, fmt.Errorf("vincular ao esforço: %w", err)
		}
	}
	if wt != nil {
		if err := m.opt.Worktrees.Put(ctx, id, *wt); err != nil {
			m.endWithReason(ctx, id, "falha ao registrar o worktree: "+err.Error())
			_ = m.st.ForgetIdempotency(ctx, id)
			m.undoWorktree(ctx, wt)
			return api.Session{}, false, fmt.Errorf("registrar o worktree: %w", err)
		}
	}
	if err := m.launch(ctx, got, false, req.Prompt); err != nil {
		m.endWithReason(ctx, id, "falha ao iniciar: "+err.Error())
		_ = m.st.ForgetIdempotency(ctx, id) // o retry com a mesma chave precisa tentar de novo, não devolver a sessão morta
		if m.undoWorktree(ctx, wt) {        // o agente nem subiu: o worktree vazio não fica para trás
			_ = m.opt.Worktrees.MarkRemoved(ctx, id)
		}
		return api.Session{}, false, fmt.Errorf("iniciar o agente: %w", err)
	}
	out, _ := m.get(ctx, id)
	m.emit(api.EventSessionCreated, out)
	m.link(ctx, id)
	return out, false, nil
}

// launch sobe o processo e registra a sessão como viva.
func (m *Manager) launch(ctx context.Context, x store.Session, resume bool, prompt string) error {
	return m.launchGuarded(ctx, x, resume, prompt, false)
}

// canResume diz se dá para retomar a conversa do agente: o `claude --resume` sai com código 1 quando
// a conversa ainda não existe (sessão sem nenhuma mensagem enviada). Sem Transcript configurado
// (e para o Codex, que exige o id de conversa na própria montagem do comando), assume que sim.
func (m *Manager) canResume(x store.Session) bool {
	if x.Agent != api.AgentClaude || m.opt.Transcript == nil {
		return true
	}
	return m.opt.Transcript(x) != ""
}

func (m *Manager) launchGuarded(ctx context.Context, x store.Session, resume bool, prompt string, guarded bool) error {
	return m.start(ctx, x, resume, prompt, guarded, false)
}

// start sobe o processo da sessão. restored marca o relançamento do reinício do daemon (plano 18).
func (m *Manager) start(ctx context.Context, x store.Session, resume bool, prompt string, guarded, restored bool) error {
	return m.startX(ctx, x, resume, prompt, guarded, restored, restored && prompt != "")
}

// startX é o start com a escolha de quiet: relançamento que já traz mensagem para a sessão e não pode acordar a mãe com a
// parada passageira que isso causa (reinício do daemon, plano 18; morte por sinal, plano 57).
func (m *Manager) startX(ctx context.Context, x store.Session, resume bool, prompt string, guarded, restored, quiet bool) error {
	m.limparConectoresPend(x.ID) // o processo novo já nasce com os conectores de agora
	spec := Spec{Session: x, Resume: resume, Prompt: prompt}
	if !resume && x.ForkedFrom != nil && x.Agent == api.AgentClaude {
		// fork ainda sem conversa própria no disco (primeira subida, ou o daemon reiniciou antes de o claude gravar): forka de novo
		spec.ForkFrom = m.forkSource(ctx, *x.ForkedFrom)
	}
	if !resume && spec.ForkFrom == "" && x.Agent == api.AgentClaude {
		if v, ok := m.forkArq.Load(x.ID); ok {
			spec.ForkFrom = v.(string) // plano 72: conversa do funcionário bifurca o transcript do `claude -p`
		}
	}
	cmd, err := m.opt.Launcher.Command(spec)
	if err != nil {
		return err
	}
	started := time.Now()
	// Command já pode ter emitido token de escopo e gravado a config da orquestradora: se o processo
	// não sobe, nada disso pode ficar válido.
	revokeOnFail := func() {
		if m.opt.OnRevoke != nil { // plano 58: sessão de primeiro nível também recebe token (MCP de triagem); Revoke é idempotente
			m.opt.OnRevoke(x.ID)
		}
	}
	if x.Mode == api.ModeChat && x.Agent == api.AgentClaude {
		return m.startChat(ctx, x, cmd, prompt, guarded, restored, quiet, started, revokeOnFail)
	}
	p, err := StartProcess(cmd, m.opt.Cols, m.opt.Rows, m.opt.RingSize)
	if err != nil {
		revokeOnFail()
		return err
	}
	l := &live{proc: p, ready: make(chan struct{}), guarded: guarded, started: started, restored: restored, quiet: quiet}
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		revokeOnFail()
		p.Stop(m.opt.StopGrace)
		return errors.New("daemon encerrando")
	}
	if old := m.live[x.ID]; old != nil && !old.proc.Exited() {
		m.mu.Unlock()
		p.Stop(m.opt.StopGrace) // nunca dois agentes na mesma sessão
		return errors.New("a sessão já tem um processo vivo")
	}
	m.live[x.ID] = l
	m.mu.Unlock()
	m.apply(ctx, x.ID, l, status.Event{Kind: status.ProcessStarted})
	if prompt != "" {
		m.apply(ctx, x.ID, l, status.Event{Kind: status.InputSent}) // trabalhando já; o PendingTimeout arma quando o texto for colado
		go m.entregarPrompt(x, l, prompt)
	}
	go m.watch(x.ID, l)
	if m.opt.Follow != nil && x.Agent == api.AgentCodex {
		m.follow(x, l, started.Add(-2*time.Second), resume)
	}
	return nil
}

// entregarPrompt cola o prompt inicial (ou a mensagem de retomada) no PTY quando o agente está pronto. Pronto =
// SessionStart (hook do Claude) + PromptSettle; no Codex, que não tem hook, a saída ficar parada por PromptQuiet; em
// qualquer caso, no máximo PromptReady (depois disso entrega mesmo assim: o terminal guarda a tecla). Texto de mais
// de uma linha vai como colagem (bracketed paste): as quebras de linha não enviam o prompt pela metade.
func (m *Manager) entregarPrompt(x store.Session, l *live, prompt string) {
	deadline := time.NewTimer(m.opt.PromptReady)
	defer deadline.Stop()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	// Claude: o hook SessionStart pode sair antes de o campo de texto aceitar digitação (com o claude real, às vezes o prompt colado
	// logo depois se perdia; por isso a conferência por evento mais abaixo). Pronto = SessionStart + assentamento + terminal quieto.
	// Codex: só o terminal quieto.
	// O que se espera é o ritmo do TERMINAL (quando é seguro digitar), nunca o conteúdo da tela; o status segue por evento.
	iniciou := x.Agent != api.AgentClaude
	ready := l.ready
	var apos <-chan time.Time
	for pronto := false; !pronto; {
		select {
		case <-l.proc.Done():
			return
		case <-deadline.C:
			pronto = true
		case <-ready:
			ready = nil
			apos = time.After(m.opt.PromptSettle)
		case <-apos:
			apos = nil
			iniciou = true
		case <-tick.C:
			q, ok := l.quietFor()
			if x.Agent == api.AgentClaude && !ok {
				ok, q = true, m.opt.PromptQuiet // o Claude de verdade sempre escreve; sem saída nenhuma não há o que esperar assentar
			}
			if iniciou && ok && q >= m.opt.PromptQuiet {
				pronto = true
			}
		}
	}
	m.mu.Lock()
	base := l.turnoVisto
	m.mu.Unlock()
	l.wmu.Lock()
	if l.proc.Exited() {
		l.wmu.Unlock()
		return
	}
	m.registraEnvio(l, prompt)
	err := escreverPrompt(l.proc, prompt, m.opt.EnterDelay)
	l.wmu.Unlock()
	if err != nil {
		return // o processo morreu: o watch encerra a sessão
	}
	// Conferência por evento: se o agente não confirmou (hook UserPromptSubmit), o texto pode ter ficado no campo sem o Enter ou
	// nem ter entrado (o terminal do Claude às vezes demora a aceitar digitação). Primeiro só o Enter, depois colar de novo
	// (o campo estava vazio: observado com o claude real). Só então vale o PendingTimeout de sempre.
	for tentativa := 1; tentativa <= 2; tentativa++ {
		if m.aguardarTurno(l, base, m.opt.PromptRetry) {
			return
		}
		l.wmu.Lock()
		if l.proc.Exited() {
			l.wmu.Unlock()
			return
		}
		if tentativa == 1 {
			_, err = l.proc.Write([]byte("\r"))
		} else {
			err = escreverPrompt(l.proc, prompt, m.opt.EnterDelay)
		}
		l.wmu.Unlock()
		if err != nil {
			return
		}
	}
	m.armPending(x.ID, l)
}

// aguardarTurno espera até `prazo` por um evento que prove que o agente processou o prompt (turnoVisto passou de base).
// false = não veio; também false se o processo acabou.
func (m *Manager) aguardarTurno(l *live, base uint64, prazo time.Duration) bool {
	return m.aguardarContador(l, func() uint64 { return l.turnoVisto }, base, prazo)
}

// aguardarContador espera até `prazo` que ler() (chamado com Manager.mu) passe de base. true também se o processo acabou ou o
// daemon está fechando (nada a reforçar).
func (m *Manager) aguardarContador(l *live, ler func() uint64, base uint64, prazo time.Duration) bool {
	fim := time.NewTimer(prazo)
	defer fim.Stop()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		m.mu.Lock()
		visto := ler() > base
		fechando := m.closing
		m.mu.Unlock()
		if visto || fechando {
			return true
		}
		select {
		case <-l.proc.Done():
			return true // o watch cuida do fim; nada a reforçar
		case <-fim.C:
			return false
		case <-tick.C:
		}
	}
}

func normalizaPrompt(t string) string { return strings.Join(strings.Fields(t), " ") }

// registraEnvio anota o texto que o daemon vai digitar, para o hook UserPromptSubmit não o confundir com o dono no terminal.
func (m *Manager) registraEnvio(l *live, text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l.enviados = append(l.enviados, normalizaPrompt(text))
	if len(l.enviados) > 32 {
		l.enviados = l.enviados[len(l.enviados)-32:]
	}
}

// consomeEnvioLocked: true se o prompt é um texto que o daemon digitou (consumido) ou se o hook não trouxe o texto (desconhecido
// não zera: errar para o lado do daemon só deixa a filha concluída como estava). Exige Manager.mu.
func (l *live) consomeEnvioLocked(prompt string) bool {
	n := normalizaPrompt(prompt)
	if n == "" {
		return true
	}
	for i, t := range l.enviados {
		if t == n {
			l.enviados = append(l.enviados[:i], l.enviados[i+1:]...)
			return true
		}
	}
	return false
}

// escreverPrompt escreve o texto e o Enter. Várias linhas: colagem entre as marcas de bracketed paste.
func escreverPrompt(p Runner, text string, enterDelay time.Duration) error {
	if strings.ContainsAny(text, "\n\r") {
		text = "\x1b[200~" + text + "\x1b[201~"
	}
	if _, err := p.Write([]byte(text)); err != nil {
		return err
	}
	time.Sleep(enterDelay)
	_, err := p.Write([]byte("\r"))
	return err
}

// follow liga o leitor do arquivo de sessão do agente à máquina de estados, até o processo acabar.
func (m *Manager) follow(x store.Session, l *live, since time.Time, resume bool) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-l.proc.Done(); cancel() }()
	emit := func(e status.Event) {
		if ctx.Err() != nil || l.proc.Exited() {
			return // processo já acabou: evento atrasado não vale
		}
		c, cc := context.WithTimeout(context.Background(), 5*time.Second)
		defer cc()
		m.apply(c, x.ID, l, e)
	}
	setID := func(id string) {
		if id == "" || id == x.AgentSessionID {
			return
		}
		c, cc := context.WithTimeout(context.Background(), 5*time.Second)
		defer cc()
		_ = m.st.SetAgentSessionID(c, x.ID, id, store.Now())
		m.link(c, x.ID)
	}
	go m.opt.Follow(ctx, x, since, resume, emit, setID)
}

// watch espera o processo acabar e encerra a sessão (a menos que o daemon esteja parando: nesse
// caso a sessão continua "viva" no banco para voltar no próximo início).
func (m *Manager) watch(id string, l *live) {
	<-l.proc.Done()
	m.mu.Lock()
	closing := m.closing
	current := m.live[id] == l
	if current {
		delete(m.live, id)
	}
	if l.timer != nil {
		l.timer.Stop()
	}
	m.mu.Unlock()
	if closing || !current {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if l.guarded && time.Since(l.started) < earlyExit {
		m.revertPromotion(ctx, id, l.proc.ExitCode())
		return
	}
	code := l.proc.ExitCode()
	if sinalExterno(code) && m.retomarPorSinal(ctx, id, l, code) {
		return
	}
	reason := fmt.Sprintf("processo terminou (código %d)", code)
	if sinalExterno(code) {
		reason = fmt.Sprintf("%s (código %d)", MotivoSinalExterno, code)
	}
	m.endWithReason(ctx, id, reason)
}

func (m *Manager) endWithReason(ctx context.Context, id, reason string) {
	_ = m.endWithStop(ctx, id, reason, "") // falhou 3×: já foi logado; a sessão sem processo cai no reconciliador (plano 55)
}

// endReasonDono é o motivo do encerramento pedido por quem opera (API/UI/ferramenta `encerrar`): quem pediu
// já sabe, então a mãe não é acordada por ele (plano 29).
const endReasonDono = "encerrada pelo dono"

// endWithStop é o endWithReason que mantém um stopped_reason na sessão encerrada ("concluido", plano 29).
// Plano 55: a gravação não depende do ctx de quem chamou (o app cancela a requisição em 20 s e, com uma conexão só no
// SQLite, esperar vaga com ctx cancelado é plausível) e tenta 3×. Devolve *GravacaoError se não conseguiu.
func (m *Manager) endWithStop(ctx context.Context, id, reason, stopped string) error {
	prev, _ := m.st.GetSession(ctx, id)
	changed, err := m.gravarEncerramento(ctx, id, reason, stopped)
	if err != nil {
		return err
	}
	m.aposEncerrar(ctx, id, prev.Status, reason, stopped, changed)
	return nil
}

// GravacaoError: o banco recusou o encerramento 3 vezes; a sessão continua viva (processo de pé) e quem chamou deve tentar de novo.
type GravacaoError struct{ Err error }

func (e *GravacaoError) Error() string {
	return "não consegui gravar o encerramento da sessão: " + e.Err.Error()
}
func (e *GravacaoError) Unwrap() error { return e.Err }

// Atrasos entre as tentativas de gravar o encerramento (variável só para os testes encurtarem).
var esperaGravacao = 150 * time.Millisecond

const tentativasGravacao = 3

// gravarEncerramento grava ended_at com ctx que o cliente não cancela, tentando até tentativasGravacao vezes.
func (m *Manager) gravarEncerramento(ctx context.Context, id, reason, stopped string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	var err error
	for i := 0; i < tentativasGravacao; i++ {
		if i > 0 {
			time.Sleep(time.Duration(i) * esperaGravacao)
		}
		var changed bool
		if changed, err = m.st.MarkEndedWith(ctx, id, reason, stopped, store.Now()); err == nil {
			return changed, nil
		}
	}
	log.Printf("podiumd: não consegui gravar o encerramento da sessão %s: %v", id, err)
	return false, &GravacaoError{Err: err}
}

// aposEncerrar são os efeitos do encerramento já gravado (eventos, aviso à mãe, notificações).
func (m *Manager) aposEncerrar(ctx context.Context, id, prevStatus, reason, stopped string, changed bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if !changed {
		return
	}
	if m.opt.OnRevoke != nil {
		m.opt.OnRevoke(id)
	}
	_ = m.st.AddEvent(ctx, id, "ended", fmt.Sprintf(`{"reason":%q}`, reason), store.Now())
	// Plano 64: no meio de um mover o encerramento é só o meio da troca (a sessão volta em seguida); a mãe não vê "filha encerrada".
	// Se o mover falhar com a sessão já encerrada, falhaDoMover avisa a mãe.
	if m.recusaSeMovendo(id) == nil {
		m.avisarMaeX(ctx, id, "ended", prevStatus, api.StatusEncerrada, stopped, reason != endReasonDono && !strings.HasPrefix(reason, motivoRotacao))
	}
	if out, err := m.get(ctx, id); err == nil {
		m.emit(api.EventSessionStatus, api.SessionStatusData{SessionID: id, Status: out.Status, Previous: prevStatus, StoppedReason: stopped})
		m.emit(api.EventSessionUpdated, out)
	}
	m.notifyParent(ctx, id)
	if m.opt.OnEnded != nil {
		m.opt.OnEnded(id)
	}
	for _, fn := range m.ganchosEncerrar {
		fn(id)
	}
}

// ---- status por evento ----

// Apply entrega um evento (hook, rollout, ciclo de vida) à máquina de estados da sessão.
// Sessão sem processo vivo ignora o evento (atrasado não ressuscita).
func (m *Manager) Apply(ctx context.Context, id string, e status.Event) {
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if l == nil || l.proc.Exited() {
		return
	}
	m.apply(ctx, id, l, e)
}

func (m *Manager) apply(ctx context.Context, id string, l *live, e status.Event) {
	l.amu.Lock()
	defer l.amu.Unlock()
	aprovMotivo := ""
	if e.Kind == status.SessionStart {
		l.readyOnce.Do(func() { close(l.ready) })
	}
	if e.Kind == status.ProcessStarted {
		m.iniciarDetectorBg(ctx, id, l)
	}
	if e.Kind == status.ProcessStarted || e.Kind == status.ApprovalSync {
		e.Hold, aprovMotivo = m.aprovacaoPendente(ctx, id)
	}
	m.mu.Lock()
	prev := l.state.Status()
	l.state = status.Apply(l.state, e)
	cur := l.state.Status()
	switch e.Kind {
	case status.UserPrompt, status.PreTool, status.Permission, status.PostTool, status.Stop, status.SubagentStart:
		l.turnoVisto++
		l.resultSemHook = time.Time{} // plano 55: um hook chegou, não são mudos
		if e.Kind == status.Stop || e.Kind == status.UserPrompt {
			l.fimVisto++
		}
		l.ultimoHook = time.Now()
		l.nativo = false // qualquer sinal de vida depois do pedido: o diálogo foi respondido
	}
	donoNoTerminal := false
	if e.Kind == status.InputSent {
		l.baseTurno = l.turnoVisto // plano 55: a partir daqui, hook no turno = turnoVisto acima disto
	}
	if e.Kind == status.UserPrompt {
		l.promptsVistos++
		donoNoTerminal = !l.consomeEnvioLocked(e.Prompt)
		if m.recusouVirar[id] {
			delete(m.recusouVirar, id) // plano 71: um prompt novo é tarefa nova; a recusa anterior não vale mais
		}
		m.esquecerRecusasPastaLocked(id) // plano 99: idem para a recusa de pasta externa
	}
	turnoDoPedido := l.turnoVisto
	pediuPermissao := e.Kind == status.Permission && l.pty() != nil // no chat o pedido é da fila, sem diálogo nativo para vigiar
	if atividade(e.Kind) {
		l.atividade++
		cancelarRecuo(l)
	}
	m.mu.Unlock()
	if donoNoTerminal {
		_ = m.st.SetConcluded(ctx, id, false) // plano 53c: o dono digitou direto no terminal; a origem manda, não a janela
	}
	if e.Kind == status.ProcessStarted {
		// o estado em memória começa vazio; o "antes" que o cliente conhece é o do banco
		if row, err := m.st.GetSession(ctx, id); err == nil {
			prev = row.Status
		}
	}
	if pediuPermissao {
		m.vigiarPromptNativo(id, turnoDoPedido)
	}
	// Plano 62: parada "esperando segundo plano" que terminou de verdade (o aviso de fim da tarefa chegou e o
	// turno seguinte acabou sem nova hook de status): o status segue "parada", mas o motivo muda.
	fimDaEspera := cur == api.StatusParada && prev == cur && l.bgParada && fimDeTurno(e.Kind)
	if cur == api.StatusAtiva && prev != cur {
		m.prRelato.Delete(id) // plano 91.2: voltou a trabalhar: o "PR pronto" de antes não vale mais
	}
	if cur == prev && !fimDaEspera {
		if cur != api.StatusParada {
			l.bgParada = false
		}
		return
	}
	// A API só mostra "encerrada" quando o ended_at foi gravado (watch/End); aqui nunca a gravamos.
	if cur == api.StatusEncerrada {
		return
	}
	reason := ""
	if cur == api.StatusPrecisaVoce && l.state.Hold && !l.state.Approval {
		if aprovMotivo == "" {
			_, aprovMotivo = m.aprovacaoPendente(ctx, id)
		}
		// plano 12: o motivo ("aprovação do esforço X") vai no detalhe do evento, não em stopped_reason (que é de parada)
	}
	var dec decisaoErro
	if cur == api.StatusParada {
		reason = stopReason(e, l)
		if e.Kind == status.Stop && e.Err != "" {
			// Plano 42: o turno acabou por erro de API. O motivo já sai certo (inclusive "limite_retomadas").
			dec = m.decidirErroDeAPI(ctx, id, e)
			reason = dec.motivo
		} else if reason == StopFimDoTurno && l.bg != nil && len(l.bg.Refresh()) > 0 {
			reason = StopBackground // o agente espera uma tarefa de fundo: trabalhando, não parado
		}
	}
	if fimDaEspera && reason == StopBackground {
		return // continua esperando (ocioso/idle_prompt com a tarefa ainda pendente)
	}
	l.bgParada = cur == api.StatusParada && reason == StopBackground
	if fimDaEspera {
		prev = api.StatusAtiva // para a mãe e o dono, a espera acabou agora: é uma parada nova
		if err := m.st.RestartStop(ctx, id, reason, store.Now()); err != nil {
			return
		}
	} else if err := m.st.SetStatus(ctx, id, cur, reason, store.Now()); err != nil {
		if !errors.Is(err, store.ErrEnded) && !m.fechando() {
			// Plano 55: a memória já avançou; não engole: marca para o reconciliador regravar no próximo tique.
			log.Printf("podiumd: não consegui gravar o status %q da sessão %s (regravo no próximo tique): %v", cur, id, err)
			m.mu.Lock()
			l.regravar = &regravo{prev: prev, cause: string(e.Kind), reason: reason}
			m.mu.Unlock()
		}
		return
	}
	m.mu.Lock()
	l.regravar = nil
	m.mu.Unlock()
	evID, _ := m.st.AddEventID(ctx, id, "status", fmt.Sprintf(`{"status":%q,"previous":%q,"cause":%q,"stopped_reason":%q}`, cur, prev, string(e.Kind), reason), store.Now())
	// parada "background" não gera aviso à mãe (nem acorda esperar_filhas): ela só aparece no ler/estado; o
	// aviso de teto (ScanStalled) cobre a espera longa demais.
	if (cur == api.StatusParada || cur == api.StatusPrecisaVoce) && reason != StopBackground && !(l.quiet && e.Kind == status.ProcessStarted) {
		m.avisarMae(ctx, id, fmt.Sprintf("s%d", evID), prev, cur, reason)
	}

	data := api.SessionStatusData{SessionID: id, Status: cur, Previous: prev, StoppedReason: reason}
	if reason == StopBackground && l.bg != nil {
		data.StoppedDetail = rotuloEspera(l.bg.Pendentes())
	}
	if cur == api.StatusPrecisaVoce && aprovMotivo != "" {
		data.StoppedDetail = aprovMotivo
	}
	m.emit(api.EventSessionStatus, data)
	m.notifyParent(ctx, id)
	if cur == api.StatusParada {
		if dec.retoma {
			m.armarRetomada(id, l, e.Err, dec.n)
		}
		m.aoParar(id)
		if reason == StopLimiteConta {
			go m.trocarPorCota(id) // plano 108
		}
		if reason != StopBackground { // reabrir o processo (carregar o MCP) mataria a tarefa de fundo
			go m.aplicarPendencia(id, l)
			go m.aplicarAjuste(id)
			go m.aplicarConectores(id)
		}
	}
}

// aprovacaoPendente (plano 12, generalizada no 19) diz se a sessão tem algo esperando o dono que o status por hook não vê, e o
// motivo: aprovação de esforço dela como orquestradora ("aprovação do esforço X") ou item pendente da fila que prende uma
// ferramenta dela (pedido para virar orquestradora, pasta externa, credencial…). Vem do banco: sobrevive a reinício e só some
// quando o esforço sai de aguardando_aprovacao ou o item é decidido, expira ou fecha.
func (m *Manager) aprovacaoPendente(ctx context.Context, id string) (bool, string) {
	var motivos []string
	if efs, err := m.st.ListEffortsOf(ctx, id); err == nil {
		var nomes []string
		for _, e := range efs {
			if e.State == api.EffortAguardandoAprovacao {
				nomes = append(nomes, e.Slug)
			}
		}
		if len(nomes) > 0 {
			motivos = append(motivos, "aprovação do esforço "+strings.Join(nomes, ", "))
		}
	}
	if ks, err := m.st.PendingOwnerKinds(ctx, id); err == nil {
		for _, k := range ks {
			motivos = append(motivos, rotuloPedidoDono(k))
		}
	}
	if len(motivos) == 0 {
		return false, ""
	}
	return true, strings.Join(motivos, "; ")
}

// rotuloPedidoDono é o motivo mostrado (StoppedDetail) para cada tipo de item da fila que prende a sessão.
func rotuloPedidoDono(kind string) string {
	switch kind {
	case api.QueueVirarOrquestradora:
		return "pedido para virar orquestradora"
	case api.QueuePedidoOrquestradora:
		return "pedido de orquestração"
	case api.QueuePastaExterna:
		return "pedido de pasta externa"
	case api.QueueCredencial:
		return "pedido de credencial"
	}
	return "pedido ao dono"
}

// SincronizarAprovacao (plano 12, generalizada no 19) reavalia o status da sessão depois que um esforço dela entra ou sai de
// aguardando_aprovacao, ou que um item da fila que a prende entra, é decidido, expira ou fecha. Sem processo vivo não faz nada: o ProcessStarted do reinício lê o banco.
func (m *Manager) SincronizarAprovacao(ctx context.Context, id string) {
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if l == nil || l.proc.Exited() {
		return
	}
	m.apply(ctx, id, l, status.Event{Kind: status.ApprovalSync})
}

// fimDeTurno diz se o evento é dos que encerram um turno (o motivo da parada é recalculado neles).
func fimDeTurno(k status.Kind) bool {
	return k == status.Stop || k == status.IdlePrompt || k == status.SubagentStop
}

// iniciarDetectorBg arma o detector de tarefas de fundo do processo recém-iniciado (só Claude: o formato é o
// do jsonl dele; no Codex a sessão segue como antes).
func (m *Manager) iniciarDetectorBg(ctx context.Context, id string, l *live) {
	if m.opt.Transcript == nil {
		return
	}
	row, err := m.st.GetSession(ctx, id)
	if err != nil || row.Agent != api.AgentClaude {
		return
	}
	l.bg = newBgTracker(func() string { return m.opt.Transcript(row) })
}

// detalhesBg devolve, por sessão viva parada esperando segundo plano, o que ela espera (texto curto).
func (m *Manager) detalhesBg() map[string]string {
	m.mu.Lock()
	vivas := make(map[string]*bgTracker, len(m.live))
	for id, l := range m.live {
		if l.bg != nil {
			vivas[id] = l.bg
		}
	}
	m.mu.Unlock()
	out := map[string]string{}
	for id, t := range vivas {
		if r := rotuloEspera(t.Pendentes()); r != "" {
			out[id] = r
		}
	}
	return out
}

// armPending agenda o PendingTimeout: se o agente não confirmar o prompt, a sessão não fica "ativa" para sempre.
func (m *Manager) armPending(id string, l *live) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l.timer != nil {
		l.timer.Stop()
	}
	l.timer = time.AfterFunc(m.opt.PendingAfter, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		m.apply(ctx, id, l, status.Event{Kind: status.PendingTimeout})
	})
}

// ---- comandos ----

// Input envia um prompt ao agente: texto, pausa curta e Enter (colar e confirmar são coisas
// distintas na TUI). Inputs concorrentes na mesma sessão não se misturam.
//
// Input é o caminho do DAEMON (aviso, ordem de rotação, retomada, CI): não reabre uma filha concluída (plano 53). A mensagem do dono
// ou da mãe entra por InputDoDono.
func (m *Manager) Input(ctx context.Context, id, text string) error {
	return m.input(ctx, id, text, false)
}

// InputDoDono é o Input de quem manda trabalho novo (POST /input do dono ou da mãe): volta a "ativa" e zera `concluded`.
func (m *Manager) InputDoDono(ctx context.Context, id, text string) error {
	return m.input(ctx, id, text, true)
}

func (m *Manager) input(ctx context.Context, id, text string, doDono bool) error {
	if n := len([]rune(text)); n < 1 || n > 100000 {
		return &InvalidError{"text deve ter de 1 a 100000 caracteres"}
	}
	if fim := m.trocaEmCurso(id); fim != nil { // plano 30: a sessão está sendo trocada; o texto vai para a nova, não morre com a antiga
		select {
		case <-fim:
		case <-ctx.Done():
			return ctx.Err()
		}
		if x, err := m.st.GetSession(ctx, id); err == nil && x.EndedAt != nil {
			if nova, ok := m.sucessora(ctx, id); ok {
				return m.input(ctx, nova.ID, text, doDono)
			}
		}
	}
	s, err := m.st.GetSession(ctx, id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if s.EndedAt != nil || l == nil {
		return ErrEnded
	}
	if doDono { // plano 53b/53c: `concluded` só zera por ORIGEM (dono/mãe), antes de reter (plano 75b) e só depois de validar texto e sessão viva
		_ = m.st.SetConcluded(ctx, id, false)
	}
	if m.retemNoDreno(ctx, retido{Tipo: "input", Sessao: id, Texto: text, DoDono: doDono}) { // plano 75: único ponto (com ChatSend) onde entrada vira turno
		return nil
	}
	m.registraRetomadaFria(ctx, s)
	if cr := l.chat(); cr != nil { // modo chat: vira mensagem (a mesma porta serve o aviso da mãe e a mensagem de retomada)
		if _, err := cr.Send(api.ChatMessageRequest{ClientID: "podium-" + api.NewUUIDv7(), Text: text}); err != nil {
			return ErrEnded
		}
		_ = m.st.SetFirstPromptIfEmpty(ctx, id, firstPrompt(text))
		m.apply(ctx, id, l, status.Event{Kind: status.InputSent})
		return nil
	}
	l.wmu.Lock()
	defer l.wmu.Unlock()
	m.registraEnvio(l, text)
	if _, err := l.proc.Write([]byte(text)); err != nil {
		return ErrEnded
	}
	time.Sleep(m.opt.EnterDelay)
	if _, err := l.proc.Write([]byte("\r")); err != nil {
		return ErrEnded
	}
	_ = m.st.SetFirstPromptIfEmpty(ctx, id, firstPrompt(text)) // só grava se ainda não há (busca global, plano 07)
	m.apply(ctx, id, l, status.Event{Kind: status.InputSent})
	m.armPending(id, l)
	return nil
}

// Rename troca o título.
func (m *Manager) Rename(ctx context.Context, id, title string) (api.Session, error) {
	title = strings.TrimSpace(title)
	if n := len([]rune(title)); n < 1 || n > 200 {
		return api.Session{}, &InvalidError{"title deve ter de 1 a 200 caracteres"}
	}
	if err := m.st.Rename(ctx, id, title, store.Now()); err != nil {
		return api.Session{}, err
	}
	out, err := m.get(ctx, id)
	if err == nil {
		m.emit(api.EventSessionUpdated, out)
		m.link(ctx, id)
	}
	return out, err
}

// End encerra a sessão (vai ao Histórico). Idempotente. Orquestradora com filhas vivas: ErrActiveChildren.
func (m *Manager) End(ctx context.Context, id string) error {
	if err := m.recusaSeMovendo(id); err != nil {
		return err
	}
	m.lifeMu.Lock()
	defer m.lifeMu.Unlock()
	return m.end(ctx, id)
}

// end é o End sem a trava (quem chama já a segura).
func (m *Manager) end(ctx context.Context, id string) error {
	return m.endAs(ctx, id, endReasonDono, "")
}

// endAs é o end com motivo e stopped_reason escolhidos (quem chama já segura lifeMu).
func (m *Manager) endAs(ctx context.Context, id, reason, stopped string) error {
	s, err := m.st.GetSession(ctx, id)
	if err != nil {
		return err
	}
	if s.EndedAt != nil {
		return nil
	}
	all, err := m.st.ListAlive(ctx)
	if err != nil {
		return err
	}
	for _, c := range all {
		if c.ParentID != nil && *c.ParentID == id {
			return ErrActiveChildren
		}
	}
	return m.endAsSemGuarda(ctx, id, reason, stopped)
}

// endAsSemGuarda encerra sem a trava das filhas vivas. Só para quem sabe que a sessão volta logo (mover de conta, plano 57):
// as executoras são outras sessões e seguem a vida; o aviso a elas vem pelo vínculo (parent_id) que continua.
func (m *Manager) endAsSemGuarda(ctx context.Context, id, reason, stopped string) error {
	s, err := m.st.GetSession(ctx, id)
	if err != nil {
		return err
	}
	if s.EndedAt != nil {
		return nil
	}
	// Plano 55: grava ANTES de tirar do mapa e de parar o processo. Se o banco recusar 3×, a sessão segue inteira (viva no mapa, processo
	// de pé) e o erro volta ao chamador; antes o processo morria mesmo sem a gravação e a linha ficava "ativa" para sempre.
	// Com ended_at gravado, evento em voo não sobrescreve "encerrada" (SetStatus tem a guarda ended_at IS NULL).
	prev, _ := m.st.GetSession(ctx, id)
	changed, err := m.gravarEncerramento(ctx, id, reason, stopped)
	if err != nil {
		return err
	}
	m.mu.Lock()
	l := m.live[id]
	delete(m.live, id)
	m.mu.Unlock()
	m.aposEncerrar(ctx, id, prev.Status, reason, stopped, changed)
	if l != nil {
		l.proc.Stop(m.opt.StopGrace)
	}
	return nil
}

// Resume reabre uma sessão encerrada com --resume, opcionalmente em outra conta.
func (m *Manager) Resume(ctx context.Context, id, account string) (api.Session, error) {
	if err := m.recusaSeMovendo(id); err != nil {
		return api.Session{}, err
	}
	return m.resumeCom(ctx, id, account, "")
}

// resumeCom é o Resume com uma mensagem para a sessão ler ao voltar (plano 52: aviso de que mudou de conta); "" = nenhuma.
func (m *Manager) resumeCom(ctx context.Context, id, account, prompt string) (api.Session, error) {
	return m.reabrir(ctx, id, account, prompt, true)
}

// reabrir sobe de novo a sessão encerrada. resume=false só serve a sessão sem conversa no disco (nada a retomar: o claude --resume
// sairia com código 1), que sobe como nova com o mesmo id.
func (m *Manager) reabrir(ctx context.Context, id, account, prompt string, resume bool) (api.Session, error) {
	s, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.Session{}, err
	}
	if s.EndedAt == nil {
		return api.Session{}, ErrNotEnded
	}
	acc := s.Account
	if strings.TrimSpace(account) != "" {
		acc = account
	}
	acc, err = m.checkAccount(acc, s.Agent)
	if err != nil {
		return api.Session{}, err
	}
	if err := m.st.Reopen(ctx, id, acc, store.Now()); err != nil {
		return api.Session{}, err
	}
	s, _ = m.st.GetSession(ctx, id)
	if err := m.launch(ctx, s, resume, prompt); err != nil {
		m.endWithReason(ctx, id, "falha ao retomar: "+err.Error())
		return api.Session{}, fmt.Errorf("retomar o agente: %w", err)
	}
	out, _ := m.get(ctx, id)
	m.emit(api.EventSessionUpdated, out)
	m.link(ctx, id)
	return out, nil
}

// Attach devolve o processo vivo para o stream do terminal. Sessão encerrada: ErrEnded.
func (m *Manager) Attach(ctx context.Context, id string) (*PTYRunner, error) {
	s, err := m.st.GetSession(ctx, id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if s.EndedAt != nil || l == nil {
		return nil, ErrEnded
	}
	p := l.pty()
	if p == nil {
		return nil, ErrNoTerminal
	}
	return p, nil
}

// ---- ciclo de vida do daemon ----

// RestoreOnStart relança, com resume, as sessões que estavam vivas quando o daemon parou.
// Falha numa sessão a encerra com o motivo; as demais seguem. Devolve quantas voltaram.
//
// Plano 18: a sessão que estava trabalhando (ativa) recebe sozinha uma mensagem de retomada, uma vez por
// reinício e no máximo MaxRetomadasPorHora vezes por hora; a que esperava o dono (precisa_voce) recebe a
// mensagem que reapresenta o pedido (o reinício o cancelou); a que já estava parada volta como estava.
func (m *Manager) RestoreOnStart(ctx context.Context) (restored int, errs []error) {
	alive, err := m.st.ListAlive(ctx)
	if err != nil {
		return 0, []error{err}
	}
	for _, s := range alive {
		resume := m.canResume(s)
		prompt, limited := "", false
		if resume {
			prompt, limited = m.mensagemDeRetomada(ctx, s)
		}
		// O auto_resume é o contador do limite por hora: grava ANTES de enviar. Sem conseguir gravar, a sessão
		// volta sem a mensagem (senão um laço de reinícios mandaria prompt sem limite).
		if prompt != "" {
			if err := m.st.AddEvent(ctx, s.ID, EventoRetomadaAuto, fmt.Sprintf(`{"was":%q}`, s.Status), store.Now()); err != nil {
				log.Printf("podiumd: sessão %s volta sem mensagem de retomada: não consegui registrar a retomada: %v", s.ID, err)
				prompt = ""
			}
		}
		if err := m.start(ctx, s, resume, prompt, false, true); err != nil {
			m.endWithReason(ctx, s.ID, "não voltou após reinício: "+err.Error())
			errs = append(errs, fmt.Errorf("sessão %s: %w", s.ID, err))
			continue
		}
		restored++
		if s.Status == api.StatusParada && s.StoppedReason == StopErroAPI {
			m.rearmarRecuo(ctx, s) // plano 42: o daemon caiu no meio do recuo
		}
		if s.Status == api.StatusParada && s.StoppedReason == StopLimiteConta {
			m.rearmarRetomadaCota(ctx, s) // plano 144: o agendamento está no banco; o timer em memória se perdeu
		}
		if limited {
			_ = m.st.SetStoppedReason(ctx, s.ID, StopLimiteRetomadas)
			if out, err := m.get(ctx, s.ID); err == nil {
				m.emit(api.EventSessionUpdated, out)
			}
			_ = m.st.AddEvent(ctx, s.ID, "auto_resume_limit", fmt.Sprintf(`{"was":%q,"max_per_hour":%d}`, s.Status, MaxRetomadasPorHora), store.Now())
			log.Printf("podiumd: sessão %s ficou parada: já teve %d retomadas automáticas na última hora", s.ID, MaxRetomadasPorHora)
		}
	}
	for _, s := range alive { // plano 54: pedido do dono que ficou só no banco (o gatilho em memória morreu com o daemon) volta à fila da mãe
		if s.Orchestrator {
			m.AvisarPedidoDono(ctx, s.ID)
		}
	}
	return restored, errs
}

// mensagemDeRetomada decide o que dizer à sessão que volta do reinício. "" = nada (voltou como estava);
// limited = devia receber mensagem mas já gastou as retomadas da hora.
func (m *Manager) mensagemDeRetomada(ctx context.Context, s store.Session) (msg string, limited bool) {
	switch s.Status {
	case api.StatusAtiva:
		msg = MensagemRetomada
	case api.StatusPrecisaVoce:
		if ok, _ := m.aprovacaoPendente(ctx, s.ID); ok {
			return "", false // plano 12: espera a decisão do dono sobre um esforço; o pedido nunca foi perdido
		}
		msg = MensagemRetomadaPedido
	default:
		return "", false
	}
	since := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	n, err := m.st.CountEventsSince(ctx, s.ID, EventoRetomadaAuto, since)
	if err != nil {
		log.Printf("podiumd: não consegui contar as retomadas da sessão %s (não retomo sozinha): %v", s.ID, err)
		return "", true
	}
	if n >= MaxRetomadasPorHora {
		return "", true
	}
	return msg, false
}

// Shutdown para os processos sem encerrar as sessões no banco (elas voltam no próximo início).
func (m *Manager) Shutdown() {
	m.push.parar()
	m.ciParar()
	m.pararDreno()
	m.mu.Lock()
	m.closing = true
	procs := make([]Runner, 0, len(m.live))
	for _, l := range m.live {
		cancelarRecuo(l)
		procs = append(procs, l.proc)
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, p := range procs {
		wg.Add(1)
		go func(p Runner) { defer wg.Done(); p.Stop(m.opt.StopGrace) }(p)
	}
	wg.Wait()
}

// LiveCount diz quantos processos estão rodando (diagnóstico e testes).
func (m *Manager) LiveCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.live)
}

// checkEsforcoModelo (plano 14): o esforço tem de estar entre os que o modelo aceita no catálogo (400 claro). Modelo fora do
// catálogo ou sem a função configurada: só vale o nível conhecido (já checado).
func (m *Manager) checkEsforcoModelo(model, agent, effort string) error {
	if m.opt.EsforcosDoModelo == nil {
		return nil
	}
	lista, ok := m.opt.EsforcosDoModelo(model, agent)
	if !ok || api.EffortAceito(lista, effort) {
		return nil
	}
	return &InvalidError{fmt.Sprintf("o modelo %s não aceita o esforço %s: use %s", model, effort, strings.Join(lista, ", "))}
}
