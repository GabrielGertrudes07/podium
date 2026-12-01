package session

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// Command é o que o Launcher manda executar dentro do PTY.
type Command struct {
	Path string
	Args []string // sem o argv[0]
	Dir  string
	Env  []string // acrescentado ao ambiente do daemon
}

// Process é um processo rodando dentro de um PTY próprio (sem tmux). Várias conexões podem
// assistir à saída; o scrollback fica no Ring.
type Process struct {
	cmd  *exec.Cmd
	ptmx *os.File
	ring *Ring

	// fdmu protege o ciclo de vida do descritor: Resize (que usa Fd()) não pode correr com o Close.
	fdmu   sync.RWMutex
	fdDone bool

	mu       sync.Mutex
	subs     map[*Sub]struct{}
	exitCode int
	lastOut  time.Time // última saída do agente (zero = ainda nada): "assentou" para entregar o prompt inicial (plano 57)
	lastW    time.Time // último Write (teclas do dono, input do daemon): detecta quem digitou durante um recuo (plano 42)
	// plano 68: só as teclas do dono (o app as entrega por WriteDono): hora da última e se ficou texto no campo sem Enter.
	donoUlt   time.Time
	donoTexto bool

	done chan struct{}
}

// Sub é uma conexão assistindo à saída. C fecha quando o processo termina ou quando o consumidor
// fica para trás (buffer cheio): quem reconectar recebe o scrollback de novo.
type Sub struct {
	C chan []byte
	p *Process
}

// StartProcess abre o PTY, inicia o comando e começa a ler a saída.
func StartProcess(c Command, cols, rows uint16, ringSize int) (*Process, error) {
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Dir = c.Dir
	cmd.Env = childEnv(os.Environ(), c.Env)
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		return nil, err
	}
	p := &Process{cmd: cmd, ptmx: ptmx, ring: NewRing(ringSize), subs: map[*Sub]struct{}{}, done: make(chan struct{})}
	go p.run()
	return p, nil
}

// PID do processo filho.
func (p *Process) PID() int { return p.cmd.Process.Pid }

func (p *Process) run() {
	buf := make([]byte, 32*1024)
	for {
		n, err := p.ptmx.Read(buf)
		if n > 0 {
			chunk := append([]byte(nil), buf[:n]...)
			p.mu.Lock()
			p.ring.Write(chunk)
			p.lastOut = time.Now()
			for s := range p.subs {
				select {
				case s.C <- chunk:
				default: // consumidor lento: solta (ele reconecta e recebe o scrollback)
					delete(p.subs, s)
					close(s.C)
				}
			}
			p.mu.Unlock()
		}
		if err != nil {
			break
		}
	}
	err := p.cmd.Wait()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	}
	p.fdmu.Lock()
	p.fdDone = true
	p.ptmx.Close()
	p.fdmu.Unlock()
	p.mu.Lock()
	p.exitCode = code
	for s := range p.subs {
		delete(p.subs, s)
		close(s.C)
	}
	p.mu.Unlock()
	close(p.done)
}

// Subscribe devolve o scrollback atual e um canal com a saída seguinte, sem perder nem repetir byte
// (as duas coisas acontecem sob o mesmo lock da leitura). Em processo já terminado, C vem fechado.
func (p *Process) Subscribe() ([]byte, *Sub) {
	p.mu.Lock()
	defer p.mu.Unlock()
	snap := p.ring.Snapshot()
	s := &Sub{C: make(chan []byte, 256), p: p}
	select {
	case <-p.done:
		close(s.C)
	default:
		p.subs[s] = struct{}{}
	}
	return snap, s
}

// Recent devolve uma cópia do scrollback atual (para ler a saída sem assistir ao stream).
func (p *Process) Recent() []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ring.Snapshot()
}

// Close desinscreve (idempotente).
func (s *Sub) Close() {
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	if _, ok := s.p.subs[s]; ok {
		delete(s.p.subs, s)
		close(s.C)
	}
}

// Write envia bytes de entrada (teclas) ao processo.
func (p *Process) Write(b []byte) (int, error) {
	select {
	case <-p.done:
		return 0, os.ErrClosed
	default:
	}
	if teclasDoDono(b) {
		p.mu.Lock()
		p.lastW = time.Now()
		p.mu.Unlock()
	}
	return p.ptmx.Write(b)
}

// WriteDono é o Write das teclas que vêm do dono (terminal do app): além de escrever, guarda a hora da última tecla e se há texto
// digitado sem Enter. O aviso do daemon não é colado nesse campo (plano 68). Só mede teclas, nunca lê a tela.
func (p *Process) WriteDono(b []byte) (int, error) {
	if teclasDoDono(b) {
		agora := time.Now()
		p.mu.Lock()
		p.donoUlt = agora
		p.donoTexto = textoAposTeclas(p.donoTexto, b)
		p.mu.Unlock()
	}
	return p.Write(b)
}

// Dono devolve a hora da última tecla do dono (zero se nunca) e se há texto dele no campo sem Enter.
func (p *Process) Dono() (time.Time, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.donoUlt, p.donoTexto
}

var (
	reColagem  = regexp.MustCompile(`(?s)\x1b\[200~.*?(?:\x1b\[201~|$)`)
	reSeqTecla = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1bO.`)
)

// textoAposTeclas diz se o campo tem texto sem Enter depois destas teclas (antes: tinha). Enter, Ctrl+C e Ctrl+U esvaziam;
// caractere imprimível ou colagem enchem; setas e respostas do terminal não mudam nada. Backspace não esvazia (não dá para
// saber o quanto sobrou): o campo segue "com texto" até o próximo Enter, que é o lado seguro.
func textoAposTeclas(antes bool, b []byte) bool {
	tem := antes
	resto := b
	for len(resto) > 0 {
		loc := reColagem.FindIndex(resto)
		var trecho []byte
		colou := false
		if loc == nil {
			trecho, resto = resto, nil
		} else {
			trecho, resto, colou = resto[:loc[0]], resto[loc[1]:], true
		}
		trecho = respostasDoTerminal.ReplaceAll(trecho, nil)
		trecho = reSeqTecla.ReplaceAll(trecho, nil)
		for _, c := range trecho {
			switch {
			case c == '\r' || c == '\n' || c == 0x03 || c == 0x15:
				tem = false
			case c >= 0x20 && c != 0x7f:
				tem = true
			}
		}
		if colou {
			tem = true
		}
	}
	return tem
}

// respostasDoTerminal são as sequências que o xterm responde sozinho ao agente (foco, posição do cursor, atributos
// do dispositivo, OSC/DCS): não são o dono digitando e não podem cancelar uma retomada automática.
var respostasDoTerminal = regexp.MustCompile(`\x1b\[[IO]|\x1b\[[?>]?[0-9;]*[cRn]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1bP[^\x1b]*\x1b\\`)

// teclasDoDono diz se os bytes têm algo além de respostas automáticas do terminal.
func teclasDoDono(b []byte) bool {
	return len(respostasDoTerminal.ReplaceAll(b, nil)) > 0
}

// QuietFor diz há quanto tempo o agente está sem escrever na tela; ok=false se ainda não escreveu nada.
// Só mede o ritmo da saída (nunca lê o conteúdo): o Codex não tem hook de "pronto".
func (p *Process) QuietFor() (d time.Duration, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lastOut.IsZero() {
		return 0, false
	}
	return time.Since(p.lastOut), true
}

// LastWrite é o instante do último Write no processo (zero se nunca houve).
func (p *Process) LastWrite() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastW
}

// Resize muda o tamanho do terminal.
func (p *Process) Resize(cols, rows uint16) error {
	p.fdmu.RLock()
	defer p.fdmu.RUnlock()
	if p.fdDone {
		return os.ErrClosed
	}
	return pty.Setsize(p.ptmx, &pty.Winsize{Cols: cols, Rows: rows})
}

// Interrupt manda o Esc ao terminal (para o turno em andamento sem sair do agente). A confirmação de que parou é por evento,
// em interromper.go; aqui só a tecla.
func (p *Process) Interrupt() error {
	_, err := p.Write([]byte{0x1b})
	return err
}

// Done fecha quando o processo termina.
func (p *Process) Done() <-chan struct{} { return p.done }

// ExitCode vale depois de Done.
func (p *Process) ExitCode() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.exitCode
}

// Stop pede o fim ao grupo do processo (SIGTERM) e, passado grace, força (SIGKILL). Bloqueia até terminar.
func (p *Process) Stop(grace time.Duration) {
	select {
	case <-p.done:
		return
	default:
	}
	pid := p.cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGTERM) // o filho é líder de sessão: pgid == pid
	select {
	case <-p.done:
		return
	case <-time.After(grace):
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	<-p.done
}

// childEnv monta o ambiente do agente filho: o do daemon sem as variáveis que identificam OUTRO
// agente ou conta (um daemon subido de dentro de uma sessão do Claude as herdaria, e o filho se
// acharia "sessão filha" e não gravaria a conversa), mais TERM e o que o Launcher definiu
// (conta, id da sessão, socket de hooks). A conta é escolha explícita do dono, nunca herdada.
func childEnv(base, extra []string) []string {
	out := make([]string, 0, len(base)+len(extra)+1)
	for _, kv := range base {
		if !scrubbedEnv(kv) {
			out = append(out, kv)
		}
	}
	out = append(out, "TERM=xterm-256color")
	return append(out, extra...)
}

func scrubbedEnv(kv string) bool {
	name, _, _ := strings.Cut(kv, "=")
	switch name {
	case "CLAUDECODE", "CLAUDE_PID", "CLAUDE_EFFORT", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN":
		return true
	}
	// Marcadores do launchd (XPC_*) e o marcador do plist (PODIUM_SOB_LAUNCHD): o filho nunca prova "sou o daemon do launchd" (plano 33).
	return strings.HasPrefix(name, "CLAUDE_CODE_") || strings.HasPrefix(name, "CODEX_") || strings.HasPrefix(name, "XPC_") || name == "PODIUM_SOB_LAUNCHD"
}

// Exited diz se o processo já terminou (sem bloquear).
func (p *Process) Exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}
