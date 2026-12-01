package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/hook"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// runHook lê o JSON do hook no stdin, usa PODIUM_SESSION_ID/PODIUM_HOOK_SOCK e entrega ao daemon.
func TestRunHookEntregaEventoELiberaSempre(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "pdc")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	got := make(chan status.Event, 1)
	sock := filepath.Join(dir, "h.sock")
	srv, err := hook.Listen(sock, func(id string, e status.Event) {
		if id == "sess-1" {
			got <- e
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	r, w, _ := os.Pipe()
	w.WriteString(`{"tool_name":"AskUserQuestion"}`)
	w.Close()
	oldIn := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = oldIn }()
	t.Setenv("PODIUM_SESSION_ID", "sess-1")
	t.Setenv("PODIUM_HOOK_SOCK", sock)

	if code := runHook([]string{"PreToolUse"}); code != 0 {
		t.Fatalf("código %d, esperado 0", code)
	}
	select {
	case e := <-got:
		if e.Kind != status.PreTool || e.Tool != "AskUserQuestion" {
			t.Fatalf("evento %+v", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("evento não chegou")
	}
	// sem daemon e sem argumentos: sempre 0 (nunca atrapalha o Claude)
	t.Setenv("PODIUM_HOOK_SOCK", filepath.Join(dir, "nao.sock"))
	if code := runHook([]string{"Stop"}); code != 0 {
		t.Fatalf("sem daemon: código %d", code)
	}
	if code := runHook(nil); code != 0 {
		t.Fatalf("sem args: código %d", code)
	}
}

// Plano 64: a PostToolUse imprime o additionalContext que o daemon devolve; sem aviso, stdout vazio e código 0.
func TestRunHookPostToolUseImprimeAdditionalContext(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "pdc")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "h.sock")
	srv, err := hook.Listen(sock, func(string, status.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	srv.SetPosTool(func(id string) string {
		if id == "com-aviso" {
			return "responda só ROTACIONAR"
		}
		return ""
	})
	rodar := func(id string) string {
		in, w, _ := os.Pipe()
		w.WriteString(`{}`)
		w.Close()
		oldIn, oldOut := os.Stdin, os.Stdout
		rOut, wOut, _ := os.Pipe()
		os.Stdin, os.Stdout = in, wOut
		t.Setenv("PODIUM_SESSION_ID", id)
		t.Setenv("PODIUM_HOOK_SOCK", sock)
		code := runHook([]string{"PostToolUse"})
		wOut.Close()
		os.Stdin, os.Stdout = oldIn, oldOut
		if code != 0 {
			t.Fatalf("código %d", code)
		}
		b, _ := io.ReadAll(rOut)
		return string(b)
	}
	if got := rodar("com-aviso"); !strings.Contains(got, `"additionalContext":"responda só ROTACIONAR"`) || !strings.Contains(got, `"hookEventName":"PostToolUse"`) {
		t.Fatalf("stdout = %q", got)
	}
	if got := rodar("sem-aviso"); got != "" {
		t.Fatalf("sem aviso imprimiu %q", got)
	}
}
