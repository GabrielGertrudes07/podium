package conectores

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// claude falso: imprime a URL como o 2.1.332 (com hiperlink OSC 8 e cor) e sai com o código pedido.
func claudeFalso(t *testing.T, corpo string) func() (string, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+corpo+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return func() (string, error) { return p, nil }
}

func TestLoginDevolveAUrlLimpaEInvalidaAoConcluir(t *testing.T) {
	var concluido atomic.Int32
	l := &Login{
		Claude:    claudeFalso(t, `printf 'Visit this URL to authorize:\n  \033]8;;https://idp.example/auth?x=1&redirect_uri=http://localhost:5555/callback\033\\\033[94mhttps://idp.example/auth?x=1&redirect_uri=http://localhost:5555/callback\033[39m\033]8;;\033\\\n\nEsperando…\n'; sleep 0.3; exit 0`),
		Concluido: func(account, dir string) { concluido.Add(1) },
	}
	u, err := l.Iniciar(context.Background(), "s\x00c", "principal", t.TempDir(), "github")
	if err != nil {
		t.Fatal(err)
	}
	if u != "https://idp.example/auth?x=1&redirect_uri=http://localhost:5555/callback" {
		t.Errorf("url = %q", u)
	}
	deadline := time.Now().Add(5 * time.Second)
	for concluido.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if concluido.Load() != 1 {
		t.Errorf("Concluido rodou %d vezes, quer 1 (saída 0 = login valeu)", concluido.Load())
	}
}

func TestLoginSemUrlDaErroEPrazoMataOProcesso(t *testing.T) {
	l := &Login{Claude: claudeFalso(t, `echo "this isn't an interactive terminal"; exit 1`)}
	if _, err := l.Iniciar(context.Background(), "k", "a", t.TempDir(), "x"); !errors.Is(err, ErrSemURL) {
		t.Fatalf("esperava ErrSemURL, veio %v", err)
	}
	// processo que não imprime nada e não sai: o prazo da URL mata e devolve ErrSemURL
	l = &Login{Claude: claudeFalso(t, `sleep 30`), ProcurarURL: 200 * time.Millisecond}
	ini := time.Now()
	if _, err := l.Iniciar(context.Background(), "k", "a", t.TempDir(), "x"); !errors.Is(err, ErrSemURL) || time.Since(ini) > 5*time.Second {
		t.Fatalf("prazo: %v em %v", err, time.Since(ini))
	}
	// saída 1 não invalida a lista
	var n atomic.Int32
	l = &Login{Claude: claudeFalso(t, `printf 'Visit this URL to authorize:\n https://idp.example/a\n'; exit 1`), Concluido: func(string, string) { n.Add(1) }}
	if _, err := l.Iniciar(context.Background(), "k", "a", t.TempDir(), "x"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if n.Load() != 0 {
		t.Error("login que saiu com erro invalidou a lista")
	}
}

func TestLoginNovoPedidoMataSoOAnteriorDaMesmaChave(t *testing.T) {
	marca := filepath.Join(t.TempDir(), "pid")
	l := &Login{Claude: claudeFalso(t, `echo $$ >> `+marca+`; printf 'Visit this URL to authorize:\n https://idp.example/a\n'; sleep 20`)}
	if _, err := l.Iniciar(context.Background(), "A", "a", t.TempDir(), "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Iniciar(context.Background(), "B", "a", t.TempDir(), "x"); err != nil { // outra chave: não mata a A
		t.Fatal(err)
	}
	l.mu.Lock()
	a, b := l.ativos["A"], l.ativos["B"]
	l.mu.Unlock()
	if a == nil || b == nil {
		t.Fatal("as duas chaves deviam estar ativas")
	}
	pidA, pidB := a.Process.Pid, b.Process.Pid
	if _, err := l.Iniciar(context.Background(), "A", "a", t.TempDir(), "x"); err != nil { // mesma chave: mata a anterior
		t.Fatal(err)
	}
	vivo := func(pid int) bool { return syscall.Kill(pid, 0) == nil }
	deadline := time.Now().Add(3 * time.Second)
	for vivo(pidA) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if vivo(pidA) {
		t.Error("o pedido anterior da chave A continuou vivo")
	}
	if !vivo(pidB) {
		t.Error("o pedido da chave B foi morto por engano")
	}
	_ = syscall.Kill(pidB, syscall.SIGKILL)
	l.mu.Lock()
	novoA := l.ativos["A"]
	l.mu.Unlock()
	if novoA != nil && novoA.Process != nil {
		_ = syscall.Kill(novoA.Process.Pid, syscall.SIGKILL)
	}
}
