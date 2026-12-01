package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Plano 107: setup do worktree por repositório. `.podium/worktree.toml` na raiz do repo (versionado) declara
//
//	copiar   = [".env.testing", "vendor"]   # copia do repo para o worktree (só se ignorado pelo git)
//	ligar    = ["node_modules"]             # symlink no worktree apontando para o repo
//	preparar = "composer install"           # roda no worktree antes do agente (sh -c)
//
// Sem o arquivo, nada muda. Caminhos só relativos, dentro da raiz; absoluto, '..' e symlink de origem são recusados.

const (
	worktreeConfigPath = ".podium/worktree.toml"
	setupOutputMax     = 2000
)

// setupTimeout é var para o teste encurtar.
var setupTimeout = 5 * time.Minute

type worktreeSetup struct {
	Copiar   []string
	Ligar    []string
	Preparar string
}

// parseWorktreeConfig lê o subconjunto de TOML usado: chaves string e listas de strings (podem quebrar linha).
func parseWorktreeConfig(src string) (worktreeSetup, error) {
	var c worktreeSetup
	lines := strings.Split(src, "\n")
	for i := 0; i < len(lines); i++ {
		ln := strings.TrimSpace(stripComment(lines[i]))
		if ln == "" {
			continue
		}
		k, v, ok := strings.Cut(ln, "=")
		if !ok {
			return c, fmt.Errorf("linha %d: esperado chave = valor", i+1)
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		for strings.HasPrefix(v, "[") && !strings.HasSuffix(v, "]") && i+1 < len(lines) {
			i++
			v += " " + strings.TrimSpace(stripComment(lines[i]))
		}
		switch k {
		case "copiar", "ligar":
			l, err := parseStrList(v)
			if err != nil {
				return c, fmt.Errorf("%s: %w", k, err)
			}
			if k == "copiar" {
				c.Copiar = l
			} else {
				c.Ligar = l
			}
		case "preparar":
			s, err := strconv.Unquote(v)
			if err != nil {
				if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
					s = v[1 : len(v)-1]
				} else {
					return c, errors.New("preparar: esperado texto entre aspas")
				}
			}
			c.Preparar = s
		default:
			return c, fmt.Errorf("chave desconhecida %q", k)
		}
	}
	return c, nil
}

func stripComment(s string) string {
	in := byte(0)
	for i := 0; i < len(s); i++ {
		switch {
		case in != 0:
			if s[i] == '\\' && in == '"' {
				i++
			} else if s[i] == in {
				in = 0
			}
		case s[i] == '"' || s[i] == '\'':
			in = s[i]
		case s[i] == '#':
			return s[:i]
		}
	}
	return s
}

func parseStrList(v string) ([]string, error) {
	if !strings.HasPrefix(v, "[") || !strings.HasSuffix(v, "]") {
		return nil, errors.New("esperado lista [\"a\", \"b\"]")
	}
	v = strings.TrimSpace(v[1 : len(v)-1])
	var out []string
	for v != "" {
		if v[0] != '"' && v[0] != '\'' {
			return nil, errors.New("itens devem estar entre aspas")
		}
		q := v[0]
		end := -1
		for j := 1; j < len(v); j++ {
			if v[j] == '\\' && q == '"' {
				j++
			} else if v[j] == q {
				end = j
				break
			}
		}
		if end < 0 {
			return nil, errors.New("aspas não fechadas")
		}
		s := v[1:end]
		if q == '"' {
			u, err := strconv.Unquote(v[:end+1])
			if err != nil {
				return nil, err
			}
			s = u
		}
		out = append(out, s)
		v = strings.TrimLeft(strings.TrimSpace(v[end+1:]), ",")
		v = strings.TrimSpace(v)
	}
	return out, nil
}

// safeRel normaliza e recusa absoluto, '..' e vazio.
func safeRel(p string) (string, error) {
	if p == "" || filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") {
		return "", fmt.Errorf("caminho %q recusado: só relativo à raiz do repositório", p)
	}
	c := filepath.Clean(p)
	if c == "." || c == ".." || strings.HasPrefix(c, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("caminho %q recusado: sai da raiz do repositório", p)
	}
	return c, nil
}

// lstatSemSymlink recusa origem que seja symlink ou que passe por symlink dentro da raiz.
func lstatSemSymlink(root, rel string) (fs.FileInfo, error) {
	cur := root
	var st fs.FileInfo
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		var err error
		st, err = os.Lstat(cur)
		if err != nil {
			return nil, err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%q é symlink: recusado", rel)
		}
	}
	return st, nil
}

func gitIgnored(ctx context.Context, repo, rel string) bool {
	return exec.CommandContext(ctx, "git", "-C", repo, "check-ignore", "-q", "--", rel).Run() == nil
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		t := filepath.Join(dst, rel)
		switch {
		case d.Type()&os.ModeSymlink != 0:
			return nil // symlinks dentro da árvore não são seguidos nem copiados
		case d.IsDir():
			return os.MkdirAll(t, 0o755)
		case d.Type().IsRegular():
			in, err := os.Open(p)
			if err != nil {
				return err
			}
			defer in.Close()
			info, _ := d.Info()
			out, err := os.OpenFile(t, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, in); err != nil {
				out.Close()
				return err
			}
			return out.Close()
		}
		return nil
	})
}

// setupWorktree aplica o worktree.toml do repo ao worktree. Devolve "" se não há config ou tudo ok sem saída;
// senão uma mensagem (aviso de falha ou saída cortada) para o evento da sessão. Nunca impede a sessão de abrir.
func setupWorktree(ctx context.Context, repo, wt string) (msg string, failed bool) {
	raw, err := os.ReadFile(filepath.Join(repo, worktreeConfigPath))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", false
		}
		return "setup do worktree: não li " + worktreeConfigPath + ": " + err.Error(), true
	}
	cfg, err := parseWorktreeConfig(string(raw))
	if err != nil {
		return "setup do worktree: " + worktreeConfigPath + " inválido: " + err.Error(), true
	}
	var avisos []string
	for _, p := range cfg.Copiar {
		rel, err := safeRel(p)
		if err == nil {
			if _, err = lstatSemSymlink(repo, rel); err == nil && !gitIgnored(ctx, repo, rel) {
				err = fmt.Errorf("%q não é ignorado pelo git: só copio o que está no .gitignore", rel)
			}
		}
		if err == nil {
			st, _ := os.Lstat(filepath.Join(repo, rel))
			dst := filepath.Join(wt, rel)
			if err = os.MkdirAll(filepath.Dir(dst), 0o755); err == nil {
				if st.IsDir() {
					err = copyTree(filepath.Join(repo, rel), dst)
				} else {
					err = copyTree2(filepath.Join(repo, rel), dst)
				}
			}
		}
		if err != nil {
			avisos = append(avisos, "copiar: "+err.Error())
		}
	}
	for _, p := range cfg.Ligar {
		rel, err := safeRel(p)
		if err == nil {
			if _, err = lstatSemSymlink(repo, rel); err == nil {
				dst := filepath.Join(wt, rel)
				if err = os.MkdirAll(filepath.Dir(dst), 0o755); err == nil {
					if _, e := os.Lstat(dst); e == nil {
						err = fmt.Errorf("%q já existe no worktree", rel)
					} else {
						err = os.Symlink(filepath.Join(repo, rel), dst)
					}
				}
			}
		}
		if err != nil {
			avisos = append(avisos, "ligar: "+err.Error())
		}
	}
	if cfg.Preparar != "" {
		cctx, cancel := context.WithTimeout(ctx, setupTimeout)
		defer cancel()
		cmd := exec.CommandContext(cctx, "sh", "-c", cfg.Preparar)
		cmd.Dir = wt
		var buf bytes.Buffer
		cmd.Stdout, cmd.Stderr = &buf, &buf
		cmd.WaitDelay = 2 * time.Second
		err := cmd.Run()
		out := strings.TrimSpace(buf.String())
		if len(out) > setupOutputMax {
			out = "…" + out[len(out)-setupOutputMax:]
		}
		switch {
		case cctx.Err() != nil && errors.Is(cctx.Err(), context.DeadlineExceeded):
			avisos = append(avisos, fmt.Sprintf("preparar: estourou %s e foi interrompido", setupTimeout))
		case err != nil:
			avisos = append(avisos, "preparar: falhou: "+err.Error())
		}
		if out != "" {
			avisos = append(avisos, "saída: "+out)
		}
	}
	if len(avisos) == 0 {
		return "", false
	}
	failed = false
	for _, a := range avisos {
		if !strings.HasPrefix(a, "saída: ") {
			failed = true
		}
	}
	return "setup do worktree: " + strings.Join(avisos, "; "), failed
}

func copyTree2(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, st.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func setupEventData(msg string) string {
	b, _ := json.Marshal(map[string]string{"mensagem": msg})
	return string(b)
}
