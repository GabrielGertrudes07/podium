package session

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
)

// ChatRunner (plano 67a) é o Runner do modo chat: `claude -p --input-format stream-json --output-format stream-json`, sem
// terminal. Ele lê o NDJSON do stdout e o transforma em api.ChatEvent (o JSON bruto do claude nunca sai daqui), escreve as
// mensagens e os control_requests no stdin (serializado), e vira cada `can_use_tool` em item da fila "Precisa de você".
//
// Os formatos abaixo foram gravados com o claude real (2.1.332): ver testdata/chat/*.ndjson.

// MinChatClaude é a primeira versão do claude com tudo o que o chat precisa (control_request interrupt com recibo etc.).
const MinChatClaude = "2.1.332"

// chatCapsExigidas são as capabilities do `system/init` sem as quais o chat não funciona (interrupt com confirmação).
var chatCapsExigidas = []string{"interrupt_receipt_v1"}

// ChatAsker abre pedidos na fila "Precisa de você" (queue.Service).
type ChatAsker interface {
	Ask(ctx context.Context, sessionID string, r queue.Request) (api.QueueItem, func(context.Context) queue.Answer, error)
}

// Estados que o runner avisa ao Manager (que os traduz em status; o runner não conhece o status.Machine).
const (
	ChatStateTurnStart  = "turn_start"
	ChatStateTurnEnd    = "turn_end"
	ChatStateAskOpen    = "ask_open"
	ChatStateAskClose   = "ask_close"
	ChatStateBackground = "background"
	ChatStateDrain      = "drain"     // plano 92: a fila do dono saiu junta e abriu o turno seguinte (o Manager marca a entrada de input)
	ChatStatePermMode   = "perm_mode" // o modo de permissão real mudou (evento init/status do claude)
)

// ChatState é um aviso do runner ao Manager. Ask é o api.ChatAsk* do pedido; Background, quantas tarefas rodam.
type ChatState struct {
	Kind       string
	Ask        string
	Background int
}

// ChatOptions configura um ChatRunner.
type ChatOptions struct {
	SessionID string
	Dir       string // pasta da sessão: só artifacts dentro dela viram prévia
	Asker     ChatAsker
	OnState   func(ChatState)
	// OnArtifact (plano 67d) recebe cada artifact detectado, logo depois do evento: guarda o conteúdo daquela versão. Roda com
	// o lock do runner: não pode chamar de volta o runner.
	OnArtifact func(*api.ChatArtifactEvent)
	// OnAsk (plano 92) recebe cada pedido de decisão (item da fila e cartão) logo depois de o cartão ser emitido: é como o Manager
	// repassa à mãe, já com o conteúdo, a pergunta da executora. Roda fora do lock do runner.
	OnAsk func(api.QueueItem, *api.ChatAskEvent)
	// DrenoAtivo (plano 75e) diz se o reinício com dreno está ligado: a fila do dono não vira turno (morreria no Sair); sai pelo
	// Reter e é entregue depois da subida. Barato e sem lock do runner.
	DrenoAtivo func() bool
	// Reter guarda no dreno as mensagens que estavam na fila do chat; false = o dreno acabou no meio (o runner as envia agora).
	Reter     func([]api.ChatMessageRequest) bool
	MaxEvents int // anel; 0 = 2.000
	MaxBytes  int // anel; 0 = 4 MB
	Now       func() time.Time
	// Caps substitui chatCapsExigidas (teste).
	Caps []string
	// Historico (plano 67f) é o arquivo de sessão (jsonl) do claude de onde o anel é semeado antes de o processo falar: sessão
	// retomada, movida, renovada ou forkada abre o chat com a conversa anterior. Vazio = começa em branco.
	Historico string
}

// ChatRunner implementa Runner.
type ChatRunner struct {
	opt   ChatOptions
	cmd   *exec.Cmd
	stdin io.WriteCloser
	wmu   sync.Mutex // serializa escritas no stdin (uma linha por vez)

	ctx    context.Context // fecha com a morte do processo: solta os pedidos pendentes
	cancel context.CancelFunc
	done   chan struct{}

	mu            sync.Mutex // tudo abaixo e o anel
	ultimoEv      time.Time  // plano 28: quando o claude emitiu algo pela última vez (mede só o ritmo; "mãe presa em ativa")
	exit          int
	dead          bool
	stopping      bool
	seq           int64
	semeados      int64 // últimos seq que vieram do jsonl (0 = nada semeado): o seq de outro runner cai nessa faixa
	ring          *chatRing
	subs          map[*ChatSub]struct{}
	turn          int
	active        bool
	turnStart     time.Time
	custoAcum     float64 // total_cost_usd do último result (acumulado do processo): o custo do turno é a diferença
	interruptSent bool
	permMode      string // permissionMode do último init/status do claude ("" = ainda não veio)
	thinking      int
	tools         map[string]*chatTool
	artPend       map[string][]string // tool_use id → caminhos gravados
	arts          map[string]*artEstado
	artSnap       map[string]artSnap // plano 27: .podium/artifacts/ na última conferência (mudanças de comandos de shell sem redirecionamento)
	idem          map[string]struct{}
	idemOrder     []string
	reqs          map[string]chan chatCtl
	reqN          int
	asks          map[string]*chatAsk
	states        []ChatState
	claudeSession string
	errTail       []byte
	capsOK        bool
	queue         []chatPend // plano 92: mensagens do dono que esperam o turno fechar (memória do runner: vive com o processo)
	queueVer      int64
	paraReter     []api.ChatMessageRequest // plano 75e: fila retirada do runner porque o dreno está ligado; o chamador entrega ao dreno fora do lock
}

type chatTool struct {
	name  string
	input json.RawMessage
}

type chatAsk struct {
	cancel   context.CancelFunc
	byClaude bool // o claude cancelou o pedido (control_cancel_request): não há a quem responder
}

type chatCtl struct {
	ok   bool
	body json.RawMessage
	err  string
	code string
}

var _ Runner = (*ChatRunner)(nil)

// StartChat sobe o claude em modo chat. Não espera o `system/init`: o claude só o emite com a primeira mensagem; a checagem de
// capabilities acontece nele (erro fatal "chat_unsupported" e o processo é parado).
func StartChat(c Command, opt ChatOptions) (*ChatRunner, error) {
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Dir = c.Dir
	cmd.Env = childEnv(os.Environ(), c.Env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // o filho lidera um grupo: Stop derruba os netos junto
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return newChatRunner(cmd, stdin, stdout, stderr, opt), nil
}

func newChatRunner(cmd *exec.Cmd, stdin io.WriteCloser, stdout, stderr io.Reader, opt ChatOptions) *ChatRunner {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if len(opt.Caps) == 0 {
		opt.Caps = chatCapsExigidas
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &ChatRunner{
		opt: opt, cmd: cmd, stdin: stdin, ctx: ctx, cancel: cancel, done: make(chan struct{}),
		ring: newChatRing(opt.MaxEvents, opt.MaxBytes), subs: map[*ChatSub]struct{}{},
		tools: map[string]*chatTool{}, artPend: map[string][]string{}, arts: map[string]*artEstado{},
		idem: map[string]struct{}{}, reqs: map[string]chan chatCtl{}, asks: map[string]*chatAsk{},
	}
	r.artSnap = instantaneoArtifacts(opt.Dir)
	r.semear(opt.Historico) // antes de qualquer goroutine: o seq do processo novo continua depois do histórico
	errDone := make(chan struct{})
	go func() {
		defer close(errDone)
		r.readStderr(stderr)
	}()
	go func() {
		r.readLoop(stdout)
		<-errDone
		code := 0
		if err := cmd.Wait(); err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			} else {
				code = -1
			}
		}
		r.finish(code)
	}()
	return r
}

// ---- Runner ----

// Write: o chat não aceita bytes soltos (use Send).
func (r *ChatRunner) Write([]byte) (int, error) { return 0, ErrNoTerminal }

// Interrupt para o turno em andamento (sem encerrar a sessão) e só volta depois da confirmação do claude.
func (r *ChatRunner) Interrupt() error {
	_, err := r.InterruptTurn()
	return err
}

func (r *ChatRunner) Done() <-chan struct{} { return r.done }

func (r *ChatRunner) Exited() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

func (r *ChatRunner) ExitCode() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.exit
}

func (r *ChatRunner) PID() int { return r.cmd.Process.Pid }

// Stop pede o fim ao grupo (SIGTERM) e, passado grace, força (SIGKILL). Bloqueia até terminar; idempotente.
func (r *ChatRunner) Stop(grace time.Duration) {
	r.mu.Lock()
	r.stopping = true
	r.mu.Unlock()
	if r.Exited() {
		return
	}
	pid := r.cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	select {
	case <-r.done:
		return
	case <-time.After(grace):
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	<-r.done
}

// Busy diz se há turno em andamento.
func (r *ChatRunner) Busy() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active
}

// QuietFor (plano 28) diz há quanto tempo o claude não emite evento nenhum (texto, ferramenta, resultado); ok=false se ainda não emitiu.
func (r *ChatRunner) QuietFor() (time.Duration, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ultimoEv.IsZero() {
		return 0, false
	}
	return time.Since(r.ultimoEv), true
}

// ClaudeSessionID é o session_id que o claude informou no `system/init` ("" até a primeira mensagem).
func (r *ChatRunner) ClaudeSessionID() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.claudeSession
}

// ---- eventos e assinantes ----

// emitLocked numera, guarda no anel e entrega aos assinantes. Quem chama segura r.mu.
func (r *ChatRunner) emitLocked(ev api.ChatEvent) api.ChatEvent {
	r.seq++
	r.ultimoEv = time.Now()
	ev.Seq = r.seq
	ev.TS = r.opt.Now().UTC().Format(time.RFC3339Nano)
	if ev.Turn == 0 && r.active {
		ev.Turn = r.turn
	}
	if ev.Kind == api.ChatMessage && ev.Role == "assistant" {
		r.ring.dropKind(api.ChatTextDelta) // o `message` é o definitivo: os pedaços já não servem a quem reconecta
	}
	r.ring.add(ev)
	for s := range r.subs {
		select {
		case s.C <- ev:
		default: // consumidor lento: solta (ele reconecta com o último seq que viu)
			delete(r.subs, s)
			close(s.C)
		}
	}
	return ev
}

func (r *ChatRunner) emit(ev api.ChatEvent) {
	r.mu.Lock()
	r.emitLocked(ev)
	r.mu.Unlock()
	r.flushStates()
}

func (r *ChatRunner) stateLocked(s ChatState) { r.states = append(r.states, s) }

// flushStates entrega ao Manager, fora do lock, os avisos acumulados (na ordem).
func (r *ChatRunner) flushStates() {
	if r.opt.OnState == nil {
		r.mu.Lock()
		r.states = nil
		r.mu.Unlock()
		return
	}
	for {
		r.mu.Lock()
		if len(r.states) == 0 {
			r.mu.Unlock()
			return
		}
		s := r.states[0]
		r.states = r.states[1:]
		r.mu.Unlock()
		r.opt.OnState(s)
	}
}

// Subscribe devolve o que o cliente ainda não viu (seq > since; since 0 = tudo o que o anel guarda), o aviso de gap quando o
// que ele pediu já saiu do anel e o canal com os eventos seguintes, sem perder nem repetir (tudo sob o mesmo lock). Em runner
// já terminado, C vem fechado.
func (r *ChatRunner) Subscribe(since int64) ([]api.ChatEvent, *api.ChatGapEvent, *ChatSub) {
	r.mu.Lock()
	defer r.mu.Unlock()
	back, gap := r.ring.since(since, r.seq)
	// o seq é de cada runner: um cliente que vem de outro runner (reinício, mover, troca de modo) traz um `since` que não vale
	// aqui. Maior que o último seq daqui, ou antes do fim do que foi semeado do jsonl, vira gap: o app recarrega a conversa.
	if gap == nil && since > 0 && (since > r.seq || since < r.semeados) {
		oldest := int64(1)
		if len(r.ring.entries) > 0 {
			oldest = r.ring.entries[0].ev.Seq
		}
		gap = &api.ChatGapEvent{OldestSeq: oldest, LastSeq: r.seq}
	}
	if r.queueVer > 0 {
		back = append(back, r.queueSnapshotLocked(api.QueueSnapshot)) // quem conecta (ou reconecta) vê a fila como ela está
	}
	s := &ChatSub{C: make(chan api.ChatEvent, chatSubBuffer), r: r}
	if r.dead {
		close(s.C)
	} else {
		r.subs[s] = struct{}{}
	}
	return back, gap, s
}

// History devolve os eventos consolidados que o anel ainda guarda (sem os text_delta), do mais antigo ao mais novo.
func (r *ChatRunner) History() []api.ChatEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []api.ChatEvent
	for _, e := range r.ring.entries {
		if e.ev.Kind != api.ChatTextDelta && e.ev.Kind != api.ChatGap {
			out = append(out, e.ev)
		}
	}
	return out
}

// LastSeq é o último seq emitido.
func (r *ChatRunner) LastSeq() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seq
}

// ---- escrita ----

func (r *ChatRunner) writeLine(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	r.wmu.Lock()
	defer r.wmu.Unlock()
	if r.Exited() {
		return errors.New("o processo do chat já terminou")
	}
	_, err = r.stdin.Write(b)
	return err
}

// ctl manda um control_request e espera a confirmação (control_response com o mesmo request_id).
func (r *ChatRunner) ctl(subtype string, extra map[string]any, timeout time.Duration) (chatCtl, error) {
	r.mu.Lock()
	if r.dead {
		r.mu.Unlock()
		return chatCtl{}, errors.New("o processo do chat já terminou")
	}
	r.reqN++
	id := fmt.Sprintf("podium-%d", r.reqN)
	ch := make(chan chatCtl, 1)
	r.reqs[id] = ch
	r.mu.Unlock()
	drop := func() {
		r.mu.Lock()
		delete(r.reqs, id)
		r.mu.Unlock()
	}
	req := map[string]any{"subtype": subtype}
	for k, v := range extra {
		req[k] = v
	}
	if err := r.writeLine(map[string]any{"type": "control_request", "request_id": id, "request": req}); err != nil {
		drop()
		return chatCtl{}, err
	}
	select {
	case c := <-ch:
		return c, nil
	case <-time.After(timeout):
		drop()
		return chatCtl{}, fmt.Errorf("o claude não confirmou %q em %s", subtype, timeout)
	case <-r.done:
		return chatCtl{}, errors.New("o processo do chat terminou antes de confirmar")
	}
}

// Send entrega uma mensagem ao claude na hora (uso interno do daemon: prompt inicial, linhas [Podium]). É idempotente por ClientID:
// repetir não envia de novo. Com turno em andamento a mensagem entra na fila do próprio claude (Queued=true) e vira turno quando o
// atual acabar. A mensagem do DONO vem por SendOrQueue (fila do daemon, com cancelar).
func (r *ChatRunner) Send(req api.ChatMessageRequest) (api.ChatMessageResponse, error) {
	return r.send(req, false)
}

// SendOrQueue (plano 92) é o Send da mensagem do dono: com turno em andamento ela NÃO vai ao claude, fica na fila do daemon
// (cancelável) e sai junto com as outras pendentes, numa mensagem só, quando o turno fecha. Decidir "há turno?" e entrar na fila
// é um passo só sob o lock: duas mensagens simultâneas não se invertem nem duplicam.
func (r *ChatRunner) SendOrQueue(req api.ChatMessageRequest) (api.ChatMessageResponse, error) {
	return r.send(req, true)
}

// chatPend é uma mensagem do dono esperando na fila.
type chatPend struct {
	id     string
	req    api.ChatMessageRequest
	blocks []imgBlock
	text   string
	ts     string
}

func (r *ChatRunner) send(req api.ChatMessageRequest, enfileira bool) (api.ChatMessageResponse, error) {
	res := api.ChatMessageResponse{ClientID: req.ClientID}
	if req.ClientID == "" || len(req.ClientID) > 100 {
		return res, errors.New("client_id é obrigatório (até 100 bytes)")
	}
	blocks, text, err := montarMensagem(req)
	if err != nil {
		return res, err
	}
	r.mu.Lock()
	if r.dead {
		r.mu.Unlock()
		return res, errors.New("o processo do chat já terminou")
	}
	if _, dup := r.idem[req.ClientID]; dup {
		r.mu.Unlock()
		res.Duplicate = true
		return res, nil
	}
	r.idem[req.ClientID] = struct{}{}
	r.idemOrder = append(r.idemOrder, req.ClientID)
	if len(r.idemOrder) > 2000 {
		delete(r.idem, r.idemOrder[0])
		r.idemOrder = r.idemOrder[1:]
	}
	if enfileira && r.active {
		r.queue = append(r.queue, chatPend{id: req.ClientID, req: req, blocks: blocks, text: text, ts: r.opt.Now().UTC().Format(time.RFC3339Nano)})
		r.emitQueueLocked(api.QueueEnqueued, req.ClientID)
		r.mu.Unlock()
		res.Queued, res.ID = true, req.ClientID
		return res, nil
	}
	res.Queued = r.active
	content, apiBlocks := conteudoMensagem(text, blocks)
	r.beginTurnLocked()
	r.emitLocked(api.ChatEvent{Kind: api.ChatMessage, Role: "user", Blocks: apiBlocks})
	r.mu.Unlock()
	r.flushStates()
	if err := r.writeUser(content); err != nil {
		r.mu.Lock()
		delete(r.idem, req.ClientID) // não entrou: o app pode reenviar com o mesmo client_id
		r.mu.Unlock()
		r.emit(api.ChatEvent{Kind: api.ChatError, Error: &api.ChatErrorEvent{Code: "message_not_delivered", Message: "A mensagem não chegou ao agente: " + err.Error()}})
		return res, err
	}
	return res, nil
}

// conteudoMensagem monta o content do stdin e os blocos do evento a partir do texto e das imagens.
func conteudoMensagem(text string, blocks []imgBlock) ([]map[string]any, []api.ChatBlock) {
	content := make([]map[string]any, 0, len(blocks)+1)
	apiBlocks := make([]api.ChatBlock, 0, len(blocks)+1)
	if strings.TrimSpace(text) != "" {
		content = append(content, map[string]any{"type": "text", "text": text})
		apiBlocks = append(apiBlocks, api.ChatBlock{Type: api.BlockText, Text: text})
	}
	for _, b := range blocks {
		content = append(content, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": b.MediaType, "data": b.Data}})
		apiBlocks = append(apiBlocks, api.ChatBlock{Type: api.BlockImage, MediaType: b.MediaType, Data: b.Data})
	}
	return content, apiBlocks
}

func (r *ChatRunner) writeUser(content []map[string]any) error {
	return r.writeLine(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})
}

// CancelQueued tira uma mensagem da fila (DELETE /messages/{id}). false: ela não está (já saiu ou já foi cancelada).
func (r *ChatRunner) CancelQueued(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, p := range r.queue {
		if p.id == id {
			r.queue = append(r.queue[:i:i], r.queue[i+1:]...)
			r.emitQueueLocked(api.QueueCanceled, id)
			return true
		}
	}
	return false
}

// QueueLen diz quantas mensagens do dono esperam o turno fechar.
func (r *ChatRunner) QueueLen() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.queue)
}

// queueSnapshotLocked é o retrato da fila (nunca nil: o JSON leva []).
func (r *ChatRunner) queueSnapshotLocked(action string, ids ...string) api.ChatEvent {
	items := make([]api.ChatQueued, 0, len(r.queue))
	for _, p := range r.queue {
		q := api.ChatQueued{ID: p.id, Text: p.req.Text, TS: p.ts}
		for _, a := range p.req.Anexos {
			q.Anexos = append(q.Anexos, api.ChatQueuedAnexo{Name: a.Name, MediaType: a.MediaType, Path: a.Path})
		}
		items = append(items, q)
	}
	return api.ChatEvent{Kind: api.ChatQueue, TS: r.opt.Now().UTC().Format(time.RFC3339Nano), Queue: &api.ChatQueueEvent{Action: action, Version: r.queueVer, IDs: ids, Items: items}}
}

// emitQueueLocked sobe a versão e entrega o retrato aos assinantes. Fora do anel e sem seq (ver ChatQueueEvent).
func (r *ChatRunner) emitQueueLocked(action string, ids ...string) {
	r.queueVer++
	ev := r.queueSnapshotLocked(action, ids...)
	r.broadcastLocked(ev)
}

func (r *ChatRunner) broadcastLocked(ev api.ChatEvent) {
	for s := range r.subs {
		select {
		case s.C <- ev:
		default: // consumidor lento: solta (ele reconecta e recebe o retrato da fila de novo)
			delete(r.subs, s)
			close(s.C)
		}
	}
}

// drainQueueLocked roda quando o turno fecha, ainda sob o lock: as pendentes viram UMA mensagem para o agente e um evento de histórico por pendente (textos em ordem, separados por
// linha em branco; imagens na ordem) e o turno seguinte abre aqui mesmo, antes de soltar o lock, para uma mensagem nova não
// furar a fila. Devolve o content a escrever no stdin (fora do lock) ou nil se não havia fila.
func (r *ChatRunner) drainQueueLocked() []map[string]any {
	if len(r.queue) == 0 {
		return nil
	}
	if r.opt.DrenoAtivo != nil && r.opt.DrenoAtivo() { // plano 75e: turno novo não abre com o dreno ligado
		ids := make([]string, 0, len(r.queue))
		for _, p := range r.queue {
			ids = append(ids, p.id)
			r.paraReter = append(r.paraReter, p.req)
			delete(r.idem, p.id) // a entrega depois do dreno reenvia com o mesmo client_id: não pode ser Duplicate
		}
		r.queue = nil
		r.emitQueueLocked(api.QueueCanceled, ids...)
		return nil
	}
	var partes []string
	var imgs []imgBlock
	ids := make([]string, 0, len(r.queue))
	var porMensagem [][]api.ChatBlock // plano 167: cada pendente vira um evento (uma bolha) no histórico; ao agente vai UMA mensagem
	for _, p := range r.queue {
		t := strings.TrimSpace(p.text)
		if t != "" {
			partes = append(partes, t)
		}
		imgs = append(imgs, p.blocks...)
		ids = append(ids, p.id)
		if _, bl := conteudoMensagem(t, p.blocks); len(bl) > 0 {
			porMensagem = append(porMensagem, bl)
		}
	}
	r.queue = nil
	content, apiBlocks := conteudoMensagem(strings.Join(partes, "\n\n"), imgs)
	r.beginTurnLocked()
	if len(porMensagem) == 0 {
		porMensagem = [][]api.ChatBlock{apiBlocks}
	}
	for _, bl := range porMensagem {
		r.emitLocked(api.ChatEvent{Kind: api.ChatMessage, Role: "user", Blocks: bl})
	}
	r.emitQueueLocked(api.QueueSent, ids...)
	return content
}

// reterFila entrega ao dreno (fora do lock) o que drainQueueLocked tirou da fila. Se o dreno acabou no meio, envia agora.
func (r *ChatRunner) reterFila() {
	r.mu.Lock()
	reqs := r.paraReter
	r.paraReter = nil
	r.mu.Unlock()
	if len(reqs) == 0 {
		return
	}
	if r.opt.Reter != nil && r.opt.Reter(reqs) {
		return
	}
	for _, q := range reqs {
		if _, err := r.SendOrQueue(q); err != nil {
			r.emit(api.ChatEvent{Kind: api.ChatError, Error: &api.ChatErrorEvent{Code: "message_not_delivered", Message: "Uma mensagem da fila não chegou ao agente: " + err.Error()}})
		}
	}
}

// entregarFila escreve no stdin a mensagem combinada que drainQueueLocked montou.
func (r *ChatRunner) entregarFila(content []map[string]any) {
	if content == nil {
		return
	}
	r.flushStates()
	if err := r.writeUser(content); err != nil {
		r.emit(api.ChatEvent{Kind: api.ChatError, Error: &api.ChatErrorEvent{Code: "message_not_delivered", Message: "As mensagens da fila não chegaram ao agente: " + err.Error()}})
	}
}

type imgBlock struct{ MediaType, Data string }

var tiposImagem = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

const maxImagemChat = 8 << 20 // decodificada

// montarMensagem separa o texto (com os caminhos de anexos que não são imagem) dos blocos de imagem.
func montarMensagem(req api.ChatMessageRequest) ([]imgBlock, string, error) {
	text := req.Text
	var imgs []imgBlock
	for _, a := range req.Anexos {
		switch {
		case a.Data != "":
			if !tiposImagem[a.MediaType] {
				return nil, "", fmt.Errorf("anexo %q: tipo de imagem não aceito (%s)", a.Name, a.MediaType)
			}
			raw, err := base64.StdEncoding.DecodeString(a.Data)
			if err != nil {
				return nil, "", fmt.Errorf("anexo %q: base64 inválido", a.Name)
			}
			if len(raw) > maxImagemChat {
				return nil, "", fmt.Errorf("anexo %q: imagem maior que %d MB", a.Name, maxImagemChat>>20)
			}
			imgs = append(imgs, imgBlock{a.MediaType, a.Data})
		case a.Path != "":
			text += "\n\n[Anexo: " + a.Path + "]"
		}
	}
	if strings.TrimSpace(text) == "" && len(imgs) == 0 {
		return nil, "", errors.New("mensagem vazia")
	}
	return imgs, text, nil
}

// InterruptTurn interrompe o turno em andamento e só devolve true depois de o claude confirmar. false: não havia turno. Os
// pedidos que esperavam o dono fecham negados com o motivo "interrompido".
func (r *ChatRunner) InterruptTurn() (bool, error) {
	r.mu.Lock()
	if !r.active {
		r.mu.Unlock()
		return false, nil
	}
	r.interruptSent = true
	pend := make([]*chatAsk, 0, len(r.asks))
	for _, a := range r.asks {
		pend = append(pend, a)
	}
	r.mu.Unlock()
	for _, a := range pend {
		a.cancel()
	}
	c, err := r.ctl("interrupt", nil, 10*time.Second)
	if err != nil {
		return false, err
	}
	if !c.ok {
		return false, fmt.Errorf("o claude recusou a interrupção: %s", c.err)
	}
	return true, nil
}

// SetModel troca o modelo da sessão viva (control_request set_model); erro com a causa quando o claude recusa.
func (r *ChatRunner) SetModel(model string) error {
	c, err := r.ctl("set_model", map[string]any{"model": model}, 10*time.Second)
	if err != nil {
		return err
	}
	if !c.ok {
		return fmt.Errorf("o claude recusou o modelo %q: %s", model, c.err)
	}
	return nil
}

// PermissionMode é o modo de permissão real do claude (vindo do stream), "" enquanto não veio.
func (r *ChatRunner) PermissionMode() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.permMode
}

// setPermMode guarda o modo dos eventos init/status e avisa o Manager quando muda.
func (r *ChatRunner) setPermMode(mode string) {
	if mode == "" {
		return
	}
	r.mu.Lock()
	if r.permMode != mode {
		r.permMode = mode
		r.stateLocked(ChatState{Kind: ChatStatePermMode})
	}
	r.mu.Unlock()
}

// SetPermissionMode troca o modo de permissão da sessão viva (control_request set_permission_mode); erro com a causa quando o
// claude recusa (ex.: bypassPermissions sem a sessão ter sido aberta com a opção liberada).
func (r *ChatRunner) SetPermissionMode(mode string) error {
	c, err := r.ctl("set_permission_mode", map[string]any{"mode": mode}, 10*time.Second)
	if err != nil {
		return err
	}
	if !c.ok {
		return fmt.Errorf("o claude recusou o modo %q: %s", mode, c.err)
	}
	r.setPermMode(mode)
	return nil
}

// ---- leitura ----

func (r *ChatRunner) readStderr(rd io.Reader) {
	buf := make([]byte, 4096)
	for {
		n, err := rd.Read(buf)
		if n > 0 {
			r.mu.Lock()
			r.errTail = append(r.errTail, buf[:n]...)
			if len(r.errTail) > 4096 {
				r.errTail = append([]byte(nil), r.errTail[len(r.errTail)-4096:]...)
			}
			r.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

const maxLinhaChat = 64 << 20

func (r *ChatRunner) readLoop(rd io.Reader) {
	br := bufio.NewReaderSize(rd, 1<<20)
	var acc []byte
	for {
		chunk, err := br.ReadSlice('\n')
		if len(acc)+len(chunk) <= maxLinhaChat {
			acc = append(acc, chunk...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if line := bytes.TrimSpace(acc); len(line) > 0 {
			r.handleLine(line)
		}
		acc = acc[:0]
		if err != nil {
			return
		}
	}
}

// finish roda quando o processo termina: fecha o turno aberto, solta os pedidos e os assinantes.
func (r *ChatRunner) finish(code int) {
	r.mu.Lock()
	r.exit = code
	r.dead = true
	if r.active {
		te := &api.ChatTurnEndEvent{OK: false, Interrupted: r.interruptSent, DurationMS: r.opt.Now().Sub(r.turnStart).Milliseconds()}
		r.emitLocked(api.ChatEvent{Kind: api.ChatTurnEnd, TurnEnd: te})
		r.active = false
		r.stateLocked(ChatState{Kind: ChatStateTurnEnd})
	}
	if n := len(r.queue); n > 0 {
		ids := make([]string, 0, n)
		for _, p := range r.queue {
			ids = append(ids, p.id)
		}
		r.queue = nil
		r.emitQueueLocked(api.QueueLost, ids...)
		r.emitLocked(api.ChatEvent{Kind: api.ChatError, Error: &api.ChatErrorEvent{Code: "queue_lost", Message: fmt.Sprintf("%d mensagem(ns) na fila não foram entregues: o agente terminou antes de o turno fechar. Reenvie.", n)}})
	}
	if !r.stopping {
		msg := fmt.Sprintf("O processo do chat terminou sozinho (código %d).", code)
		if tail := strings.TrimSpace(string(r.errTail)); tail != "" {
			msg += " " + clipTexto(MaskSecrets(tail), 500)
		}
		r.emitLocked(api.ChatEvent{Kind: api.ChatError, Error: &api.ChatErrorEvent{Code: "process_died", Message: msg, Fatal: true}})
	}
	for id, ch := range r.reqs {
		delete(r.reqs, id)
		close(ch)
	}
	for s := range r.subs {
		delete(r.subs, s)
		close(s.C)
	}
	r.mu.Unlock()
	r.cancel() // solta os pedidos pendentes (fecham negados "interrompido")
	r.flushStates()
	close(r.done)
}

// beginTurnLocked abre o turno se não houver um aberto.
func (r *ChatRunner) beginTurnLocked() {
	if r.active {
		return
	}
	r.active = true
	r.turn++
	r.turnStart = r.opt.Now()
	r.interruptSent = false
	r.thinking = 0
	r.emitLocked(api.ChatEvent{Kind: api.ChatTurnStart, Turn: r.turn})
	r.stateLocked(ChatState{Kind: ChatStateTurnStart})
}

func clipTexto(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := s[:n]
	for !utf8.ValidString(cut) && len(cut) > 0 {
		cut = cut[:len(cut)-1]
	}
	return cut + "…"
}
