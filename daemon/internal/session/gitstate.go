package session

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/git"
)

// Plano 08: worktree opcional por sessão e estado de git/PR. Tudo aqui é opcional: sem Options.Git o daemon
// funciona como antes (worktree:true vira 400 explicando; `git` fica null).

const (
	gitListBudget   = 2 * time.Second // quanto a lista espera pelo git antes de devolver o que já tem
	gitDetailBudget = 12 * time.Second
	gitParallel     = 4
)

// ErrNoWorktree: a sessão não tem worktree do Podium (o servidor traduz para 404).
var ErrNoWorktree = git.ErrNoWorktree

// prepareWorktree cria o worktree pedido em req.Worktree. Devolve nil sem erro se não foi pedido.
func (m *Manager) prepareWorktree(ctx context.Context, req api.CreateSessionRequest) (*git.Worktree, string, string, error) {
	if !req.Worktree {
		return nil, "", "", nil
	}
	if m.opt.Git == nil || m.opt.Worktrees == nil {
		return nil, "", "", &InvalidError{"worktree indisponível neste daemon"}
	}
	w, err := m.opt.Git.CreateWorktree(ctx, req.Folder, req.Title)
	switch {
	case errors.Is(err, git.ErrNotRepo):
		return nil, "", "", &InvalidError{"a pasta não está dentro de um repositório git: desmarque “Usar worktree” ou escolha um repositório"}
	case errors.Is(err, git.ErrNoBase):
		return nil, "", "", &InvalidError{err.Error()}
	case err != nil:
		return nil, "", "", err
	}
	// pasta dentro do repositório: a sessão abre na mesma subpasta, dentro do worktree
	folder := w.Path
	if rel, err := filepath.Rel(w.Repo, req.Folder); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		if st, err := os.Stat(filepath.Join(w.Path, rel)); err == nil && st.IsDir() {
			folder = filepath.Join(w.Path, rel)
		}
	}
	setupMsg, _ := setupWorktree(ctx, w.Repo, w.Path) // plano 107: falha vira aviso no evento, a sessão abre
	return &w, folder, setupMsg, nil
}

// undoWorktree desfaz um worktree recém-criado cuja sessão não chegou a existir (melhor esforço: nunca com força).
// Devolve true se desfez. Se não deu (sobrou alteração, git recusou), o worktree fica e a falha vai para o log.
func (m *Manager) undoWorktree(ctx context.Context, w *git.Worktree) bool {
	if w == nil {
		return false
	}
	if err := m.opt.Git.Rollback(context.WithoutCancel(ctx), *w); err != nil {
		log.Printf("worktree %s não foi desfeito (fica no disco): %v", w.Path, err)
		return false
	}
	return true
}

// withGit preenche Session.Git. Lê no máximo gitParallel pastas ao mesmo tempo e espera no máximo `budget`:
// o que não ficou pronto sai com git=null e a leitura segue em segundo plano, aquecendo o cache para a próxima.
// withPR=false (lista) nunca chama o gh; só mostra o PR que já está em cache.
func (m *Manager) withGit(ctx context.Context, ss []api.Session, withPR bool, budget time.Duration) {
	if m.opt.Git == nil || len(ss) == 0 {
		return
	}
	var active map[string]git.Worktree
	if m.opt.Worktrees != nil {
		active, _ = m.opt.Worktrees.Active(ctx)
	}
	results := make([]*api.GitState, len(ss))
	var mu sync.Mutex
	closed := false
	sem := make(chan struct{}, gitParallel)
	var wg sync.WaitGroup
	for i := range ss {
		wt, hasWT := active[ss[i].ID]
		if ss[i].Folder == "" || (ss[i].Status == api.StatusEncerrada && !hasWT) {
			continue
		}
		if _, err := os.Stat(ss[i].Folder); err != nil {
			continue // pasta sumiu (worktree removido): nada a ler
		}
		var wtp *git.Worktree
		if hasWT {
			wtp = &wt
		}
		wg.Add(1)
		go func(i int, dir string, wtp *git.Worktree) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			gs, err := m.opt.Git.Inspect(ctx, dir, wtp, withPR)
			if err != nil {
				return // fora de git: git fica null
			}
			mu.Lock()
			if !closed {
				results[i] = gs
			}
			mu.Unlock()
		}(i, ss[i].Folder, wtp)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	timer := time.NewTimer(budget)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	case <-ctx.Done():
	}
	mu.Lock()
	closed = true
	for i, gs := range results {
		ss[i].Git = gs
	}
	mu.Unlock()
}

// RemoveWorktree remove o worktree que o Podium criou para a sessão. Exige confirm, sessão encerrada, worktree
// limpo e mergeado (veja git.Service.RemoveWorktree). Nunca usa força. Repetir devolve already=true.
func (m *Manager) RemoveWorktree(ctx context.Context, id string, confirm bool) (api.WorktreeRemoved, error) {
	if !confirm {
		return api.WorktreeRemoved{}, &InvalidError{"confirm precisa ser true: a remoção apaga a pasta do worktree"}
	}
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.WorktreeRemoved{}, err
	}
	if m.opt.Git == nil || m.opt.Worktrees == nil {
		return api.WorktreeRemoved{}, ErrNoWorktree
	}
	rec, err := m.opt.Worktrees.Get(ctx, id)
	if err != nil {
		return api.WorktreeRemoved{}, err
	}
	if x.Status != api.StatusEncerrada {
		return api.WorktreeRemoved{}, &git.NotRemovableError{Reasons: []string{"a sessão ainda está ativa: encerre-a antes de remover o worktree"}}
	}
	// Roda dentro do lock do repo, logo antes de remover: relê o status desta sessão (pode ter sido reaberta desde
	// a checagem acima) e recusa se qualquer sessão viva (inclusive filha) tem a pasta dentro do worktree.
	guard := func() []string {
		var motivos []string
		cur, err := m.st.GetSession(ctx, id)
		if err != nil {
			return []string{"não consegui reler a sessão: " + err.Error()}
		}
		if cur.Status != api.StatusEncerrada {
			motivos = append(motivos, "a sessão ainda está ativa: encerre-a antes de remover o worktree")
		}
		todas, err := m.st.ListSessions(ctx)
		if err != nil {
			return append(motivos, "não consegui listar as sessões: "+err.Error())
		}
		raiz := filepath.Clean(rec.Path)
		for _, o := range todas {
			if o.ID == id || o.Status == api.StatusEncerrada {
				continue
			}
			f := filepath.Clean(o.Folder)
			if f == raiz || strings.HasPrefix(f, raiz+string(filepath.Separator)) {
				motivos = append(motivos, fmt.Sprintf("a sessão %q ainda está aberta dentro desta pasta: encerre-a antes", o.Title))
			}
		}
		return motivos
	}
	res, err := m.opt.Git.RemoveWorktree(ctx, rec.Worktree, guard)
	if err != nil {
		return api.WorktreeRemoved{}, err
	}
	if err := m.opt.Worktrees.MarkRemoved(ctx, id); err != nil {
		return api.WorktreeRemoved{}, err
	}
	return api.WorktreeRemoved{Removed: !res.Already, Already: res.Already, Path: rec.Path, Branch: rec.Branch, BranchDeleted: res.BranchDeleted}, nil
}

// DiffGit devolve o diff da pasta da sessão contra a base (plano 146, só leitura). arquivo != "" traz as linhas só desse
// arquivo (paginação por arquivo no celular). Sem git configurado ou pasta fora de repositório: ErrNoWorktree/ErrNotRepo.
func (m *Manager) DiffGit(ctx context.Context, id, arquivo string) (api.DiffSessao, error) {
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.DiffSessao{}, err
	}
	if m.opt.Git == nil {
		return api.DiffSessao{}, ErrNoWorktree
	}
	return m.opt.Git.Diff(ctx, x.Folder, arquivo)
}
