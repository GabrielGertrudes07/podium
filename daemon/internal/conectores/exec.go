package conectores

import (
	"context"
	"os"
	"os/exec"
)

// RodarClaudeMcpList é o Descobridor.Rodar real: `claude mcp list` na pasta da sessão, com o login da conta. claude resolve o
// binário na hora (agentbin); env são as variáveis extras da conta (CLAUDE_CONFIG_DIR). Erro de início ou de saída vira erro.
func RodarClaudeMcpList(claude func() (string, error), env func(account string) []string) func(ctx context.Context, account, dir string) ([]byte, error) {
	return func(ctx context.Context, account, dir string) ([]byte, error) {
		bin, err := claude()
		if err != nil {
			return nil, err
		}
		cmd := exec.CommandContext(ctx, bin, "mcp", "list")
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			cmd.Dir = dir
		}
		cmd.Env = os.Environ()
		if env != nil {
			cmd.Env = append(cmd.Env, env(account)...)
		}
		return cmd.Output() // só o stdout; o stderr do claude não entra na lista
	}
}
