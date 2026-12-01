package session

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/git"
)

// LimparWorktreesEncerrados (plano 63, item E) remove sozinho o worktree de sessão encerrada cujo PR já foi mergeado
// (ou cuja branch já está na base) e que não tem alteração commitável. É só um laço sobre RemoveWorktree: as garantias
// são as dele — sessão viva (ou outra aberta dentro da pasta) bloqueia, commit fora de PR bloqueia, alteração não
// commitada e ignorado não regenerável (.env…) bloqueiam. Nunca usa força. Devolve os ids removidos.
// `tentaApos` guarda quando cada recusado pode ser reavaliado (cada tentativa faz fetch e consulta o gh).
func (m *Manager) LimparWorktreesEncerrados(ctx context.Context, tentaApos map[string]time.Time, recuo time.Duration) []string {
	if m.opt.Git == nil || m.opt.Worktrees == nil {
		return nil
	}
	ativos, err := m.opt.Worktrees.Active(ctx)
	if err != nil {
		log.Printf("podiumd: limpeza de worktrees: %v", err)
		return nil
	}
	var removidos []string
	for id := range ativos {
		if ctx.Err() != nil {
			break
		}
		if t, ok := tentaApos[id]; ok && time.Now().Before(t) {
			continue
		}
		x, err := m.st.GetSession(ctx, id)
		if err != nil || x.Status != api.StatusEncerrada {
			continue // sessão viva (ou sumida): nem tenta
		}
		if _, err := m.RemoveWorktree(ctx, id, true); err != nil {
			var nr *git.NotRemovableError
			if !errors.As(err, &nr) {
				log.Printf("podiumd: limpeza de worktrees (%s): %v", id, err)
			}
			tentaApos[id] = time.Now().Add(recuo)
			continue
		}
		delete(tentaApos, id)
		removidos = append(removidos, id)
	}
	return removidos
}

// RunLimpezaWorktrees roda LimparWorktreesEncerrados a cada `cada` até o contexto acabar (primeira passada após 1 min).
func (m *Manager) RunLimpezaWorktrees(ctx context.Context, cada time.Duration) {
	tentaApos := map[string]time.Time{}
	espera := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(espera):
		}
		if r := m.LimparWorktreesEncerrados(ctx, tentaApos, 6*cada); len(r) > 0 {
			log.Printf("podiumd: removi %d worktree(s) de sessões encerradas com PR mergeado", len(r))
		}
		espera = cada
	}
}
