package agentbin

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeBin(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestResolve(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	vazio := t.TempDir()

	t.Run("acha no PATH", func(t *testing.T) {
		dir := t.TempDir()
		want := fakeBin(t, dir, "claude")
		t.Setenv("PATH", dir)
		got, err := Resolve("claude", "")
		if err != nil || got != want {
			t.Fatalf("Resolve = %q, %v; quer %q", got, err, want)
		}
	})
	t.Run("caminho configurado vence o PATH", func(t *testing.T) {
		dir := t.TempDir()
		fakeBin(t, dir, "claude")
		t.Setenv("PATH", dir)
		cfg := fakeBin(t, t.TempDir(), "meu-claude")
		got, err := Resolve("claude", cfg)
		if err != nil || got != cfg {
			t.Fatalf("Resolve = %q, %v; quer %q", got, err, cfg)
		}
	})
	t.Run("fora do PATH, acha em ~/.local/bin (caso do launchd)", func(t *testing.T) {
		t.Setenv("PATH", vazio)
		want := fakeBin(t, filepath.Join(home, ".local", "bin"), "claude")
		got, err := Resolve("claude", "")
		if err != nil || got != want {
			t.Fatalf("Resolve = %q, %v; quer %q", got, err, want)
		}
	})
	t.Run("fora do PATH, acha o codex em ~/.npm-global/bin", func(t *testing.T) {
		t.Setenv("PATH", vazio)
		want := fakeBin(t, filepath.Join(home, ".npm-global", "bin"), "codex")
		got, err := Resolve("codex", "")
		if err != nil || got != want {
			t.Fatalf("Resolve = %q, %v; quer %q", got, err, want)
		}
	})
	t.Run("diretório com o nome não conta", func(t *testing.T) {
		t.Setenv("PATH", vazio)
		if err := os.MkdirAll(filepath.Join(home, ".bun", "bin", "claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		// ~/.local/bin/claude existe do subteste anterior; remove para este caso
		_ = os.Remove(filepath.Join(home, ".local", "bin", "claude"))
		if _, err := Resolve("claude", ""); err == nil {
			t.Fatal("aceitou um diretório como binário")
		}
	})
	t.Run("não achou: erro acionável com o PATH usado", func(t *testing.T) {
		t.Setenv("PATH", "/caminho/que/nao/existe:"+vazio)
		_, err := Resolve("codex2", "")
		var nf *NotFoundError
		if !errors.As(err, &nf) {
			t.Fatalf("erro = %v; quer *NotFoundError", err)
		}
		msg := err.Error()
		for _, parte := range []string{"codex2 não encontrado no PATH do daemon", "PATH=/caminho/que/nao/existe", "scripts/instalar.sh"} {
			if !strings.Contains(msg, parte) {
				t.Errorf("mensagem sem %q: %s", parte, msg)
			}
		}
	})
}
