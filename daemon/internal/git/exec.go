// Package git é o dono de worktrees, estado de git e PR por sessão (plano 08).
//
// Segurança: o único jeito de rodar git/gh aqui é Service.git e Service.gh, que recusam qualquer
// argumento destrutivo (ver proibido). Remover worktree só acontece depois de provar que está limpo e
// mergeado, e nunca com força.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Runner roda um comando externo (git ou gh) numa pasta. A borda dos testes: o real é ExecRunner.
type Runner interface {
	Run(ctx context.Context, dir, name string, args ...string) (stdout string, err error)
}

// RunError é a falha de um comando externo.
type RunError struct {
	Name   string
	Args   []string
	Stderr string
	Code   int // -1 se o processo não chegou a terminar (timeout, não encontrado)
	Err    error
}

func (e *RunError) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" && e.Err != nil {
		msg = e.Err.Error()
	}
	return fmt.Sprintf("%s %s: %s", e.Name, strings.Join(e.Args, " "), firstLine(msg))
}

func (e *RunError) Unwrap() error { return e.Err }

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// ExecRunner roda os comandos de verdade, sem prompt interativo e sem travar o índice do repositório.
type ExecRunner struct{}

type capBuffer struct {
	b   bytes.Buffer
	max int
}

func (c *capBuffer) Write(p []byte) (int, error) {
	if room := c.max - c.b.Len(); room > 0 {
		if len(p) > room {
			c.b.Write(p[:room])
		} else {
			c.b.Write(p)
		}
	}
	return len(p), nil
}

// Run implementa Runner.
func (ExecRunner) Run(ctx context.Context, dir, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C",
		"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1")
	cmd.WaitDelay = 2 * time.Second
	out := &capBuffer{max: 4 << 20}
	errb := &capBuffer{max: 64 << 10}
	cmd.Stdout, cmd.Stderr = out, errb
	err := cmd.Run()
	if err == nil {
		return out.b.String(), nil
	}
	re := &RunError{Name: name, Args: args, Stderr: errb.b.String(), Code: -1, Err: err}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ctx.Err() == nil {
		re.Code = ee.ExitCode()
	}
	if ctx.Err() != nil {
		re.Err = ctx.Err()
	}
	return out.b.String(), re
}

// proibido lista o que nunca pode ser passado a git/gh por este pacote. O teste de segurança confere
// a lista e varre o código-fonte.
var proibido = map[string]bool{
	"--force": true, "-f": true, "-D": true, "--hard": true, "reset": true, "clean": true,
	"push": true, "gc": true, "prune": true, "--force-with-lease": true, "checkout": true, "restore": true, "stash": true,
}

func checkSeguro(args []string) error {
	for _, a := range args {
		if proibido[a] {
			return fmt.Errorf("argumento proibido pelo Podium: %q", a)
		}
	}
	return nil
}
