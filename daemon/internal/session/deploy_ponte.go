package session

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/deploy"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 181: ponte entre o pacote deploy e o gerenciador de sessões.

// AoEncerrar registra um gancho chamado (síncrono, deve ser leve) quando uma sessão passa a encerrada.
// Chame antes de aceitar sessões; a lista não é protegida por lock.
func (m *Manager) AoEncerrar(fn func(id string)) { m.ganchosEncerrar = append(m.ganchosEncerrar, fn) }

// DeployFonte entrega ao pacote deploy o que ele precisa das sessões.
func (m *Manager) DeployFonte() deploy.Sessoes { return fonteDeploy{m} }

type fonteDeploy struct{ m *Manager }

func (f fonteDeploy) Viva(ctx context.Context, id string) (bool, error) {
	x, err := f.m.st.GetSession(ctx, id)
	if err != nil {
		return false, err
	}
	return x.Status != api.StatusEncerrada, nil
}

func (f fonteDeploy) Registrar(ctx context.Context, id, tipo, dados string) {
	_ = f.m.st.AddEvent(ctx, id, tipo, dados, store.Now())
}

// Alvo acha a raiz do repositório da sessão (o repo de origem do worktree do Podium, ou o toplevel da pasta) e lê o [deploy].
func (f fonteDeploy) Alvo(ctx context.Context, id string) (string, deploy.Config, error) {
	x, err := f.m.st.GetSession(ctx, id)
	if err != nil {
		return "", deploy.Config{}, err
	}
	repo := ""
	if f.m.opt.Worktrees != nil {
		if ativos, err := f.m.opt.Worktrees.Active(ctx); err == nil {
			if w, ok := ativos[id]; ok {
				repo = w.Repo
			}
		}
	}
	if repo == "" && x.Folder != "" {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(cctx, "git", "-C", x.Folder, "rev-parse", "--show-toplevel").Output(); err == nil {
			repo = strings.TrimSpace(string(out))
		}
	}
	if repo == "" {
		return "", deploy.Config{}, deploy.ErrSemDeploy
	}
	cfg, err := LerDeploy(repo)
	if err != nil {
		return "", deploy.Config{}, err
	}
	return repo, cfg, nil
}

// PR devolve o PR da sessão como o gh o viu (número, se foi mergeado, checks e commit de merge).
func (f fonteDeploy) PR(ctx context.Context, id string) (deploy.EstadoPR, error) {
	s, err := f.m.Get(ctx, id)
	if err != nil {
		return deploy.EstadoPR{}, err
	}
	if s.Git == nil || s.Git.PR == nil {
		return deploy.EstadoPR{}, nil
	}
	pr := s.Git.PR
	return deploy.EstadoPR{Numero: pr.Number, Mergeado: pr.State == api.PRMergeado, Checks: pr.Checks.State, Commit: pr.MergeSHA}, nil
}

// Verificar: o deploy só roda do commit que o PR mergeou. Ver verificarCheckout.
func (f fonteDeploy) Verificar(ctx context.Context, id, merge string) (string, deploy.Config, string, error) {
	repo, _, err := f.Alvo(ctx, id)
	if err != nil {
		return "", deploy.Config{}, "", err
	}
	cfg, commit, err := verificarCheckout(ctx, repo, merge)
	if err != nil {
		return "", deploy.Config{}, "", err
	}
	return repo, cfg, commit, nil
}

const fetchTimeout = 60 * time.Second

// verificarCheckout confere, SEM mexer na pasta (nada de checkout, pull ou reset), que dir está no commit de merge do PR ou
// num que o contém, com a árvore limpa; exige HEAD == merge ou HEAD publicado em origin/<padrão> (nunca commit local); lê o [deploy] de `git show HEAD:.podium/worktree.toml` (nunca do arquivo solto) e
// devolve o commit curto do HEAD verificado, que é o que vai ao ar. Qualquer falha de conferência é *deploy.CheckoutError.
// O fetch busca o objeto do merge e atualiza as referências remotas; falha de fetch só é dita se o merge continuar ausente.
func verificarCheckout(ctx context.Context, dir, merge string) (deploy.Config, string, error) {
	merge = strings.TrimSpace(merge)
	if merge == "" {
		return deploy.Config{}, "", &deploy.CheckoutError{Motivo: "o GitHub não informou o commit de merge do PR: não dá para conferir o checkout; confira o PR e tente de novo"}
	}
	run := func(timeout time.Duration, args ...string) (string, error) {
		cctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		cmd := exec.CommandContext(cctx, "git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	_, fetchErr := run(fetchTimeout, "fetch", "--quiet")
	if _, err := run(5*time.Second, "cat-file", "-e", merge+"^{commit}"); err != nil {
		motivo := "o commit mergeado " + curto(merge) + " não existe neste checkout: rode git pull"
		if fetchErr != nil {
			motivo += " (o git fetch também falhou: " + fetchErr.Error() + ")"
		}
		return deploy.Config{}, "", &deploy.CheckoutError{Motivo: motivo}
	}
	head, err := run(5*time.Second, "rev-parse", "HEAD")
	if err != nil {
		return deploy.Config{}, "", &deploy.CheckoutError{Motivo: "não consegui ler o HEAD do checkout de deploy: " + err.Error()}
	}
	if _, err := run(5*time.Second, "merge-base", "--is-ancestor", merge, head); err != nil {
		return deploy.Config{}, "", &deploy.CheckoutError{Motivo: "checkout local não está no commit mergeado (HEAD " + curto(head) + ", merge " + curto(merge) + "): rode git pull"}
	}
	if head != merge {
		// HEAD à frente do merge: só vale se já está publicado na branch padrão do origin (nada de commit local).
		if !publicadoNaPadrao(run, head) {
			return deploy.Config{}, "", &deploy.CheckoutError{Motivo: "HEAD " + curto(head) + " tem commits não publicados (não está em origin na branch padrão): rode git pull/reset para o commit mergeado " + curto(merge)}
		}
	}
	if st, err := run(10*time.Second, "status", "--porcelain"); err != nil {
		return deploy.Config{}, "", &deploy.CheckoutError{Motivo: "não consegui ler o estado do checkout de deploy: " + err.Error()}
	} else if st != "" {
		return deploy.Config{}, "", &deploy.CheckoutError{Motivo: "o checkout de deploy tem alterações não commitadas ou arquivos novos: limpe ou guarde antes (git status)"}
	}
	if tem, err := run(5*time.Second, "ls-tree", "--name-only", head, "--", worktreeConfigPath); err != nil {
		return deploy.Config{}, "", &deploy.CheckoutError{Motivo: "não consegui ler o commit mergeado: " + err.Error()}
	} else if tem == "" {
		return deploy.Config{}, "", deploy.ErrSemDeploy
	}
	raw, err := run(5*time.Second, "show", head+":"+worktreeConfigPath)
	if err != nil {
		return deploy.Config{}, "", &deploy.CheckoutError{Motivo: "não li o " + worktreeConfigPath + " do HEAD verificado: " + err.Error()}
	}
	cfg, err := lerDeployTexto(raw)
	if err != nil {
		return deploy.Config{}, "", err
	}
	short, err := run(5*time.Second, "rev-parse", "--short", head)
	if err != nil {
		short = curto(head)
	}
	return cfg, short, nil
}

// publicadoNaPadrao diz se head está contido na branch padrão do origin (origin/HEAD; sem ela, origin/main ou origin/master).
func publicadoNaPadrao(run func(time.Duration, ...string) (string, error), head string) bool {
	ref := ""
	if out, err := run(5*time.Second, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil && out != "" {
		ref = out
	} else {
		for _, c := range []string{"origin/main", "origin/master"} {
			if _, err := run(5*time.Second, "rev-parse", "--verify", "--quiet", c+"^{commit}"); err == nil {
				ref = c
				break
			}
		}
	}
	if ref == "" {
		return false
	}
	_, err := run(5*time.Second, "merge-base", "--is-ancestor", head, ref)
	return err == nil
}

func curto(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}
