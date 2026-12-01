// Package fscomplete sugere subpastas para o campo "Pasta do projeto" (plano 12, item B): só lê,
// só devolve diretórios e nunca sai do home do usuário (nem por "..", nem por caminho absoluto, nem por symlink).
package fscomplete

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var (
	// ErrCaminhoInvalido: caminho vazio, relativo (que não começa por "~" ou "/") ou com byte nulo.
	ErrCaminhoInvalido = errors.New("caminho inválido: use um caminho absoluto ou começando por ~")
	// ErrForaDoHome: o caminho (já normalizado e com symlinks resolvidos) não está dentro do home.
	ErrForaDoHome = errors.New("só é possível navegar dentro da pasta pessoal do usuário")
)

const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// Item é uma subpasta sugerida.
type Item struct {
	Name string `json:"name"`
	Path string `json:"path"` // absoluto
}

// Result é a resposta de GET /v1/fs/complete.
type Result struct {
	// Dir é o diretório listado (absoluto); Prefix é o trecho digitado que filtrou os nomes.
	Dir    string `json:"dir"`
	Prefix string `json:"prefix"`
	Items  []Item `json:"items"`
	// Truncated: havia mais pastas que o limite.
	Truncated bool `json:"truncated"`
	// Valid: o caminho digitado, inteiro, é uma pasta existente dentro do home; Resolved é o caminho absoluto dela.
	Valid    bool   `json:"valid"`
	Resolved string `json:"resolved"`
}

// Completer lê o disco a partir de Home (o diretório pessoal; em teste, uma pasta temporária).
type Completer struct {
	Home string
}

// NewCompleter usa o home do usuário atual.
func NewCompleter() (*Completer, error) {
	h, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &Completer{Home: h}, nil
}

// dentro diz se p (já resolvido) é home ou está abaixo dele.
func dentro(home, p string) bool {
	return p == home || strings.HasPrefix(p, home+string(filepath.Separator))
}

// Complete lista as subpastas que combinam com path. Regras:
//   - path começa por "~" (home) ou "/" (absoluto) e é normalizado (barras duplas, ".", "..");
//   - termina em "/" (ou é só "~"): lista o conteúdo dela; senão lista a pasta-mãe filtrando pelo último trecho;
//   - ocultas (nome com ".") só entram com hidden (o cliente liga quando o trecho digitado começa por ".");
//   - fora do home, por qualquer caminho, é ErrForaDoHome; pasta inexistente ou ilegível devolve lista vazia.
func (c *Completer) Complete(path string, hidden bool, limit int) (Result, error) {
	if path == "" || strings.ContainsRune(path, 0) {
		return Result{}, ErrCaminhoInvalido
	}
	home, err := filepath.EvalSymlinks(c.Home)
	if err != nil {
		return Result{}, err
	}
	var abs string
	switch {
	case path == "~":
		abs = home + "/"
	case strings.HasPrefix(path, "~/"):
		abs = home + path[1:] // mantém o último trecho cru (um "." final é prefixo de oculta, não "esta pasta")
	case strings.HasPrefix(path, "/"):
		abs = path
	default:
		return Result{}, ErrCaminhoInvalido
	}
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}

	if strings.HasSuffix(abs, "/..") {
		abs += "/" // ".." final é navegação, não prefixo
	}
	dir, prefix := filepath.Clean(abs), ""
	if !strings.HasSuffix(abs, "/") {
		i := strings.LastIndex(abs, "/")
		dir, prefix = filepath.Clean(abs[:i+1]), abs[i+1:]
	}
	// Confere o limite por texto antes de tocar no disco (".." já foi resolvido pelo Clean)…
	if !dentro(home, dir) && !dentro(home, filepath.Clean(abs)) {
		return Result{}, ErrForaDoHome
	}
	// …e de novo depois de resolver os symlinks do diretório listado.
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return Result{Dir: dir, Prefix: prefix, Items: []Item{}}, nil // não existe: nada a sugerir
	}
	if !dentro(home, real) {
		return Result{}, ErrForaDoHome
	}
	res := Result{Dir: real, Prefix: prefix, Items: []Item{}}

	// Valid/Resolved: o caminho inteiro é uma pasta dentro do home.
	if full, err := filepath.EvalSymlinks(filepath.Clean(abs)); err == nil && prefix != "." && dentro(home, full) {
		if st, err := os.Stat(full); err == nil && st.IsDir() {
			res.Valid, res.Resolved = true, filepath.Clean(abs)
			if !dentro(home, res.Resolved) {
				res.Valid, res.Resolved = false, ""
			}
		}
	}

	ents, err := os.ReadDir(real)
	if err != nil {
		return res, nil // sem permissão: lista vazia
	}
	low := strings.ToLower(prefix)
	var nomes []string
	for _, e := range ents {
		n := e.Name()
		if !hidden && strings.HasPrefix(n, ".") {
			continue
		}
		if low != "" && !strings.HasPrefix(strings.ToLower(n), low) {
			continue
		}
		p := filepath.Join(real, n)
		// e.IsDir() é falso para symlink: confere o alvo (precisa ser pasta e ficar dentro do home).
		tgt, err := filepath.EvalSymlinks(p)
		if err != nil || !dentro(home, tgt) {
			continue
		}
		if st, err := os.Stat(tgt); err != nil || !st.IsDir() {
			continue
		}
		nomes = append(nomes, n)
	}
	sort.Slice(nomes, func(i, j int) bool {
		a, b := strings.ToLower(nomes[i]), strings.ToLower(nomes[j])
		if a != b {
			return a < b
		}
		return nomes[i] < nomes[j]
	})
	if len(nomes) > limit {
		nomes, res.Truncated = nomes[:limit], true
	}
	for _, n := range nomes {
		res.Items = append(res.Items, Item{Name: n, Path: filepath.Join(real, n)})
	}
	return res, nil
}
