package session

import (
	"context"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/git"
)

// PRDaSessao devolve o PR da branch da sessão como o gh o vê agora (plano 91.6: a integradora só confia no PR que o gh confirma).
// nil sem erro = sem PR, pasta fora de git, gh indisponível ou degradado (quem chama trata como "não confirmado").
func (m *Manager) PRDaSessao(ctx context.Context, id string) (*api.GitPR, error) {
	if m.opt.Git == nil {
		return nil, nil
	}
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return nil, err
	}
	if x.Folder == "" {
		return nil, nil
	}
	var wt *git.Worktree
	if m.opt.Worktrees != nil {
		if active, _ := m.opt.Worktrees.Active(ctx); active != nil {
			if w, ok := active[id]; ok {
				wt = &w
			}
		}
	}
	gs, err := m.opt.Git.Inspect(ctx, x.Folder, wt, true)
	if err != nil || gs == nil {
		return nil, nil
	}
	return gs.PR, nil
}

// VivasDa conta as executoras vivas da orquestradora (o limite por orquestradora vale também para a abertura automática).
func (m *Manager) VivasDa(ctx context.Context, mae string) (int, error) {
	kids, err := m.aliveChildren(ctx, mae)
	return len(kids), err
}
