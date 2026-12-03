// Package hook liga os hooks do Claude Code à máquina de estados.
//
// Fluxo: o daemon inicia o Claude com `--settings <arquivo>`; cada hook chama `podiumd hook <Evento>`,
// que lê o JSON do hook no stdin e o entrega, por um socket unix 0600 no data-dir, ao daemon. O daemon
// traduz o evento (Translate, pura) e o aplica à sessão. Nada aqui lê a tela.
package hook

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Events são os hooks do Claude Code que o Podium assina (todos existem na versão 2.1.332).
var Events = []string{
	"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure",
	"PermissionRequest", "PermissionDenied", "Notification", "Stop", "StopFailure",
	"SubagentStart", "SubagentStop",
}

type payload struct {
	ToolName         string `json:"tool_name"`
	NotificationType string `json:"notification_type"`
	AgentID          string `json:"agent_id"`
	Prompt           string `json:"prompt"`
	// StopFailure (plano 42): tipo do erro de API que encerrou o turno e o texto dele.
	Error        string `json:"error"`
	ErrorDetails string `json:"error_details"`
}

// Translate converte um hook do Claude em evento da máquina de estados. ok=false: o evento não muda
// o status (ou é desconhecido) e deve ser ignorado. JSON inválido não derruba: vale só o nome do evento.
func Translate(event string, raw []byte) (status.Event, bool) {
	var p payload
	_ = json.Unmarshal(raw, &p)
	switch event {
	case "SessionStart":
		return status.Event{Kind: status.SessionStart}, true
	case "UserPromptSubmit":
		return status.Event{Kind: status.UserPrompt, Prompt: p.Prompt}, true
	case "PreToolUse":
		return status.Event{Kind: status.PreTool, Tool: p.ToolName}, true
	case "PostToolUse", "PostToolUseFailure", "PermissionDenied":
		return status.Event{Kind: status.PostTool}, true
	case "PermissionRequest":
		return status.Event{Kind: status.Permission}, true
	case "Notification":
		switch p.NotificationType {
		case "permission_prompt", "elicitation_dialog":
			return status.Event{Kind: status.Permission}, true
		case "idle_prompt":
			return status.Event{Kind: status.IdlePrompt}, true
		}
		return status.Event{}, false
	case "Stop":
		return status.Event{Kind: status.Stop}, true
	case "StopFailure":
		// O turno acabou por erro de API (não é fim normal nem Esc): leva o erro adiante (plano 42).
		return status.Event{Kind: status.Stop, Err: p.Error, ErrDetail: p.ErrorDetails}, true
	case "SubagentStart":
		return status.Event{Kind: status.SubagentStart, AgentID: p.AgentID}, true
	case "SubagentStop":
		return status.Event{Kind: status.SubagentStop, AgentID: p.AgentID}, true
	}
	return status.Event{}, false
}

// message é a linha JSON trocada no socket.
type message struct {
	SessionID string          `json:"session_id"`
	Event     string          `json:"event"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

// Sink recebe o evento já traduzido. Sessão desconhecida ou morta deve ser ignorada pelo destino.
type Sink func(sessionID string, e status.Event)

// SocketPath é o socket do daemon dentro do data-dir (caminho unix tem limite de ~100 bytes).
func SocketPath(dataDir string) string { return filepath.Join(dataDir, "hook.sock") }

// Gate é a fila "Precisa de você" vista pelo servidor de hooks (plano 05).
type Gate interface {
	// Permission trata um PermissionRequest: bloqueia até o dono decidir, expirar ou ctx acabar (o hook
	// morreu). Devolve a linha JSON que o hook imprime em stdout; "" = sem decisão (o terminal decide).
	Permission(ctx context.Context, sessionID string, payload json.RawMessage) string
	// Observed recebe os demais hooks (PostToolUse, Stop...): é como a fila descobre que o dono
	// respondeu direto no terminal. O payload (tool_name + tool_input) diz QUAL pedido fechou (plano 220, M11).
	Observed(sessionID, event string, payload json.RawMessage)
}

// PermissionTimeoutSeconds é o timeout do hook PermissionRequest no settings do Claude. Maior que a
// expiração da fila (queue.DefaultTimeout, 30 min): quem expira o pedido é o daemon, que NEGA.
const PermissionTimeoutSeconds = 3600

// Server escuta o socket unix e entrega os hooks ao Sink.
type Server struct {
	path string
	sink Sink
	gate Gate
	// posTool (plano 64): chamado a cada PostToolUse; devolve o texto a entregar ao modelo naquela hora ("" = nada).
	posTool func(sessionID string) string
	// posToolOK: chamado depois de o texto ser escrito com sucesso (só então a entrega conta como feita).
	posToolOK func(sessionID string)

	mu      sync.Mutex
	ln      net.Listener
	closing bool
	wg      sync.WaitGroup // laços de accept (um por listener; o reparo troca o listener)
	stop    chan struct{}  // fecha o vigia do socket

	// Saúde (plano 28), guardada por mu: o socket atende? quando chegou o último hook? quantas vezes o vigia o recriou?
	semSocket   bool // o último reparo falhou: o socket NÃO atende e o daemon não conseguiu recriá-lo
	ultimoHook  time.Time
	reparos     int
	ultimoRepar time.Time
	onSaude     func(ok bool) // chamada (fora do mu) quando hooks_ok muda
	intervalo   time.Duration // ReparoIntervalo lido na criação (na goroutine de quem chama, sem corrida com testes que o mudam)
}

// Saude é o retrato do canal de hooks para o health (GET /v1/health).
type Saude struct {
	OK           bool      // o socket atende (o vigia o confere a cada ReparoIntervalo e o recria se morreu)
	UltimoHookEm time.Time // zero = nenhum hook desde que o daemon subiu
	Reparos      int       // quantas vezes o vigia achou o socket morto e o recriou
	UltimoReparo time.Time
}

// SetPosTool liga o aviso entregue pela PostToolUse: o texto devolvido vai ao hook, que o imprime como additionalContext.
func (s *Server) SetPosTool(f func(sessionID string) string) {
	s.mu.Lock()
	s.posTool = f
	s.mu.Unlock()
}

// SetPosToolConfirma liga a confirmação da entrega: roda só se a escrita do aviso no socket deu certo.
func (s *Server) SetPosToolConfirma(f func(sessionID string)) {
	s.mu.Lock()
	s.posToolOK = f
	s.mu.Unlock()
}

// RespostaPosTool monta o JSON que a PostToolUse imprime para o texto entrar no contexto do modelo.
func RespostaPosTool(texto string) string {
	b, _ := json.Marshal(map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": "PostToolUse", "additionalContext": texto}})
	return string(b)
}

// Saude devolve o estado atual do canal de hooks.
func (s *Server) Saude() Saude {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Saude{OK: !s.semSocket && !s.closing, UltimoHookEm: s.ultimoHook, Reparos: s.reparos, UltimoReparo: s.ultimoRepar}
}

// OnSaude registra quem é avisado quando o canal de hooks cai (ok=false: o socket morreu e não foi possível recriá-lo) e quando volta.
func (s *Server) OnSaude(f func(ok bool)) {
	s.mu.Lock()
	s.onSaude = f
	s.mu.Unlock()
}

// ReparoIntervalo (plano 19): de quanto em quanto tempo o daemon confere se o socket de hooks ainda atende. Variável para teste.
var ReparoIntervalo = 10 * time.Second

// MaxCaminhoSocket é o maior caminho de socket unix aceito: sun_path tem 104 bytes no macOS (108 no Linux), um deles do
// terminador. Passou disso o bind falha com "invalid argument", sem dizer por quê.
const MaxCaminhoSocket = 103

// ValidaCaminhoDoSocket falha com a causa escrita (e o que fazer) em vez do "invalid argument" do bind.
func ValidaCaminhoDoSocket(path string) error {
	if len(path) > MaxCaminhoSocket {
		return fmt.Errorf("caminho do socket de hooks longo demais (%d bytes, o limite do macOS é %d): %s — use uma pasta de dados mais curta (PODIUM_DATA_DIR)", len(path), MaxCaminhoSocket, path)
	}
	return nil
}

// Listen cria o socket com permissão 0600 (só o dono do usuário fala com o daemon).
func Listen(path string, sink Sink) (*Server, error) { return ListenGate(path, sink, nil) }

// ListenGate é Listen com a fila ligada ao PermissionRequest.
func ListenGate(path string, sink Sink, gate Gate) (*Server, error) {
	if err := ValidaCaminhoDoSocket(path); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	_ = os.Remove(path) // sobra de um daemon que morreu (a instância única é garantida pela trava do podiumd; veja LockInstance)
	s := &Server{path: path, sink: sink, gate: gate, stop: make(chan struct{}), intervalo: ReparoIntervalo}
	ln, err := listenSocket(path)
	if err != nil {
		return nil, err
	}
	s.ln = ln
	s.wg.Add(1)
	go s.accept(ln)
	go s.vigiar()
	return s, nil
}

func listenSocket(path string) (net.Listener, error) {
	old := umaskRestrict()
	ln, err := net.Listen("unix", path)
	old()
	if err != nil {
		return nil, fmt.Errorf("socket de hooks: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

func (s *Server) accept(ln net.Listener) {
	defer s.wg.Done()
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go s.serve(c)
	}
}

// vigiar (plano 19) confere se o socket ainda atende. Outro processo que apague e recrie o arquivo (e morra sem apagá-lo) deixa o
// daemon ouvindo num inode órfão: todo hook (Stop, PermissionRequest…) passa a falhar com "connection refused", em silêncio, e as
// sessões ficam "ativas" para sempre. Sem resposta, recria o socket.
func (s *Server) vigiar() {
	t := time.NewTicker(s.intervalo)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			c, err := net.DialTimeout("unix", s.path, time.Second)
			if err == nil {
				c.Close()
				continue
			}
			s.reparar(err)
		}
	}
}

func (s *Server) reparar(causa error) {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return
	}
	s.ln.Close() // o Close do listener apaga o caminho, se ainda for o dele
	_ = os.Remove(s.path)
	ln, err := listenSocket(s.path)
	antes := s.semSocket
	if err != nil {
		s.semSocket = true
		cb := s.onSaude
		s.mu.Unlock()
		log.Printf("podiumd: o socket de hooks parou de atender (%v) e não consegui recriá-lo: %v", causa, err)
		if cb != nil && !antes {
			cb(false)
		}
		return
	}
	s.ln = ln
	s.semSocket = false
	s.reparos++
	s.ultimoRepar = time.Now()
	s.wg.Add(1)
	go s.accept(ln)
	cb := s.onSaude
	s.mu.Unlock()
	log.Printf("podiumd: o socket de hooks parou de atender (%v); recriado", causa)
	if cb != nil && antes {
		cb(true)
	}
}

func (s *Server) serve(c net.Conn) {
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		var m message
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.SessionID == "" {
			continue // linha ruim não derruba o servidor
		}
		s.mu.Lock()
		s.ultimoHook = time.Now()
		s.mu.Unlock()
		if e, ok := Translate(m.Event, m.Payload); ok {
			s.sink(m.SessionID, e)
		}
		if s.gate != nil {
			if m.Event == "PermissionRequest" {
				s.permission(c, m) // bloqueia; o hook não fecha a escrita enquanto espera
				return
			}
			s.gate.Observed(m.SessionID, m.Event, m.Payload)
		}
		// PostToolUse de subagente (payload com agent_id) não recebe o aviso: ele nunca chegaria à sessão principal.
		if m.Event == "PostToolUse" && !doSubagente(m.Payload) {
			s.mu.Lock()
			f, ok := s.posTool, s.posToolOK
			s.mu.Unlock()
			if f != nil {
				if txt := f(m.SessionID); txt != "" {
					_ = c.SetWriteDeadline(time.Now().Add(3 * time.Second))
					if _, err := c.Write([]byte(RespostaPosTool(txt) + "\n")); err == nil && ok != nil {
						ok(m.SessionID)
					}
				}
			}
		}
	}
	_, _ = c.Write([]byte("ok\n")) // confirma depois de aplicar: o hook síncrono preserva a ordem dos eventos
}

// doSubagente diz se o payload do hook veio de um subagente (traz agent_id).
func doSubagente(raw json.RawMessage) bool {
	var p payload
	return json.Unmarshal(raw, &p) == nil && p.AgentID != ""
}

// permission segura a conexão até a decisão. EOF/erro de leitura = o hook morreu (o Claude mata o hook
// quando o dono responde no terminal): cancela a espera sem decidir nada.
func (s *Server) permission(c net.Conn, m message) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_ = c.SetReadDeadline(time.Time{})
	go func() { _, _ = io.Copy(io.Discard, c); cancel() }()
	line := s.gate.Permission(ctx, m.SessionID, m.Payload)
	if ctx.Err() != nil {
		return // ninguém mais lê
	}
	if line == "" {
		line = "ok"
	}
	_ = c.SetWriteDeadline(time.Now().Add(3 * time.Second))
	_, _ = c.Write([]byte(line + "\n"))
}

// Close fecha o socket e remove o arquivo.
func (s *Server) Close() error {
	s.mu.Lock()
	s.closing = true
	close(s.stop)
	err := s.ln.Close()
	s.mu.Unlock()
	s.wg.Wait()
	return err
}

// Send entrega um hook ao daemon e espera a confirmação. Qualquer erro é devolvido; quem chama o
// subcomando `podiumd hook` o ignora para nunca atrapalhar o agente.
func Send(ctx context.Context, sock, sessionID, event string, in io.Reader) error {
	return SendWait(ctx, sock, sessionID, event, in, nil)
}

// SendWait é Send que também repassa a resposta do daemon: se for um JSON (decisão do PermissionRequest),
// escreve-o em out. No PermissionRequest o daemon segura a conexão até o dono decidir, então não há
// prazo curto nem CloseWrite (fechar a escrita avisaria o daemon de que o hook morreu).
func SendWait(ctx context.Context, sock, sessionID, event string, in io.Reader, out io.Writer) error {
	if sock == "" || sessionID == "" {
		return errors.New("sem socket ou id de sessão")
	}
	raw, _ := io.ReadAll(io.LimitReader(in, 4<<20))
	if !json.Valid(raw) {
		raw = nil
	}
	b, _ := json.Marshal(message{SessionID: sessionID, Event: event, Payload: raw})
	d := net.Dialer{Timeout: time.Second}
	c, err := d.DialContext(ctx, "unix", sock)
	if err != nil {
		return err
	}
	defer c.Close()
	blocking := event == "PermissionRequest"
	if !blocking {
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	} else {
		go func() { <-ctx.Done(); _ = c.SetDeadline(time.Now()) }() // o prazo é o do contexto
	}
	if _, err := c.Write(append(b, '\n')); err != nil {
		return err
	}
	if !blocking {
		if cw, ok := c.(*net.UnixConn); ok {
			_ = cw.CloseWrite()
		}
		resp, err := io.ReadAll(c)
		if out != nil && event == "PostToolUse" { // plano 64: só imprime o JSON com additionalContext; o resto fica em silêncio
			for _, ln := range strings.Split(string(resp), "\n") {
				if ln = strings.TrimSpace(ln); strings.HasPrefix(ln, "{") && strings.Contains(ln, `"additionalContext"`) && json.Valid([]byte(ln)) {
					_, _ = io.WriteString(out, ln+"\n")
				}
			}
		}
		return err
	}
	line, err := bufio.NewReader(c).ReadString('\n')
	line = strings.TrimSpace(line)
	if out != nil && strings.HasPrefix(line, "{") {
		_, _ = io.WriteString(out, line+"\n")
	}
	if err != nil && line != "" {
		return nil
	}
	return err
}
