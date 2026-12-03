package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// DegradedError é uma falha do gh/rede que vira o campo `degradado` (nunca derruba a sessão).
type DegradedError struct{ Msg string }

func (e *DegradedError) Error() string { return e.Msg }

type localState struct {
	Branch         string
	Ahead, Behind  int
	Dirty          int
	Detached       bool
	DefaultOrEmpty bool // main/master/destacado: não há PR a procurar
}

// prSnapshot é o PR da branch como o gh devolveu.
type prSnapshot struct {
	Number  int
	State   string // aberto | mergeado | fechado
	URL     string
	HeadSHA string
	// MergeSHA (planos 178 e 184): commit de merge no remoto, só com o PR mergeado. Vazio se o gh não informou.
	MergeSHA string
	Checks   api.GitChecks
}

func (s *Service) invalidate(dir string) {
	s.local.drop("local:" + dir)
}

// readLocal lê branch, à frente/atrás e arquivos sujos de uma pasta (só leitura; GIT_OPTIONAL_LOCKS=0).
func (s *Service) readLocal(ctx context.Context, dir string) (localState, error) {
	out, err := s.gitLocal(ctx, dir, "status", "--porcelain=v2", "--branch", "--untracked-files=normal")
	if err != nil {
		if isNotRepo(err) {
			return localState{}, ErrNotRepo
		}
		return localState{}, err
	}
	var ls localState
	hasAB := false
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "# branch.head "):
			ls.Branch = strings.TrimPrefix(l, "# branch.head ")
		case strings.HasPrefix(l, "# branch.ab "):
			f := strings.Fields(strings.TrimPrefix(l, "# branch.ab "))
			if len(f) == 2 {
				a, e1 := strconv.Atoi(strings.TrimPrefix(f[0], "+"))
				b, e2 := strconv.Atoi(strings.TrimPrefix(f[1], "-"))
				if e1 == nil && e2 == nil {
					ls.Ahead, ls.Behind, hasAB = a, b, true
				}
			}
		case l == "" || strings.HasPrefix(l, "#"):
		default:
			ls.Dirty++
		}
	}
	if ls.Branch == "(detached)" {
		ls.Detached = true
		ls.Branch = "(HEAD destacado)"
	}
	ls.DefaultOrEmpty = ls.Detached || ls.Branch == "" || ls.Branch == "main" || ls.Branch == "master"
	if !hasAB && !ls.DefaultOrEmpty {
		if ref, _, err := s.resolveBase(ctx, dir); err == nil {
			if cnt, err := s.gitLocal(ctx, dir, "rev-list", "--left-right", "--count", ref+"...HEAD"); err == nil {
				if f := strings.Fields(cnt); len(f) == 2 {
					ls.Behind, _ = strconv.Atoi(f[0])
					ls.Ahead, _ = strconv.Atoi(f[1])
				}
			}
		}
	}
	return ls, nil
}

// ---- PR (gh) ----

type ghErrKind int

const (
	ghTemp ghErrKind = iota
	ghRate
	ghFinal
	ghNoPR
)

func classifyGH(err error) (ghErrKind, string) {
	var re *RunError
	if !errors.As(err, &re) {
		return ghFinal, "gh falhou: " + firstLine(err.Error())
	}
	low := strings.ToLower(re.Stderr)
	switch {
	case errors.Is(re.Err, exec.ErrNotFound):
		return ghFinal, "o gh não está instalado: sem dados de PR"
	case errors.Is(re.Err, context.DeadlineExceeded):
		return ghTemp, "o gh demorou demais para responder"
	case strings.Contains(low, "no pull requests found"):
		return ghNoPR, ""
	case strings.Contains(low, "rate limit") || strings.Contains(low, "http 429") || strings.Contains(low, "secondary rate"):
		return ghRate, "limite de requisições do GitHub atingido"
	case strings.Contains(low, "gh auth login") || strings.Contains(low, "http 401") || strings.Contains(low, "authentication"):
		return ghFinal, "o gh não está autenticado (rode gh auth login)"
	}
	for _, t := range []string{"timeout", "timed out", "could not resolve host", "connection", "http 5", "eof", "tls", "dial tcp", "network", "temporarily"} {
		if strings.Contains(low, t) {
			return ghTemp, "sem conexão estável com o GitHub: " + firstLine(re.Stderr)
		}
	}
	return ghFinal, "o gh falhou: " + firstLine(re.Stderr)
}

type ghPRJSON struct {
	Number      int    `json:"number"`
	State       string `json:"state"`
	URL         string `json:"url"`
	HeadRefOid  string `json:"headRefOid"`
	MergeCommit *struct {
		Oid string `json:"oid"`
	} `json:"mergeCommit"`
	StatusCheckRollup []struct {
		Typename   string `json:"__typename"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		State      string `json:"state"`
	} `json:"statusCheckRollup"`
}

func parsePR(out string) (*prSnapshot, error) {
	var j ghPRJSON
	if err := json.Unmarshal([]byte(out), &j); err != nil {
		return nil, fmt.Errorf("resposta do gh ilegível: %w", err)
	}
	p := &prSnapshot{Number: j.Number, URL: j.URL, HeadSHA: j.HeadRefOid}
	if j.MergeCommit != nil {
		p.MergeSHA = j.MergeCommit.Oid
	}
	switch strings.ToUpper(j.State) {
	case "OPEN":
		p.State = "aberto"
	case "MERGED":
		p.State = "mergeado"
	default:
		p.State = "fechado"
	}
	for _, c := range j.StatusCheckRollup {
		p.Checks.Total++
		var concl, st string
		if c.Typename == "StatusContext" {
			st = strings.ToUpper(c.State)
			switch st {
			case "SUCCESS":
				concl = "SUCCESS"
			case "PENDING", "EXPECTED":
				st = "PENDING"
			default:
				concl = "FAILURE"
			}
		} else {
			st, concl = strings.ToUpper(c.Status), strings.ToUpper(c.Conclusion)
		}
		switch {
		case st != "COMPLETED" && st != "SUCCESS" && concl == "":
			p.Checks.Pending++
		case concl == "SUCCESS" || concl == "NEUTRAL" || concl == "SKIPPED":
		default:
			p.Checks.Failing++
		}
	}
	switch {
	case p.Checks.Total == 0:
		p.Checks.State = "nenhum"
	case p.Checks.Failing > 0:
		p.Checks.State = "falhando"
	case p.Checks.Pending > 0:
		p.Checks.State = "pendente"
	default:
		p.Checks.State = "ok"
	}
	return p, nil
}

func (s *Service) ghPause() time.Duration {
	s.ghMu.Lock()
	defer s.ghMu.Unlock()
	if d := s.ghBlocked.Sub(s.o.Now()); d > 0 {
		return d
	}
	return 0
}

// loadPR consulta o gh com timeout por chamada e retry com recuo curto só em falha temporária. 429 pausa
// o gh por RateLimitWait (nenhuma chamada nova nesse período). "Sem PR" não é erro.
func (s *Service) loadPR(ctx context.Context, dir, branch string) (*prSnapshot, error) {
	if d := s.ghPause(); d > 0 {
		return nil, &DegradedError{fmt.Sprintf("limite de requisições do GitHub atingido: nova consulta em %d s", int(d.Seconds())+1)}
	}
	if strings.HasPrefix(branch, "-") {
		// um nome assim viraria opção do gh; git nem aceita criar branch com "-" no início
		return nil, &DegradedError{"nome de branch inválido para consultar o PR"}
	}
	remotes, err := s.gitLocal(ctx, dir, "remote")
	if err != nil || strings.TrimSpace(remotes) == "" {
		return nil, nil // sem remoto não há PR
	}
	wait := s.o.Backoff
	var last error
	for attempt := 1; attempt <= s.o.Attempts; attempt++ {
		cctx, cancel := context.WithTimeout(ctx, s.o.PRTimeout)
		if err := checkSeguro([]string{"pr", "view"}); err != nil {
			cancel()
			return nil, err
		}
		out, err := s.o.Run.Run(cctx, dir, "gh", "pr", "view", "--json", "number,state,url,headRefOid,mergeCommit,statusCheckRollup", "--", branch)
		cancel()
		if err == nil {
			p, perr := parsePR(out)
			if perr != nil {
				return nil, &DegradedError{perr.Error()}
			}
			return p, nil
		}
		kind, msg := classifyGH(err)
		switch kind {
		case ghNoPR:
			return nil, nil
		case ghRate:
			s.ghMu.Lock()
			s.ghBlocked = s.o.Now().Add(s.o.RateLimitWait)
			s.ghMu.Unlock()
			return nil, &DegradedError{fmt.Sprintf("%s: nova consulta em %d s", msg, int(s.o.RateLimitWait.Seconds()))}
		case ghFinal:
			return nil, &DegradedError{msg}
		}
		last = &DegradedError{msg}
		if attempt < s.o.Attempts {
			s.o.Sleep(ctx, wait)
			wait *= 2
		}
	}
	return nil, last
}

// prFor devolve o PR da branch. fetch=false só olha o cache (lista não dispara gh). nil sem erro = sem PR.
func (s *Service) prFor(ctx context.Context, dir, branch string, fetch bool) (*prSnapshot, error) {
	key := "pr:" + dir + "|" + branch
	if !fetch {
		v, err, _ := s.pr.peek(key)
		return v, err
	}
	return s.pr.do(key, s.o.CacheTTL, s.o.CacheTTL, func() (*prSnapshot, error) {
		return s.loadPR(context.WithoutCancel(ctx), dir, branch)
	})
}

func degradedText(err error) string {
	var d *DegradedError
	if errors.As(err, &d) {
		return d.Msg
	}
	return firstLine(err.Error())
}

// PRInfo é o PR da branch de uma pasta, como o gh o devolveu (plano 91.2).
type PRInfo struct {
	Number int
	State  string // aberto | mergeado | fechado
	URL    string
}

// PRState consulta o PR da branch da pasta (mesmo cache curto, timeout por chamada, retry e pausa de 429 do Inspect). Diferente do
// Inspect, a falha do gh volta como erro: quem decide algo com o PR (encerrar uma sessão) não pode confundir "não deu para saber"
// com "sem PR". Sem PR (ou branch padrão/destacada) devolve nil sem erro.
func (s *Service) PRState(ctx context.Context, dir string) (*PRInfo, error) {
	ls, err := s.local.do("local:"+dir, s.o.CacheTTL, s.o.CacheTTL, func() (localState, error) { return s.readLocal(context.WithoutCancel(ctx), dir) })
	if err != nil {
		return nil, err
	}
	if ls.DefaultOrEmpty {
		return nil, nil
	}
	pr, err := s.prFor(ctx, dir, ls.Branch, true)
	if err != nil || pr == nil {
		return nil, err
	}
	return &PRInfo{Number: pr.Number, State: pr.State, URL: pr.URL}, nil
}

// Inspect monta o estado de git de uma pasta: branch, à frente/atrás, sujo, PR e (se wt != nil) o worktree.
// Com withPR=false só usa o PR que já está em cache (a lista não dispara gh). Pasta fora de git: ErrNotRepo.
// Falha do git/gh nunca vira erro: vira `degradado`, com o que se sabe.
func (s *Service) Inspect(ctx context.Context, dir string, wt *Worktree, withPR bool) (*api.GitState, error) {
	load := func() (localState, error) { return s.readLocal(context.WithoutCancel(ctx), dir) }
	// Lista (withPR=false) nunca espera o `git status` de um estado vencido: usa o último valor bom e relê ao fundo.
	leitura := s.local.do
	if !withPR {
		leitura = s.local.doStale
	}
	ls, err := leitura("local:"+dir, s.o.CacheTTL, s.o.CacheTTL, load)
	if errors.Is(err, ErrNotRepo) {
		return nil, ErrNotRepo
	}
	gs := &api.GitState{Branch: ls.Branch, Ahead: ls.Ahead, Behind: ls.Behind, Dirty: ls.Dirty}
	var notes []string
	if err != nil {
		notes = append(notes, "não consegui ler o git desta pasta: "+degradedText(err))
	}
	var pr *prSnapshot
	if err == nil && !ls.DefaultOrEmpty {
		var perr error
		pr, perr = s.prFor(ctx, dir, ls.Branch, withPR)
		if perr != nil {
			notes = append(notes, degradedText(perr))
		}
	}
	if pr != nil {
		gs.PR = &api.GitPR{Number: pr.Number, State: pr.State, URL: pr.URL, Checks: pr.Checks, HeadSHA: pr.HeadSHA, MergeSHA: pr.MergeSHA}
	}
	if wt != nil {
		gw := &api.GitWorktree{Path: wt.Path, Branch: wt.Branch, Blockers: []string{}}
		key := "chk:" + wt.Path
		if pr != nil {
			key += "|" + pr.State + "|" + pr.HeadSHA
		}
		c, cerr := s.checks.do(key, s.o.CacheTTL, s.o.CacheTTL, func() (removability, error) {
			return s.check(context.WithoutCancel(ctx), *wt, pr), nil
		})
		if cerr == nil {
			gw.Removable = c.OK && !c.Gone
			gw.Blockers = append(gw.Blockers, c.Reasons...)
		}
		gs.Worktree = gw
	}
	if len(notes) > 0 {
		t := strings.Join(notes, "; ")
		gs.Degradado = &t
	}
	return gs, nil
}
