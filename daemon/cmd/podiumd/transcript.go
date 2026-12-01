package main

import (
	"os"
	"path/filepath"
	"regexp"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/funcionario"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// reConversaID barra qualquer id que não seja um UUID antes de virar parte de um caminho.
var reConversaID = regexp.MustCompile(`^[0-9a-fA-F-]{8,64}$`)

// claudeTranscript devolve o arquivo de sessão do Claude desta conversa
// (<config>/projects/<pasta>/<id>.jsonl), ou "" se a sessão não é do Claude ou o arquivo não existe.
// Config vazia usa o padrão do Claude (~/.claude). Só lê o caminho; nunca escreve.
func claudeTranscript(configDir string, x store.Session) string {
	if x.Agent != api.AgentClaude || !reConversaID.MatchString(x.AgentSessionID) {
		return ""
	}
	dir := expandHome(configDir)
	if dir == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(h, ".claude")
	}
	m, err := filepath.Glob(filepath.Join(dir, "projects", "*", x.AgentSessionID+".jsonl"))
	if err != nil || len(m) == 0 {
		return ""
	}
	return m[0]
}

// opcoesFuncionario monta as Options do Service dos funcionários que dependem do Claude em disco. O main parte delas (plano 72c: o Transcript
// ficava sem fiar e a conversa bifurcada nunca ligava). configDir devolve o CLAUDE_CONFIG_DIR da conta ("" = padrão).
func opcoesFuncionario(dataDir string, configDir func(conta string) string) funcionario.Options {
	return funcionario.Options{
		DataDir: dataDir,
		Transcript: func(conta, agenteSessaoID string) string {
			return claudeTranscript(configDir(conta), store.Session{Agent: api.AgentClaude, AgentSessionID: agenteSessaoID})
		},
	}
}
