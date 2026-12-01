package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Erros de domínio (o servidor traduz para 400/409).
var (
	ErrNotRepo = errors.New("a pasta não está dentro de um repositório git")
	ErrNoBase  = errors.New("o repositório não tem origin/main nem main para partir (faça um commit inicial)")
)

// NotRemovableError: o worktree não pode ser removido agora; Reasons diz o que falta.
type NotRemovableError struct{ Reasons []string }

func (e *NotRemovableError) Error() string {
	return "não é possível remover o worktree: " + strings.Join(e.Reasons, "; ")
}

// Worktree é o worktree que o Podium criou para uma sessão.
type Worktree struct {
	Repo    string // raiz do repositório principal
	Path    string // <repo>/.claude/worktrees/<slug>
	Branch  string // podium/<slug>
	BaseRef string // de onde saiu (origin/main, main...)
	BaseSHA string // commit de onde saiu
}

// Options configura o Service. Zero vale o padrão.
type Options struct {
	Run           Runner
	LocalTimeout  time.Duration // cada comando git local (padrão 5 s)
	FetchTimeout  time.Duration // git fetch antes de criar/remover (padrão 20 s)
	PRTimeout     time.Duration // cada chamada ao gh (padrão 8 s)
	CacheTTL      time.Duration // estado local e PR (padrão 30 s)
	RateLimitWait time.Duration // pausa do gh após 429 (padrão 60 s)
	Backoff       time.Duration // primeira espera do retry do gh (padrão 300 ms, dobra)
	Attempts      int           // tentativas do gh em falha temporária (padrão 3)
	Now           func() time.Time
	Sleep         func(ctx context.Context, d time.Duration)
}

// Service roda git/gh com trava por repositório, cache curto e limites.
type Service struct {
	o Options

	lmu   sync.Mutex
	locks map[string]*sync.Mutex

	local  *cache[localState]
	pr     *cache[*prSnapshot]
	checks *cache[removability]

	ghMu      sync.Mutex
	ghBlocked time.Time // gh em pausa (429) até este instante
}

// New cria o Service.
func New(o Options) *Service {
	if o.Run == nil {
		o.Run = ExecRunner{}
	}
	if o.LocalTimeout <= 0 {
		o.LocalTimeout = 5 * time.Second
	}
	if o.FetchTimeout <= 0 {
		o.FetchTimeout = 20 * time.Second
	}
	if o.PRTimeout <= 0 {
		o.PRTimeout = 8 * time.Second
	}
	if o.CacheTTL <= 0 {
		o.CacheTTL = 30 * time.Second
	}
	if o.RateLimitWait <= 0 {
		o.RateLimitWait = 60 * time.Second
	}
	if o.Backoff <= 0 {
		o.Backoff = 300 * time.Millisecond
	}
	if o.Attempts <= 0 {
		o.Attempts = 3
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Sleep == nil {
		o.Sleep = func(ctx context.Context, d time.Duration) {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-t.C:
			case <-ctx.Done():
			}
		}
	}
	return &Service{o: o, locks: map[string]*sync.Mutex{},
		local: newCache[localState](o.Now), pr: newCache[*prSnapshot](o.Now), checks: newCache[removability](o.Now)}
}

func (s *Service) lock(repo string) func() {
	s.lmu.Lock()
	mu := s.locks[repo]
	if mu == nil {
		mu = &sync.Mutex{}
		s.locks[repo] = mu
	}
	s.lmu.Unlock()
	mu.Lock()
	return mu.Unlock
}

// git roda git numa pasta com timeout; recusa argumentos destrutivos.
func (s *Service) git(ctx context.Context, dir string, timeout time.Duration, args ...string) (string, error) {
	if err := checkSeguro(args); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return s.o.Run.Run(ctx, dir, "git", args...)
}

func (s *Service) gitLocal(ctx context.Context, dir string, args ...string) (string, error) {
	return s.git(ctx, dir, s.o.LocalTimeout, args...)
}

func isNotRepo(err error) bool {
	var re *RunError
	return errors.As(err, &re) && strings.Contains(re.Stderr, "not a git repository")
}

// repoRoot devolve a raiz do repositório principal (mesmo se folder estiver dentro de outro worktree).
func (s *Service) repoRoot(ctx context.Context, folder string) (string, error) {
	out, err := s.gitLocal(ctx, folder, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		if isNotRepo(err) {
			return "", ErrNotRepo
		}
		return "", err
	}
	common := strings.TrimSpace(out)
	if filepath.Base(common) == ".git" {
		return filepath.Dir(common), nil
	}
	top, err := s.gitLocal(ctx, folder, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(top), nil
}

// resolveBase acha de onde o worktree parte: origin/main, origin/master, main, master (nessa ordem).
func (s *Service) resolveBase(ctx context.Context, repo string) (ref, sha string, err error) {
	for _, c := range [][2]string{{"origin/main", "refs/remotes/origin/main"}, {"origin/master", "refs/remotes/origin/master"},
		{"main", "refs/heads/main"}, {"master", "refs/heads/master"}} {
		out, e := s.gitLocal(ctx, repo, "rev-parse", "--verify", "--quiet", c[1]+"^{commit}")
		if e == nil && strings.TrimSpace(out) != "" {
			return c[0], strings.TrimSpace(out), nil
		}
	}
	return "", "", ErrNoBase
}

// fetchBase atualiza origin/main (melhor esforço: sem rede ou sem origin, segue com o que há).
func (s *Service) fetchBase(ctx context.Context, repo string) {
	out, err := s.gitLocal(ctx, repo, "remote")
	if err != nil || !hasLine(out, "origin") {
		return
	}
	_, _ = s.git(ctx, repo, s.o.FetchTimeout, "fetch", "--quiet", "--no-tags", "origin", "main")
}

func hasLine(out, want string) bool {
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(l) == want {
			return true
		}
	}
	return false
}

func (s *Service) branchExists(ctx context.Context, repo, branch string) bool {
	_, err := s.gitLocal(ctx, repo, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

// excluir .claude/worktrees do status do repositório sem mexer em arquivo versionado (info/exclude é local).
func (s *Service) excludeWorktrees(ctx context.Context, repo string) {
	out, err := s.gitLocal(ctx, repo, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	if err != nil {
		return
	}
	p := strings.TrimSpace(out)
	const line = ".claude/worktrees/"
	if b, err := os.ReadFile(p); err == nil && hasLine(string(b), line) {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString("\n# Podium: worktrees das sessões\n" + line + "\n")
}

var acentos = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o", "ú", "u", "ù", "u", "û", "u",
	"ü", "u", "ç", "c", "ñ", "n")

// Slug transforma o título em nome de pasta/branch seguro (a-z, 0-9 e hífen; até 40 caracteres).
func Slug(title string) string {
	var b strings.Builder
	dash := true
	for _, r := range acentos.Replace(strings.ToLower(strings.TrimSpace(title))) {
		switch {
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
			dash = false
		case !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	if s == "" {
		s = "sessao"
	}
	return s
}

// CreateWorktree cria <repo>/.claude/worktrees/<slug> numa branch nova podium/<slug> a partir de origin/main.
// Nunca reaproveita pasta ou branch existente. Sem repositório: ErrNotRepo. O que falhar a meio é desfeito.
func (s *Service) CreateWorktree(ctx context.Context, folder, title string) (Worktree, error) {
	root, err := s.repoRoot(ctx, folder)
	if err != nil {
		return Worktree{}, err
	}
	unlock := s.lock(root)
	defer unlock()
	s.excludeWorktrees(ctx, root)
	s.fetchBase(ctx, root)
	ref, sha, err := s.resolveBase(ctx, root)
	if err != nil {
		return Worktree{}, err
	}
	slug := Slug(title)
	for i := 1; i <= 200; i++ {
		name := slug
		if i > 1 {
			name = fmt.Sprintf("%s-%d", slug, i)
		}
		path := filepath.Join(root, ".claude", "worktrees", name)
		branch := "podium/" + name
		if _, err := os.Lstat(path); err == nil || s.branchExists(ctx, root, branch) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return Worktree{}, err
		}
		if _, err := s.git(ctx, root, s.o.FetchTimeout, "worktree", "add", "-b", branch, path, sha); err != nil {
			_ = os.Remove(path) // só remove se estiver vazia (não é recursivo)
			var re *RunError
			if errors.As(err, &re) && strings.Contains(re.Stderr, "already exists") {
				continue // corrida com algo de fora do lock: próximo nome
			}
			return Worktree{}, fmt.Errorf("criar worktree: %w", err)
		}
		return Worktree{Repo: root, Path: path, Branch: branch, BaseRef: ref, BaseSHA: sha}, nil
	}
	return Worktree{}, errors.New("não achei um nome livre para o worktree")
}

// Rollback desfaz um worktree recém-criado que não chegou a ser usado: remove o worktree (sem força: se tiver
// qualquer alteração, fica) e apaga a branch só se ainda aponta para o commit de partida (nenhum commit próprio).
func (s *Service) Rollback(ctx context.Context, w Worktree) error {
	unlock := s.lock(w.Repo)
	defer unlock()
	if _, err := s.gitLocal(ctx, w.Repo, "worktree", "remove", w.Path); err != nil {
		return err
	}
	s.invalidate(w.Path)
	_, err := s.gitLocal(ctx, w.Repo, "update-ref", "-d", "refs/heads/"+w.Branch, w.BaseSHA)
	return err
}

// removability é o veredito de "pode remover agora?".
type removability struct {
	OK            bool
	Gone          bool // a pasta já não existe
	MergedByGit   bool // a branch está em origin/main (pode apagar a branch com segurança)
	Tip           string
	Reasons       []string
	IgnoredBranch bool
}

// check decide se o worktree pode ser removido: limpo, na branch dele e mergeado (por git ou por PR mergeado
// cujo último commit é o da branch local). Só lê.
func (s *Service) check(ctx context.Context, w Worktree, pr *prSnapshot) removability {
	if _, err := os.Lstat(w.Path); err != nil {
		if os.IsNotExist(err) {
			return removability{OK: true, Gone: true}
		}
		// Qualquer outro erro (permissão, I/O) não prova que a pasta sumiu: não é "já removido".
		return removability{Reasons: []string{"não consegui verificar a pasta do worktree: " + firstLine(err.Error())}}
	}
	var r removability
	no := func(msg string) { r.Reasons = append(r.Reasons, msg) }
	ls, err := s.readLocal(ctx, w.Path)
	if err != nil {
		no("não consegui ler o estado do worktree: " + firstLine(err.Error()))
		return r
	}
	if ls.Branch != w.Branch {
		no(fmt.Sprintf("o worktree está em %q, não em %q", ls.Branch, w.Branch))
	}
	if ls.Dirty > 0 {
		no(fmt.Sprintf("há %d arquivo(s) alterados ou novos: faça commit antes", ls.Dirty))
	}
	if extra := s.ignoredNaoRegeneravel(ctx, w.Path); len(extra) > 0 {
		no("há arquivos ignorados pelo git que não dá para recriar (" + strings.Join(extra, ", ") + "): copie ou apague você mesmo antes de remover")
	}
	tipOut, err := s.gitLocal(ctx, w.Repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+w.Branch)
	if err != nil {
		no("a branch " + w.Branch + " não existe mais")
		return r
	}
	r.Tip = strings.TrimSpace(tipOut)
	merged, err := s.isAncestor(ctx, w.Repo, r.Tip, w.BaseRef)
	switch {
	case err != nil:
		no("não consegui comparar a branch com " + w.BaseRef + ": " + firstLine(err.Error()))
	case merged:
		r.MergedByGit = true
	case pr != nil && pr.State == "mergeado" && pr.HeadSHA == r.Tip:
		// mergeado por squash/rebase: o PR guarda exatamente o que está na branch local
	default:
		no(fmt.Sprintf("a branch %s tem commits que ainda não estão em %s e o PR não consta como mergeado", w.Branch, w.BaseRef))
	}
	r.OK = len(r.Reasons) == 0
	return r
}

// regeneraveis são nomes de pastas/arquivos ignorados que se recriam (instalação, build, cache). Qualquer outro
// ignorado (.env, chaves, bancos locais, anotações) pode ser a única cópia: bloqueia a remoção.
var regeneraveis = map[string]bool{
	"node_modules": true, "dist": true, "build": true, "out": true, ".next": true, ".nuxt": true, ".turbo": true,
	".cache": true, ".parcel-cache": true, ".vite": true, "coverage": true, "target": true, "__pycache__": true,
	".pytest_cache": true, ".mypy_cache": true, ".ruff_cache": true, ".venv": true, "venv": true,
	".gradle": true, ".DS_Store": true, "playwright-report": true, "test-results": true, ".eslintcache": true,
	"tsconfig.tsbuildinfo": true,
	// plano 63: saída de build comum (a mensagem "arquivos ignorados que não dá para recriar (bin/)" bloqueava à toa)
	"bin": true, "obj": true, ".output": true, ".svelte-kit": true, ".angular": true, ".expo": true, "storybook-static": true,
	".turbo-cache": true, ".tox": true, ".nyc_output": true, ".swiftpm": true, ".build": true,
}

func regeneravel(path string) bool {
	p := strings.TrimSuffix(path, "/")
	base := p[strings.LastIndex(p, "/")+1:]
	return regeneraveis[base] || strings.HasSuffix(base, ".pyc") || strings.HasSuffix(base, ".log")
}

// ignoredNaoRegeneravel lista (no máximo 5 nomes) os arquivos ignorados do worktree que não são regeneráveis.
// Se não conseguir listar, devolve um aviso: na dúvida, não remove.
func (s *Service) ignoredNaoRegeneravel(ctx context.Context, path string) []string {
	out, err := s.gitLocal(ctx, path, "ls-files", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return []string{"não consegui listar os ignorados: " + firstLine(err.Error())}
	}
	var res []string
	total := 0
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || regeneravel(l) {
			continue
		}
		total++
		if len(res) < 5 {
			res = append(res, l)
		}
	}
	if total > len(res) {
		res = append(res, fmt.Sprintf("e mais %d", total-len(res)))
	}
	return res
}

func (s *Service) isAncestor(ctx context.Context, repo, commit, base string) (bool, error) {
	_, err := s.gitLocal(ctx, repo, "merge-base", "--is-ancestor", commit, base)
	if err == nil {
		return true, nil
	}
	var re *RunError
	if errors.As(err, &re) && re.Code == 1 {
		return false, nil
	}
	return false, err
}

// RemoveResult é o que a remoção fez.
type RemoveResult struct {
	Already       bool // já estava removido
	BranchDeleted bool
}

// RemoveWorktree remove o worktree só se estiver limpo e mergeado (veja check). Idempotente: se a pasta já
// sumiu, devolve Already. Nunca usa força: se o git recusar, devolve NotRemovableError com o motivo.
// A branch só é apagada se estiver comprovadamente em origin/main (apagar é por update-ref com o valor esperado).
//
// guards são verificações extras (ex.: outra sessão usando a pasta) executadas DENTRO do lock do repo, depois de
// check e imediatamente antes de remover; qualquer motivo devolvido bloqueia a remoção.
func (s *Service) RemoveWorktree(ctx context.Context, w Worktree, guards ...func() []string) (RemoveResult, error) {
	unlock := s.lock(w.Repo)
	defer unlock()
	s.fetchBase(ctx, w.Repo)
	s.invalidate(w.Path)
	pr, _ := s.prFor(ctx, w.Path, w.Branch, true)
	c := s.check(ctx, w, pr)
	if !c.OK {
		return RemoveResult{}, &NotRemovableError{Reasons: c.Reasons}
	}
	if c.Gone {
		return RemoveResult{Already: true}, nil
	}
	var motivos []string
	for _, g := range guards {
		if g != nil {
			motivos = append(motivos, g()...)
		}
	}
	if len(motivos) > 0 {
		return RemoveResult{}, &NotRemovableError{Reasons: motivos}
	}
	if _, err := s.gitLocal(ctx, w.Repo, "worktree", "remove", w.Path); err != nil {
		return RemoveResult{}, &NotRemovableError{Reasons: []string{firstLine(err.Error())}}
	}
	s.invalidate(w.Path)
	res := RemoveResult{}
	if c.MergedByGit {
		if _, err := s.gitLocal(ctx, w.Repo, "update-ref", "-d", "refs/heads/"+w.Branch, c.Tip); err == nil {
			res.BranchDeleted = true
		}
	}
	return res, nil
}
