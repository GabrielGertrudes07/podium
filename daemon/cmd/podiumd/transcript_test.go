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
