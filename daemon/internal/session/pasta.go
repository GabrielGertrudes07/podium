package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// ensureFolder cumpre `create_folder` (plano 13): se a pasta não existe, cria com mkdir -p, mas só dentro do
// home do usuário. Sem git init. Pasta que já existe não muda nada (idempotente). Recusa, com mensagem em
// português: caminho relativo, fora do home (inclusive por ".." e por link simbólico), caminho que é arquivo
// e worktree=true em pasta nova (worktree exige repositório git). Atualiza req.Folder para o caminho limpo.
func (m *Manager) ensureFolder(req *api.CreateSessionRequest) error {
	home := m.opt.Home
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return &InvalidError{"não foi possível descobrir a pasta pessoal do usuário"}
		}
		home = h
	}
	p := strings.TrimSpace(req.Folder)
	if strings.ContainsRune(p, 0) {
		return &InvalidError{"folder inválido"}
	}
	switch {
	case p == "~":
		p = home
	case strings.HasPrefix(p, "~/"):
		p = filepath.Join(home, p[2:])
	}
	if !filepath.IsAbs(p) {
		return &InvalidError{"folder precisa ser um caminho absoluto (ou começar por ~) para criar a pasta"}
	}
	p = filepath.Clean(p) // resolve ".." só no texto; é este caminho limpo que vai ao disco

	if st, err := os.Stat(p); err == nil {
		if !st.IsDir() {
			return &InvalidError{fmt.Sprintf("%s é um arquivo, não uma pasta", p)}
		}
		req.Folder = p // já existe: nada a criar
		return nil
	}

	if req.Worktree {
		return &InvalidError{"worktree exige um repositório git: uma pasta nova não é repositório; desmarque “Usar worktree” ou escolha um repositório existente"}
	}
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		return &InvalidError{"não foi possível ler a pasta pessoal do usuário"}
	}
	foraDoHome := &InvalidError{"só é possível criar pastas dentro da pasta pessoal do usuário"}
	if !dentroDe(home, p) && !dentroDe(realHome, p) {
		return foraDoHome
	}
	// o ancestral mais fundo que existe (Lstat: link quebrado conta como existente) precisa ser pasta real dentro do home
	anc := p
	for {
		if _, err := os.Lstat(anc); err == nil {
			break
		}
		up := filepath.Dir(anc)
		if up == anc {
			return foraDoHome
		}
		anc = up
	}
	real, err := filepath.EvalSymlinks(anc)
	if err != nil {
		return &InvalidError{fmt.Sprintf("%s é um link quebrado: não dá para criar a pasta nele", anc)}
	}
	if !dentroDe(realHome, real) {
		return foraDoHome // symlink que leva para fora do home
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() {
		return &InvalidError{fmt.Sprintf("%s é um arquivo, não uma pasta", anc)}
	}
	if err := os.MkdirAll(p, 0o755); err != nil {
		return &InvalidError{fmt.Sprintf("não foi possível criar a pasta: %v", err)}
	}
	req.Folder = p
	return nil
}

// dentroDe diz se p é base ou fica abaixo dela (comparação por texto; ambos já limpos).
func dentroDe(base, p string) bool {
	base = filepath.Clean(base)
	return p == base || strings.HasPrefix(p, base+string(filepath.Separator))
}
