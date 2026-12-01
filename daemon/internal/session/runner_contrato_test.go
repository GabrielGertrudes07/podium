package session

import (
	"os"
	"testing"
	"time"
)

// Contrato do Runner (plano 67a): o que o Manager espera de QUALQUER runner, valendo para o de terminal e para o de chat.
// Quem escrever um runner novo (o Codex em chat, por exemplo) entra na tabela e herda a prova.

func runnersDeContrato(t *testing.T) map[string]func(t *testing.T) Runner {
	return map[string]func(t *testing.T) Runner{
		"PTYRunner": func(t *testing.T) Runner {
			p, err := StartProcess(Command{Path: "/bin/sh", Args: []string{"-c", "exec cat"}, Dir: t.TempDir()}, 80, 24, 1<<16)
			if err != nil {
				t.Fatal(err)
			}
			return p
		},
		"ChatRunner": func(t *testing.T) Runner {
			dir := t.TempDir()
			r, err := StartChat(Command{Path: os.Args[0], Args: []string{"-test.run=TestHelperChatProcess"}, Dir: dir,
				Env: []string{"CHAT_HELPER=1", "CHAT_DIR=" + dir}}, ChatOptions{SessionID: "contrato", Dir: dir, Asker: newFakeAsker()})
			if err != nil {
				t.Fatal(err)
			}
			return r
		},
	}
}

func TestContratoDoRunnerVivoPidEParadaIdempotente(t *testing.T) {
	t.Parallel()
	for nome, novo := range runnersDeContrato(t) {
		t.Run(nome, func(t *testing.T) {
			r := novo(t)
			if r.Exited() {
				t.Fatal("recém-criado não pode estar encerrado")
			}
			if r.PID() <= 0 {
				t.Errorf("PID = %d", r.PID())
			}
			select {
			case <-r.Done():
				t.Fatal("Done não pode fechar com o processo vivo")
			default:
			}
			r.Stop(time.Second)
			select {
			case <-r.Done():
			case <-time.After(3 * time.Second):
				t.Fatal("Done não fechou depois do Stop")
			}
			if !r.Exited() {
				t.Error("Exited deveria ser true depois do Stop")
			}
			r.Stop(time.Second) // idempotente: não trava nem entra em pânico
			_ = r.ExitCode()
		})
	}
}

func TestContratoDoRunnerDepoisDeEncerradoEscritaEInterrupcaoFalhamSemTravar(t *testing.T) {
	t.Parallel()
	for nome, novo := range runnersDeContrato(t) {
		t.Run(nome, func(t *testing.T) {
			r := novo(t)
			r.Stop(time.Second)
			feito := make(chan struct{})
			go func() {
				defer close(feito)
				_, _ = r.Write([]byte("x")) // erro é aceito; travar não
				_ = r.Interrupt()
			}()
			select {
			case <-feito:
			case <-time.After(5 * time.Second):
				t.Fatal("Write/Interrupt travaram num runner encerrado")
			}
		})
	}
}

func TestContratoDoRunnerOChatNaoAceitaBytesSoltosEOTerminalAceita(t *testing.T) {
	t.Parallel()
	n := runnersDeContrato(t)
	chat := n["ChatRunner"](t)
	defer chat.Stop(time.Second)
	if _, err := chat.Write([]byte("x")); err != ErrNoTerminal {
		t.Errorf("chat Write = %v, quer ErrNoTerminal", err)
	}
	pty := n["PTYRunner"](t)
	defer pty.Stop(time.Second)
	if k, err := pty.Write([]byte("x")); err != nil || k != 1 {
		t.Errorf("PTY Write = %d %v", k, err)
	}
}
