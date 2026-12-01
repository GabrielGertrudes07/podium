package session

import (
	"errors"
	"time"
)

// Runner é o processo de agente de uma sessão viva, seja qual for o modo (plano 67a): o PTY de hoje (PTYRunner) e, atrás de
// flag, o ChatRunner (claude -p em stream-json). Só o que é comum aos dois mora aqui; o que é do terminal (scrollback, resize,
// teclas do dono, ritmo da saída) fica em *PTYRunner e só se alcança por Manager.Attach ou pelos auxiliares de live.
type Runner interface {
	// Write entrega bytes ao agente. No PTY são teclas; no chat o ChatRunner não aceita bytes soltos (use a API de mensagens).
	Write(b []byte) (int, error)
	// Interrupt pede ao agente que pare o turno em andamento sem encerrar a sessão (PTY: Esc; chat: control_request interrupt).
	Interrupt() error
	// Done fecha quando o processo termina; Exited é a mesma coisa sem bloquear; ExitCode vale depois de Done.
	Done() <-chan struct{}
	Exited() bool
	ExitCode() int
	// Stop pede o fim (SIGTERM) e, passado grace, força (SIGKILL). Bloqueia até terminar; idempotente.
	Stop(grace time.Duration)
	// PID do processo filho.
	PID() int
}

// PTYRunner é o Runner de terminal: o Process de sempre, um PTY próprio com scrollback.
type PTYRunner = Process

var _ Runner = (*PTYRunner)(nil)

// ErrNoTerminal: a sessão está em modo chat e não tem terminal para assistir (o app usa a aba Chat).
var ErrNoTerminal = errors.New("a sessão está em modo chat: não tem terminal")

// pty devolve o runner de terminal da sessão viva, ou nil quando ela roda em outro modo.
func (l *live) pty() *PTYRunner {
	p, _ := l.proc.(*PTYRunner)
	return p
}

// chat devolve o runner de chat da sessão viva, ou nil quando ela roda em terminal.
func (l *live) chat() *ChatRunner {
	c, _ := l.proc.(*ChatRunner)
	return c
}

// dono, quietFor, lastWrite e recent são as medidas do terminal; em runner sem PTY não há o que medir (zero).
func (l *live) dono() (time.Time, bool) {
	if p := l.pty(); p != nil {
		return p.Dono()
	}
	return time.Time{}, false
}

func (l *live) quietFor() (time.Duration, bool) {
	if p := l.pty(); p != nil {
		return p.QuietFor()
	}
	return 0, false
}

// semSaidaHa (plano 28) é há quanto tempo o agente não produz saída nova, nos dois modos (PTY: bytes na tela; chat: eventos do
// stream-json). Sem nenhuma saída ainda, conta desde que o processo subiu. Só mede ritmo, nunca lê conteúdo.
func (l *live) semSaidaHa() time.Duration {
	var d time.Duration
	var ok bool
	if p := l.pty(); p != nil {
		d, ok = p.QuietFor()
	} else if c := l.chat(); c != nil {
		d, ok = c.QuietFor()
	}
	if ok {
		return d
	}
	return time.Since(l.started)
}

func (l *live) lastWrite() time.Time {
	if p := l.pty(); p != nil {
		return p.LastWrite()
	}
	return time.Time{}
}

func (l *live) recent() []byte {
	if p := l.pty(); p != nil {
		return p.Recent()
	}
	return nil
}

// ChatUnsupportedError: o modo chat não pode ser usado agora (daemon sem PODIUM_CHAT=1, ou o claude instalado sem o protocolo
// de controle do stream-json). Vira 424 chat_unsupported com a causa; nunca há queda silenciosa para o terminal.
type ChatUnsupportedError struct{ Msg string }

func (e *ChatUnsupportedError) Error() string { return e.Msg }
