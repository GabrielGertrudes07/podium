// Package mapa (plano 91.8) cruza os arquivos que um plano vai tocar com as worktrees vivas e os PRs abertos da MESMA
// pasta (repositório), de todas as orquestradoras, e devolve o aviso de sobreposição. Nunca bloqueia: sem gh ou com
// uma worktree ilegível o aviso sai parcial, com o motivo.
package mapa

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Runner roda git/gh numa pasta (a borda dos testes; o real é git.ExecRunner).
type Runner interface {
	Run(ctx context.Context, dir, name string, args ...string) (string, error)
}

// Viva é uma sessão viva que edita uma pasta (worktree própria ou a pasta compartilhada).
type Viva struct {
	SessionID    string
	Title        string
	Orchestrator string // orquestradora dona ("" = desconhecida)
	Path         string // pasta onde a sessão edita
}

// Entrada pede o mapa de um plano.
type Entrada struct {
	Pasta        string   // pasta do repositório (ou worktree dele) onde o plano vai rodar
	Arquivos     []string // lista explícita (opcional); "pasta/" vale como prefixo
	Texto        string   // texto do plano: dele saem os caminhos que existem no repositório
	Orchestrator string   // quem pergunta (a sugestão diferencia "mesma orquestradora" de "outra")
}

// Mapa guarda o cache curto das leituras de git/gh.
type Mapa struct {
	run Runner
	ttl time.Duration
	now func() time.Time

	mu    sync.Mutex
	cache map[string]cacheEntry
}

type cacheEntry struct {
	at  time.Time
	out string
	err error
}

// New cria o Mapa; ttl <= 0 usa 20 s.
func New(run Runner, ttl time.Duration) *Mapa {
	if ttl <= 0 {
		ttl = 20 * time.Second
	}
	return &Mapa{run: run, ttl: ttl, now: time.Now, cache: map[string]cacheEntry{}}
}

func (m *Mapa) exec(ctx context.Context, dir, name string, args ...string) (string, error) {
	key := dir + "\x00" + name + "\x00" + strings.Join(args, "\x00")
	m.mu.Lock()
	if e, ok := m.cache[key]; ok && m.now().Sub(e.at) < m.ttl {
		m.mu.Unlock()
		return e.out, e.err
	}
	m.mu.Unlock()
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := m.run.Run(cctx, dir, name, args...)
	m.mu.Lock()
	m.cache[key] = cacheEntry{at: m.now(), out: out, err: err}
	if len(m.cache) > 512 {
		m.cache = map[string]cacheEntry{key: m.cache[key]}
	}
	m.mu.Unlock()
	return out, err
}

func (m *Mapa) one(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := m.exec(ctx, dir, "git", args...)
	return strings.TrimSpace(out), err
}

// repoKey identifica o repositório (o mesmo para a pasta principal e todas as suas worktrees).
func (m *Mapa) repoKey(ctx context.Context, dir string) (string, error) {
	c, err := m.one(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	return filepath.Clean(c), nil
}

var reCaminho = regexp.MustCompile("[A-Za-z0-9_.][A-Za-z0-9_./@+-]*[A-Za-z0-9_/]")

// Extrair devolve os caminhos do texto que existem dentro do repositório (raiz top).
func Extrair(top, texto string) []string {
	seen := map[string]bool{}
	var out []string
	for _, tok := range reCaminho.FindAllString(texto, -1) {
		if !strings.Contains(tok, "/") && !strings.Contains(filepath.Base(tok), ".") {
			continue // palavra solta, não caminho
		}
		rel, ok := limpar(top, tok)
		if !ok || seen[rel] {
			continue
		}
		fi, err := os.Stat(filepath.Join(top, rel))
		if err != nil {
			continue
		}
		if fi.IsDir() {
			rel += "/"
			if seen[rel] {
				continue
			}
		}
		seen[rel] = true
		out = append(out, rel)
	}
	sort.Strings(out)
	return out
}

// limpar devolve o caminho relativo à raiz; false se sai do repositório.
func limpar(top, p string) (string, bool) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", false
	}
	dir := strings.HasSuffix(p, "/")
	if filepath.IsAbs(p) {
		r, err := filepath.Rel(top, p)
		if err != nil {
			return "", false
		}
		p = r
	}
	p = filepath.Clean(p)
	if p == "." || p == ".." || strings.HasPrefix(p, "../") || strings.HasPrefix(p, ".git/") || p == ".git" {
		return "", false
	}
	if dir {
		p += "/"
	}
	return p, true
}

func casa(entrada, arq string) bool {
	if strings.HasSuffix(entrada, "/") {
		return strings.HasPrefix(arq, entrada)
	}
	return entrada == arq || strings.HasPrefix(arq, entrada+"/")
}

func linhas(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

type tocador struct {
	api.OverlapToucher
	files []string
}

// Sobreposicoes monta o mapa. Nunca devolve erro: o que não deu para ler vira Partial+Reason.
func (m *Mapa) Sobreposicoes(ctx context.Context, e Entrada, vivas []Viva) api.Overlaps {
	res := api.Overlaps{Files: []string{}, Items: []api.Overlap{}}
	var motivos []string
	parcial := func(s string) { motivos = append(motivos, s) }
	finish := func() api.Overlaps {
		if len(motivos) > 0 {
			res.Partial, res.Reason = true, strings.Join(motivos, "; ")
		}
		return res
	}

	key, err := m.repoKey(ctx, e.Pasta)
	if err != nil {
		parcial("a pasta não é um repositório git: " + err.Error())
		return finish()
	}
	top, err := m.one(ctx, e.Pasta, "rev-parse", "--show-toplevel")
	if err != nil {
		parcial("não achei a raiz do repositório: " + err.Error())
		return finish()
	}

	seen := map[string]bool{}
	add := func(rel string) {
		if !seen[rel] {
			seen[rel] = true
			res.Files = append(res.Files, rel)
		}
	}
	for _, a := range e.Arquivos {
		if rel, ok := limpar(top, a); ok {
			add(rel) // lista explícita pode citar arquivo novo (ainda não existe)
		}
	}
	for _, rel := range Extrair(top, e.Texto) {
		add(rel)
	}
	sort.Strings(res.Files)
	if len(res.Files) == 0 {
		return finish()
	}

	var tocam []tocador
	byBranch := map[string]int{}
	feito := map[string]bool{}
	for _, v := range vivas {
		if v.Path == "" {
			continue
		}
		k, err := m.repoKey(ctx, v.Path)
		if err != nil || k != key {
			continue // outra pasta (ou pasta sumida) não conta
		}
		branch, _ := m.one(ctx, v.Path, "branch", "--show-current")
		t := tocador{OverlapToucher: api.OverlapToucher{Kind: "worktree", SessionID: v.SessionID, Title: v.Title, Orchestrator: v.Orchestrator, Branch: branch}}
		var nomes []string
		for _, args := range [][]string{{"diff", "--name-only", "origin/main...HEAD"}, {"diff", "--name-only", "HEAD"}} {
			out, err := m.one(ctx, v.Path, args...)
			if err != nil && args[2] == "origin/main...HEAD" {
				out, err = m.one(ctx, v.Path, "diff", "--name-only", "main...HEAD")
			}
			if err != nil {
				parcial(fmt.Sprintf("não li o diff de %s: %v", filepath.Base(v.Path), err))
				continue
			}
			nomes = append(nomes, linhas(out)...)
		}
		t.files = nomes
		tocam = append(tocam, t)
		if branch != "" && !feito[branch] {
			byBranch[branch] = len(tocam) - 1
			feito[branch] = true
		}
	}

	// PRs abertos (gh): falha = parcial com o motivo.
	out, err := m.exec(ctx, e.Pasta, "gh", "pr", "list", "--state", "open", "--limit", "100", "--json", "number,headRefName,files")
	if err != nil {
		parcial("gh indisponível, PRs abertos não conferidos: " + primeira(err.Error()))
	} else {
		var prs []struct {
			Number      int    `json:"number"`
			HeadRefName string `json:"headRefName"`
			Files       []struct {
				Path string `json:"path"`
			} `json:"files"`
		}
		if err := json.Unmarshal([]byte(out), &prs); err != nil {
			parcial("resposta do gh ilegível")
		}
		for _, p := range prs {
			var nomes []string
			for _, f := range p.Files {
				nomes = append(nomes, f.Path)
			}
			if i, ok := byBranch[p.HeadRefName]; ok { // o PR da própria worktree viva: mesmo tocador
				tocam[i].PR = p.Number
				tocam[i].files = append(tocam[i].files, nomes...)
				continue
			}
			tocam = append(tocam, tocador{OverlapToucher: api.OverlapToucher{Kind: "pr", Branch: p.HeadRefName, PR: p.Number}, files: nomes})
		}
	}

	for _, f := range res.Files {
		var quem []api.OverlapToucher
		for _, t := range tocam {
			for _, n := range t.files {
				if casa(f, n) {
					quem = append(quem, t.OverlapToucher)
					break
				}
			}
		}
		if len(quem) > 0 {
			res.Items = append(res.Items, api.Overlap{File: f, Touchers: quem, Suggestion: sugestao(quem, e.Orchestrator)})
		}
	}
	return finish()
}

func primeira(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

func sugestao(quem []api.OverlapToucher, eu string) string {
	var partes []string
	for _, t := range quem {
		switch {
		case t.PR > 0 && t.Kind == "pr":
			partes = append(partes, fmt.Sprintf("esperar o PR #%d (%s) ou empilhar sobre a branch %s", t.PR, t.Branch, t.Branch))
		case t.Orchestrator != "" && eu != "" && t.Orchestrator != eu:
			partes = append(partes, fmt.Sprintf("combinar pelo COORDENACAO com a orquestradora de %q", nomeDe(t)))
		default:
			partes = append(partes, fmt.Sprintf("empilhar sobre %s ou esperar %q terminar", nomeRamo(t), nomeDe(t)))
		}
	}
	return strings.Join(partes, "; ") + " (aviso, não bloqueia)"
}

func nomeDe(t api.OverlapToucher) string {
	if t.Title != "" {
		return t.Title
	}
	return t.SessionID
}

func nomeRamo(t api.OverlapToucher) string {
	if t.Branch != "" {
		return "a branch " + t.Branch
	}
	return "o trabalho dela"
}
