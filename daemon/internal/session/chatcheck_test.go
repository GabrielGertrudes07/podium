package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// O resultado bom da checagem fica em cache por binário (caminho+tamanho+mtime): cada sessão nova não paga `claude --version`.
func TestClaudeChatCheckCacheiaSoOSucesso(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	contagem := filepath.Join(dir, "n")
	script := "#!/bin/sh\necho x >> " + contagem + "\necho '99.0.0 (Claude Code)'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := ClaudeChatCheck(bin); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(contagem)
	if n := strings.Count(string(b), "x"); n != 1 {
		t.Fatalf("rodou %d vezes, devia rodar 1 (as outras vêm do cache)", n)
	}
	// binário trocado (outra mtime/tamanho) confere de novo
	if err := os.WriteFile(bin, []byte(script+"# novo\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ClaudeChatCheck(bin); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(contagem)
	if n := strings.Count(string(b), "x"); n != 2 {
		t.Fatalf("depois de trocar o binário devia conferir de novo: %d", n)
	}
	// falha não é cacheada
	velho := filepath.Join(dir, "claude-velho")
	_ = os.WriteFile(velho, []byte("#!/bin/sh\necho '1.0.0'\n"), 0o755)
	if err := ClaudeChatCheck(velho); err == nil {
		t.Fatal("claude 1.0.0 devia ser recusado")
	}
	if err := ClaudeChatCheck(velho); err == nil {
		t.Fatal("e continuar recusado")
	}
}
