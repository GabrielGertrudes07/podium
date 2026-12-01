package session

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Integração do ChatRunner com o Manager (plano 67a): subir a sessão em modo chat, a API de mensagens e a troca de modo.

// ErrNotChat: a operação é do modo chat e a sessão roda em terminal.
var ErrNotChat = errors.New("a sessão não está em modo chat")

// modoPadrao é o modo de uma sessão nova sem `mode` (plano 67c, Q5): chat para Claude quando o daemon o aceita (ChatPadrao) e o
// claude instalado tem o protocolo; senão terminal, com a causa no log (o campo Session.mode mostra o que ficou valendo). Só o
// PADRÃO cai para o terminal: pedir `mode: "chat"` de propósito continua dando 424 com a causa.
func (m *Manager) modoPadrao(req api.CreateSessionRequest) string {
	if m.opt.ChatPadrao == nil || !m.opt.ChatEnabled || req.Agent != api.AgentClaude {
		return api.ModeTerminal
	}
	if err := m.opt.ChatPadrao(); err != nil {
		log.Printf("podiumd: sessão nova abre em terminal (o chat é o padrão, mas não dá agora): %v", err)
		return api.ModeTerminal
	}
	return api.ModeChat
}

// historicoDoChat é o jsonl que semeia o anel do chat: o da própria conversa (retomada, mover, reinício, troca de modo) ou, no
// fork que ainda não gravou nada, o da conversa de origem. "" = chat em branco.
func (m *Manager) historicoDoChat(ctx context.Context, x store.Session) string {
	if m.opt.Transcript == nil || x.Agent != api.AgentClaude {
		return ""
	}
	if p := m.opt.Transcript(x); p != "" {
		return p
	}
	if x.ForkedFrom != nil {
		return m.forkSource(ctx, *x.ForkedFrom)
	}
	if v, ok := m.forkArq.Load(x.ID); ok {
		return v.(string)
	}
	return ""
}

// startChat sobe a sessão em modo chat. É o ramo do startX: mesmo registro em m.live, mesmo watch, mas o runner é um ChatRunner
// e o prompt inicial (ou a mensagem de retomada) entra como mensagem, não como tecla.
func (m *Manager) startChat(ctx context.Context, x store.Session, cmd Command, prompt string, guarded, restored, quiet bool, started time.Time, revoke func()) error {
	if !m.opt.ChatEnabled {
		revoke()
		return &ChatUnsupportedError{"o modo chat está desligado neste daemon (o podiumd foi iniciado com PODIUM_CHAT=0 ou é uma versão antiga: reinicie-o sem isso)"}
	}
	if m.opt.ChatCheck != nil {
		if err := m.opt.ChatCheck(cmd.Path); err != nil {
			revoke()
			return err
		}
	}
	var lp atomic.Pointer[live]
	r, err := StartChat(cmd, ChatOptions{SessionID: x.ID, Dir: x.Folder, Asker: m.opt.ChatAsker, Historico: m.historicoDoChat(ctx, x),
		OnState:    func(s ChatState) { m.chatState(x.ID, lp.Load(), s) },
		DrenoAtivo: m.drenoAtivo,
		Reter:      func(reqs []api.ChatMessageRequest) bool { return m.reterFilaChat(context.Background(), x.ID, reqs) },
		OnArtifact: func(a *api.ChatArtifactEvent) { m.guardarVersaoArtifact(x.ID, x.Folder, a) },
		OnAsk:      func(it api.QueueItem, ask *api.ChatAskEvent) { m.PerguntaDeFilha(it, ask) }})
	if err != nil {
		revoke()
		return err
	}
	l := &live{proc: r, ready: make(chan struct{}), guarded: guarded, started: started, restored: restored, quiet: quiet}
	lp.Store(l)
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		revoke()
		r.Stop(m.opt.StopGrace)
		return errors.New("daemon encerrando")
	}
	if old := m.live[x.ID]; old != nil && !old.proc.Exited() {
		m.mu.Unlock()
		r.Stop(m.opt.StopGrace) // nunca dois agentes na mesma sessão
		return errors.New("a sessão já tem um processo vivo")
	}
	m.live[x.ID] = l
	m.mu.Unlock()
	m.apply(ctx, x.ID, l, status.Event{Kind: status.ProcessStarted})
	l.readyOnce.Do(func() { close(l.ready) }) // sem TUI para esperar: o chat está pronto para receber mensagem
	if prompt != "" {
		m.apply(ctx, x.ID, l, status.Event{Kind: status.InputSent})
		go func() {
			if _, err := r.Send(api.ChatMessageRequest{ClientID: "podium-start-" + x.ID + "-" + api.NewUUIDv7(), Text: prompt}); err != nil {
				return // o processo morreu: o watch encerra a sessão
			}
		}()
	}
	go m.watch(x.ID, l)
	return nil
}

// chatState traduz os avisos do runner em status. Só o pedido de decisão passa por aqui; o fim do turno vem dos hooks
// (Stop carrega o erro de API que a retomada automática lê), então o runner não o repete.
func (m *Manager) chatState(id string, l *live, s ChatState) {
	if l == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	switch s.Kind {
	case ChatStateTurnEnd:
		m.fimDeTurnoDoChat(id, l)
	case ChatStateAskOpen:
		m.apply(ctx, id, l, status.Event{Kind: status.Permission})
	case ChatStateAskClose:
		m.apply(ctx, id, l, status.Event{Kind: status.PostTool})
	case ChatStateDrain: // a fila do dono saiu junta e abriu o turno seguinte
		m.apply(ctx, id, l, status.Event{Kind: status.InputSent})
	case ChatStatePermMode:
		if out, err := m.get(ctx, id); err == nil {
			m.emit(api.EventSessionUpdated, out)
		}
	}
}

// fimDeTurnoDoChat (plano 19) é a rede de segurança do fim de turno: o `result` do stream-json é evento do próprio agente (não leitura
// de tela). Normalmente o hook Stop chega logo depois e decide (inclusive o erro de API). Se passar a graça sem o Stop (nem um
// UserPrompt, que abre outro turno) e o runner continuar sem turno, o daemon aplica o Stop. Sem isso, hook que não chega (socket de hooks
// morto, hook que falha) deixava a sessão "ativa" para sempre.
//
// Plano 55: PreTool/PostTool na graça (de ferramenta do turno que acabava de fechar, ou um PostTool atrasado) não desarmam a rede: ela
// reagenda (até fimTentativasChat vezes, enquanto chegarem hooks) e só então aplica o Stop. Antes qualquer hook desarmava e, se o Stop nunca viesse, "ativa" para sempre.
const fimTentativasChat = 3

func (m *Manager) fimDeTurnoDoChat(id string, l *live) {
	m.mu.Lock()
	base := l.turnoVisto
	if l.baseTurno == base { // nenhum hook desde a entrada do input: o `result` veio sozinho (HooksSilenciosos, plano 55)
		l.resultSemHook = time.Now()
	}
	fim := l.fimVisto
	m.mu.Unlock()
	m.armarFimDeTurnoDoChat(id, l, fim, base, 1)
}

func (m *Manager) armarFimDeTurnoDoChat(id string, l *live, fimBase, turnoBase uint64, tentativa int) {
	grace := m.opt.ChatFimGrace
	if grace <= 0 {
		grace = 4 * time.Second
	}
	time.AfterFunc(grace, func() {
		if m.fechando() || l.proc.Exited() {
			return
		}
		if r, ok := l.proc.(*ChatRunner); ok && r.Busy() {
			return // um turno novo já começou
		}
		m.mu.Lock()
		visto := l.fimVisto != fimBase // Stop ou UserPrompt chegou: ele é quem manda
		turnoAgora := l.turnoVisto
		m.mu.Unlock()
		if visto {
			return
		}
		if turnoAgora != turnoBase && tentativa < fimTentativasChat {
			m.armarFimDeTurnoDoChat(id, l, fimBase, turnoAgora, tentativa+1) // só PreTool/PostTool: o Stop pode ainda vir
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		m.apply(ctx, id, l, status.Event{Kind: status.Stop})
	})
}

// chatOf devolve o runner de chat vivo da sessão.
func (m *Manager) chatOf(ctx context.Context, id string) (*ChatRunner, error) {
	s, err := m.st.GetSession(ctx, id)
	if err != nil {
		return nil, err
	}
	if s.Mode != api.ModeChat {
		return nil, ErrNotChat
	}
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if s.EndedAt != nil || l == nil {
		return nil, ErrEnded
	}
	c := l.chat()
	if c == nil {
		return nil, ErrNotChat
	}
	return c, nil
}

// ChatSend entrega uma mensagem do dono à sessão em modo chat (POST /messages).
func (m *Manager) ChatSend(ctx context.Context, id string, req api.ChatMessageRequest) (api.ChatMessageResponse, error) {
	if nova := m.rotacionarAntesDeEnviar(ctx, id); nova != "" { // plano 22: a troca adiada pelo texto no campo roda e a mensagem vai para a nova
		res, err := m.ChatSend(ctx, nova, req)
		res.RotatedTo = nova
		return res, err
	}
	c, err := m.chatOf(ctx, id)
	if err != nil {
		return api.ChatMessageResponse{}, err
	}
	_ = m.st.SetConcluded(ctx, id, false) // plano 53b: mensagem do dono é trabalho novo (a origem zera `concluded`, não o hook)
	var res api.ChatMessageResponse
	resp, ok := ComandoLocal(req.Text)
	if ok && len(req.Anexos) == 0 {
		if x, gerr := m.st.GetSession(ctx, id); gerr == nil && temComandoProprio(req.Text, x.Folder, m.configDirDe(x.Account)) {
			ok = false // o projeto ou o usuário tem um comando/skill com esse nome: vai ao agente
		}
	}
	if ok && len(req.Anexos) == 0 { // plano 25: /mcp e afins têm resposta do daemon, sem turno
		if res, err = c.ResponderLocal(req, resp); err == nil {
			return res, nil
		}
	} else {
		if ctx.Value(ctxSemDreno{}) == nil && m.retidoDuplicado(id, req.ClientID) { // a entrega do próprio dreno ainda está na fila até sair
			return api.ChatMessageResponse{ClientID: req.ClientID, Duplicate: true}, nil
		}
		if req.ClientID != "" && len(req.ClientID) <= 100 && m.retemNoDreno(ctx, retido{Tipo: "chat", Sessao: id, Req: &req}) { // plano 75: reinício com dreno segura o turno novo
			return api.ChatMessageResponse{ClientID: req.ClientID, Queued: true, ID: req.ClientID}, nil
		}
		res, err = c.SendOrQueue(req)
	}
	if err != nil {
		if c.Exited() {
			return res, ErrEnded
		}
		return res, &InvalidError{err.Error()}
	}
	if !res.Duplicate {
		_ = m.st.SetFirstPromptIfEmpty(ctx, id, firstPrompt(req.Text))
		if l := m.liveOf(id); l != nil && !res.Queued { // na fila ainda não é entrada: o InputSent vem quando ela sair (ChatStateDrain)
			m.apply(ctx, id, l, status.Event{Kind: status.InputSent})
		}
	}
	return res, nil
}

// ChatCancelQueued cancela uma mensagem do dono que espera na fila do daemon (DELETE /messages/{mid}). Devolve false se ela já
// saiu (o turno fechou) ou já foi cancelada.
func (m *Manager) ChatCancelQueued(ctx context.Context, id, mid string) (bool, error) {
	c, err := m.chatOf(ctx, id)
	if err != nil {
		return false, err
	}
	if m.cancelarRetido(ctx, id, mid) {
		return true, nil
	}
	return c.CancelQueued(mid), nil
}

// ChatQueueLen é quantas mensagens do dono esperam na fila da sessão (0 se ela não é chat ou não está viva). A orquestradora
// usa para devolver o esperar_filhas na hora (plano 92).
func (m *Manager) ChatQueueLen(id string) int {
	l := m.liveOf(id)
	if l == nil {
		return 0
	}
	if c := l.chat(); c != nil {
		return c.QueueLen()
	}
	return 0
}

func (m *Manager) liveOf(id string) *live {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.live[id]
}

// ChatInterrupt interrompe o turno em andamento e só responde depois da confirmação do claude (POST /interrupt).
func (m *Manager) ChatInterrupt(ctx context.Context, id string) (api.ChatInterruptResponse, error) {
	c, err := m.chatOf(ctx, id)
	if err != nil {
		return api.ChatInterruptResponse{}, err
	}
	ok, err := c.InterruptTurn()
	if err != nil {
		return api.ChatInterruptResponse{}, err
	}
	return api.ChatInterruptResponse{Interrupted: ok}, nil
}

// ChatSubscribe assina os eventos do chat a partir de `since` (WS /chat).
func (m *Manager) ChatSubscribe(ctx context.Context, id string, since int64) ([]api.ChatEvent, *api.ChatGapEvent, *ChatSub, error) {
	c, err := m.chatOf(ctx, id)
	if err != nil {
		return nil, nil, nil, err
	}
	back, gap, sub := c.Subscribe(since)
	return back, gap, sub, nil
}

// ChatHistory devolve o histórico estruturado da conversa (GET /conversation): o anel em memória, que o runner novo semeia a
// partir do jsonl do claude (a fonte da verdade, plano 67f) ao subir; o que o anel já descartou fica só no jsonl.
func (m *Manager) ChatHistory(ctx context.Context, id string) ([]api.ChatEvent, error) {
	c, err := m.chatOf(ctx, id)
	if err != nil {
		return nil, err
	}
	return c.History(), nil
}

// ChatSetModel troca o modelo da sessão viva em modo chat (set_model) e grava o novo modelo na sessão.
func (m *Manager) ChatSetModel(ctx context.Context, id, model string) error {
	c, err := m.chatOf(ctx, id)
	if err != nil {
		return err
	}
	if err := c.SetModel(model); err != nil {
		return &InvalidError{err.Error()}
	}
	return nil
}

// ModosPermissao são os valores aceitos em POST /permission-mode (todos verificados no claude 2.1.332 via set_permission_mode).
var ModosPermissao = []string{"default", "acceptEdits", "plan", "auto", "bypassPermissions"}

// ChatSetPermissionMode troca o modo de permissão da sessão viva em modo chat. Só o dono, pela API: o pedido do agente para
// mudar de modo (setMode nas sugestões) continua descartado em permissoesDasSugestoes.
func (m *Manager) ChatSetPermissionMode(ctx context.Context, id, mode string) (api.Session, error) {
	if !slices.Contains(ModosPermissao, mode) {
		return api.Session{}, &InvalidError{"mode deve ser um de " + strings.Join(ModosPermissao, ", ")}
	}
	c, err := m.chatOf(ctx, id)
	if err != nil {
		return api.Session{}, err
	}
	if err := c.SetPermissionMode(mode); err != nil {
		return api.Session{}, &InvalidError{err.Error()}
	}
	out, err := m.get(ctx, id)
	if err == nil {
		m.emit(api.EventSessionUpdated, out)
	}
	return out, err
}

// permModeOf é o modo de permissão real da sessão viva em chat ("" se não há runner ou o claude ainda não informou).
func (m *Manager) permModeOf(id string) string {
	if l := m.liveOf(id); l != nil {
		if c := l.chat(); c != nil {
			return c.PermissionMode()
		}
	}
	return ""
}

// SetMode troca o modo da sessão (POST /mode). Sessão encerrada: só grava, o próximo Resume sobe no modo novo. Sessão viva: só
// com ela parada (senão 409 session_busy); o processo é encerrado e retomado com --resume no outro modo, sem perder a conversa.
func (m *Manager) SetMode(ctx context.Context, id, modo string) (api.Session, error) {
	if modo != api.ModeTerminal && modo != api.ModeChat {
		return api.Session{}, &InvalidError{"mode deve ser terminal ou chat"}
	}
	if modo == api.ModeChat && !m.opt.ChatEnabled {
		return api.Session{}, &ChatUnsupportedError{"o modo chat está desligado neste daemon (o podiumd foi iniciado com PODIUM_CHAT=0 ou é uma versão antiga: reinicie-o sem isso)"}
	}
	if err := m.recusaSeMovendo(id); err != nil {
		return api.Session{}, err
	}
	m.lifeMu.Lock()
	defer m.lifeMu.Unlock()
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.Session{}, err
	}
	if x.Agent != api.AgentClaude {
		return api.Session{}, &InvalidError{"só o Claude tem modo chat"}
	}
	if x.Mode == modo {
		return m.get(ctx, id)
	}
	if modo == api.ModeChat && m.opt.ChatCheck != nil {
		if p, err := m.opt.Launcher.Command(Spec{Session: x, Resume: true}); err == nil {
			if err := m.opt.ChatCheck(p.Path); err != nil {
				return api.Session{}, err
			}
		}
	}
	now := store.Now()
	l := m.liveOf(id)
	if x.EndedAt != nil || l == nil {
		if err := m.st.SetMode(ctx, id, modo, now); err != nil {
			return api.Session{}, err
		}
		out, err := m.get(ctx, id)
		if err == nil {
			m.emit(api.EventSessionUpdated, out)
		}
		return out, err
	}
	if st, _ := m.statusVivo(id, l); st != api.StatusParada {
		return api.Session{}, &ConflictError{"a sessão está trabalhando: espere ela parar (ou interrompa) para trocar de modo"}
	}
	if !m.canResume(x) {
		return api.Session{}, &ConflictError{"a sessão ainda não tem conversa: crie outra no modo que quer, ou mande a primeira mensagem antes de trocar"}
	}
	if err := m.endAsSemGuarda(ctx, id, endReasonDono, ""); err != nil {
		return api.Session{}, err
	}
	if err := m.st.SetMode(ctx, id, modo, store.Now()); err != nil {
		return api.Session{}, err
	}
	out, err := m.resumeCom(ctx, id, "", "")
	if err != nil {
		// a sessão encerrada volta a dizer o modo de onde veio: o Histórico a retoma como antes
		if m.encerradaAgora(ctx, id) {
			_ = m.st.SetMode(ctx, id, x.Mode, store.Now())
		}
		return api.Session{}, err
	}
	data, _ := json.Marshal(map[string]any{"from": x.Mode, "to": modo})
	_ = m.st.AddEvent(ctx, id, "mode", string(data), store.Now())
	return out, nil
}

// GetMeta e SetMeta expõem a tabela meta (pares chave/valor) para as rotas que guardam preferências do dono.
func (m *Manager) GetMeta(ctx context.Context, key string) (string, error) {
	return m.st.GetMeta(ctx, key)
}

func (m *Manager) SetMeta(ctx context.Context, key, value string) error {
	return m.st.SetMeta(ctx, key, value)
}
