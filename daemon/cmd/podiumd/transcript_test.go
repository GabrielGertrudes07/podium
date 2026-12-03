package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

func TestClaudeTranscriptAchaOArquivoDaConversa(t *testing.T) {
	cfg := t.TempDir()
	id := "01a223b4-f49d-7b51-943b-8c2f7c86a080"
	pasta := filepath.Join(cfg, "projects", "-Users-x-proj")
	if err := os.MkdirAll(pasta, 0o755); err != nil {
		t.Fatal(err)
	}
	arq := filepath.Join(pasta, id+".jsonl")
	if err := os.WriteFile(arq, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	casos := []struct {
		nome string
		x    store.Session
		want string
	}{
		{"claude com arquivo", store.Session{Agent: api.AgentClaude, AgentSessionID: id}, arq},
		{"outra conversa", store.Session{Agent: api.AgentClaude, AgentSessionID: "11111111-2222-3333-4444-555555555555"}, ""},
		{"codex nunca", store.Session{Agent: api.AgentCodex, AgentSessionID: id}, ""},
		{"id com caminho é barrado", store.Session{Agent: api.AgentClaude, AgentSessionID: "../../etc/passwd"}, ""},
		{"id vazio", store.Session{Agent: api.AgentClaude}, ""},
	}
	for _, c := range casos {
		if got := claudeTranscript(cfg, c.x); got != c.want {
			t.Errorf("%s: %q, quer %q", c.nome, got, c.want)
		}
	}
}

// Plano 72c, achado alta do PR #198: o main não passava Transcript a funcionario.Options e a conversa bifurcada nunca ligava.
func TestOpcoesFuncionarioLigamOTranscript(t *testing.T) {
	cfg := t.TempDir()
	id := "01a223b4-f49d-7b51-943b-8c2f7c86a080"
	pasta := filepath.Join(cfg, "projects", "-Users-x-proj")
	if err := os.MkdirAll(pasta, 0o755); err != nil {
		t.Fatal(err)
	}
	arq := filepath.Join(pasta, id+".jsonl")
	if err := os.WriteFile(arq, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var contaPedida string
	o := opcoesFuncionario(t.TempDir(), func(conta string) string { contaPedida = conta; return cfg })
	if o.Transcript == nil {
		t.Fatal("Options.Transcript nulo: a conversa bifurcada não liga em produção")
	}
	if got := o.Transcript("c1", id); got != arq || contaPedida != "c1" {
		t.Errorf("Transcript = %q (conta %q), quer %q da conta c1", got, contaPedida, arq)
	}
}

func BenchmarkClaudeTranscript(b *testing.B) {
	cfg := b.TempDir()
	id := "01a223b4-f49d-7b51-943b-8c2f7c86a080"
	for i := 0; i < 660; i++ {
		_ = os.MkdirAll(filepath.Join(cfg, "projects", "-Users-x-p"+string(rune('a'+i%26))+filepath.Base(b.TempDir())), 0o755)
	}
	pasta := filepath.Join(cfg, "projects", "-Users-x-proj-alvo")
	_ = os.MkdirAll(pasta, 0o755)
	_ = os.WriteFile(filepath.Join(pasta, id+".jsonl"), []byte("{}\n"), 0o600)
	x := store.Session{Agent: api.AgentClaude, AgentSessionID: id, Folder: "/Users/x/proj/alvo"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if claudeTranscript(cfg, x) == "" {
			b.Fatal("não achou")
		}
	}
}

func TestClaudeTranscriptCaminhoDiretoCacheEFallback(t *testing.T) {
	id := "01a223b4-f49d-7b51-943b-8c2f7c86a080"
	casos := []struct{ nome, folder, pasta string }{
		{"comum", "/Users/x/proj", "-Users-x-proj"},
		{"com ponto", "/Users/x/meu.app", "-Users-x-meu-app"},
		{"com espaço", "/Users/x/Meu Proj", "-Users-x-Meu-Proj"},
		{"pasta renomeada: cai no glob", "/Users/x/antigo", "-Users-x-novo"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			cfg := t.TempDir()
			pasta := filepath.Join(cfg, "projects", c.pasta)
			_ = os.MkdirAll(pasta, 0o755)
			arq := filepath.Join(pasta, id+".jsonl")
			_ = os.WriteFile(arq, []byte("{}\n"), 0o600)
			x := store.Session{Agent: api.AgentClaude, AgentSessionID: id, Folder: c.folder}
			for i := 0; i < 2; i++ { // 2ª vez vem do cache
				if got := claudeTranscript(cfg, x); got != arq {
					t.Fatalf("volta %d: %q, quer %q", i, got, arq)
				}
			}
			_ = os.Remove(arq) // arquivo apagado: cache invalida
			if got := claudeTranscript(cfg, x); got != "" {
				t.Fatalf("após apagar: %q", got)
			}
		})
	}
}
