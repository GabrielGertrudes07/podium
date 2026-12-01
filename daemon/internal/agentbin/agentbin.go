// Package agentbin acha os binários dos agentes (claude, codex) para o daemon.
//
// O launchd começa com PATH mínimo (/usr/bin:/bin:...): o `claude` do instalador nativo vive em ~/.local/bin e
// não seria achado. Resolve procura no PATH do daemon e, se faltar, nos diretórios onde os instaladores costumam
// colocá-lo. Não achar é um erro com mensagem acionável (NotFoundError), que o servidor devolve como 424.
package agentbin

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// NotFoundError: o binário do agente não está no PATH do daemon nem nos diretórios comuns.
type NotFoundError struct {
	Name string // "claude" ou "codex"
	Path string // PATH do daemon no momento
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("%s não encontrado no PATH do daemon (PATH=%s). Rode o instalador de novo (scripts/instalar.sh), que grava o PATH do seu shell no LaunchAgent, ou instale o %s e rode o instalador.",
		e.Name, e.Path, e.Name)
}

// DiretoriosSistema são os diretórios fora do HOME que Resolve também procura. Variável só para os testes de quem usa o
// resolvedor isolarem a busca da máquina real (um gh em /opt/homebrew/bin não pode mudar o resultado do teste).
var DiretoriosSistema = []string{"/opt/homebrew/bin", "/usr/local/bin"}

// diretoriosComuns são os lugares onde claude/codex costumam ficar quando o PATH do daemon não os inclui.
func diretoriosComuns() []string {
	dirs := append([]string(nil), DiretoriosSistema...)
	if h, err := os.UserHomeDir(); err == nil {
		dirs = append([]string{
			filepath.Join(h, ".local", "bin"),
			filepath.Join(h, ".npm-global", "bin"),
			filepath.Join(h, ".bun", "bin"),
			filepath.Join(h, ".claude", "local"),
			filepath.Join(h, ".volta", "bin"),
		}, dirs...)
	}
	return dirs
}

func executavel(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0
}

// Resolve devolve o caminho do binário `name`. configured (caminho fixo, opcional) vence sem ser verificado; depois o PATH do
// processo; depois os diretórios comuns.
func Resolve(name, configured string) (string, error) {
	if configured != "" {
		return configured, nil // escolha explícita: vale como está (se não existir, o erro é do exec, com o caminho)
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	for _, d := range diretoriosComuns() {
		if p := filepath.Join(d, name); executavel(p) {
			return p, nil
		}
	}
	return "", &NotFoundError{Name: name, Path: os.Getenv("PATH")}
}
