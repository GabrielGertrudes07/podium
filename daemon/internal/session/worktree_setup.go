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
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/deploy"
)

// Plano 107: setup do worktree por repositório. `.podium/worktree.toml` na raiz do repo (versionado) declara
//
//	copiar   = [".env.testing", "vendor"]   # copia do repo para o worktree (só se ignorado pelo git)
//	ligar    = ["node_modules"]             # symlink no worktree apontando para o repo
//	preparar = "composer install"           # roda no worktree antes do agente (sh -c)
//
//	[run]                                   # plano 180: "Rodar" a prévia do app deste worktree (botão no cabeçalho da sessão)
//	comando  = "pnpm dev --port $PORT"      # sh -c no worktree; o daemon escolhe a porta livre e a passa na variável abaixo
//	porta    = 5173                         # opcional: porta fixa (ocupada = erro claro); sem ela, o daemon escolhe uma livre
//	variavel = "PORT"                       # opcional: nome da variável de ambiente da porta (padrão PORT)
//
//	[deploy]                                # plano 181: ação "Deploy" (pacote deploy); NÃO é lida pelo setup, só pelo deploy
//	comando = "scripts/deploy.sh"
//	alvo = "vps"
//	[verificacao]                           # plano 195: conferência de entrega ao concluir (concluida=true), sem LLM
//	conferir = true                         # opcional: false desliga a conferência neste repositório (padrão true)
//	rapido   = "scripts/teste-afetado.sh"   # opcional: comando rápido rodado no worktree (sem shell, com timeout); saída != 0 devolve a executora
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
	Run      *RunConfig         // plano 180: seção [run]; nil = o repositório não declarou prévia
	Verif    *VerificacaoConfig // plano 195: seção [verificacao]; nil = padrão (conferir ligada, sem comando rápido)
	// Deploy (plano 181): seção [deploy]. Erro nela vira DeployErr e NÃO derruba o setup do worktree (copiar/ligar/preparar
	// seguem valendo); o deploy é que fica indisponível, com o erro visível no cartão.
	Deploy    *deploy.Config
	DeployErr error
}

// RunConfig é a seção [run] do worktree.toml (plano 180).
type RunConfig struct {
	Comando  string // sh -c, no worktree
	Porta    int    // 0 = o daemon escolhe uma porta livre
	Variavel string // variável de ambiente que leva a porta ao comando (padrão PORT)
}

// VerificacaoConfig é a seção [verificacao] do worktree.toml (plano 195).
type VerificacaoConfig struct {
	Conferir bool   // false desliga a conferência de entrega do projeto
	Rapido   string // comando rápido (argv por espaços, sem shell); "" = não roda
}

// LerVerificacao devolve a seção [verificacao] do .podium/worktree.toml de dir. Sem arquivo, sem seção ou com o arquivo inválido
// vale o padrão (conferir ligada, sem comando rápido): um toml quebrado não pode travar a conclusão da executora.
func LerVerificacao(dir string) VerificacaoConfig {
	padrao := VerificacaoConfig{Conferir: true}
	raw, err := os.ReadFile(filepath.Join(dir, worktreeConfigPath))
	if err != nil {
		return padrao
	}
	cfg, err := parseWorktreeConfig(string(raw))
	if err != nil || cfg.Verif == nil {
		return padrao
	}
	return *cfg.Verif
}

var reVariavelEnv = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// LerRun devolve a seção [run] do .podium/worktree.toml de dir (nil, nil se não há arquivo ou seção).
func LerRun(dir string) (*RunConfig, error) {
	raw, err := os.ReadFile(filepath.Join(dir, worktreeConfigPath))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("não li %s: %w", worktreeConfigPath, err)
	}
	cfg, err := parseWorktreeConfig(string(raw))
	if err != nil {
		return nil, fmt.Errorf("%s inválido: %w", worktreeConfigPath, err)
	}
	return cfg.Run, nil
}

// parseStr lê um texto entre aspas duplas (com escapes) ou simples.
func parseStr(v string) (string, error) {
	s, err := strconv.Unquote(v)
	if err != nil {
		if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
			return v[1 : len(v)-1], nil
		}
		return "", errors.New("esperado texto entre aspas")
	}
	return s, nil
}

// parseWorktreeConfig lê o subconjunto de TOML usado: chaves string e listas de strings (podem quebrar linha).
func parseWorktreeConfig(src string) (worktreeSetup, error) {
	var c worktreeSetup
	lines := strings.Split(src, "\n")
	secao := ""
	var kvDeploy map[string]string
	var errDeploy error
	for i := 0; i < len(lines); i++ {
		ln := strings.TrimSpace(stripComment(lines[i]))
		if ln == "" {
			continue
		}
		if strings.HasPrefix(ln, "[") && strings.HasSuffix(ln, "]") && !strings.Contains(ln, "=") {
			switch strings.TrimSpace(ln[1 : len(ln)-1]) {
			case "run":
				secao = "run"
				c.Run = &RunConfig{}
			case "verificacao":
				secao = "verificacao"
				c.Verif = &VerificacaoConfig{Conferir: true}
			case "deploy":
				if kvDeploy != nil {
					return c, fmt.Errorf("linha %d: seção [deploy] repetida", i+1)
				}
				secao, kvDeploy = "deploy", map[string]string{}
			default:
				return c, fmt.Errorf("linha %d: seção desconhecida %s", i+1, ln)
			}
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
		switch secao {
		case "run":
			if err := c.Run.set(k, v); err != nil {
				return c, fmt.Errorf("[run] %s: %w", k, err)
			}
			continue
		case "verificacao":
			if err := c.Verif.set(k, v); err != nil {
				return c, fmt.Errorf("[verificacao] %s: %w", k, err)
			}
			continue
		case "deploy":
			sv, err := parseStr(v)
			if err != nil && errDeploy == nil {
				errDeploy = fmt.Errorf("[deploy] %s: %w", k, err)
			}
			kvDeploy[k] = sv
			continue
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
			s, err := parseStr(v)
			if err != nil {
				return c, errors.New("preparar: " + err.Error())
			}
			c.Preparar = s
		default:
			return c, fmt.Errorf("chave desconhecida %q", k)
		}
	}
	if c.Run != nil {
		if c.Run.Comando == "" {
			return c, errors.New("[run] comando: obrigatório")
		}
		if c.Run.Variavel == "" {
			c.Run.Variavel = "PORT"
		}
	}
	if kvDeploy != nil {
		if errDeploy != nil {
			c.DeployErr = errDeploy
		} else if d, err := deploy.FromKV(kvDeploy); err != nil {
			c.DeployErr = err
		} else {
			c.Deploy = &d
		}
	}
	return c, nil
}

func (v *VerificacaoConfig) set(k, val string) error {
	switch k {
	case "conferir":
		b, err := strconv.ParseBool(val)
		if err != nil {
			return errors.New("esperado true ou false")
		}
		v.Conferir = b
	case "rapido":
		s, err := strconv.Unquote(val)
		if err != nil {
			if len(val) >= 2 && val[0] == '\'' && val[len(val)-1] == '\'' {
				s = val[1 : len(val)-1]
			} else {
				return errors.New("esperado texto entre aspas")
			}
		}
		v.Rapido = strings.TrimSpace(s)
	default:
		return errors.New("chave desconhecida")
	}
	return nil
}

func (r *RunConfig) set(k, v string) error {
	switch k {
	case "comando", "variavel":
		s, err := strconv.Unquote(v)
		if err != nil {
			if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
				s = v[1 : len(v)-1]
			} else {
				return errors.New("esperado texto entre aspas")
			}
		}
		if k == "comando" {
			if strings.TrimSpace(s) == "" {
				return errors.New("vazio")
			}
			r.Comando = s
			return nil
		}
		if !reVariavelEnv.MatchString(s) {
			return fmt.Errorf("%q não é nome de variável de ambiente", s)
		}
		r.Variavel = s
	case "porta":
		n, err := strconv.Atoi(v)
		if err != nil || n < 1024 || n > 65535 {
			return errors.New("esperado número entre 1024 e 65535")
		}
		r.Porta = n
	default:
		return errors.New("chave desconhecida")
	}
	return nil
}

// LerDeploy lê o [deploy] do worktree.toml na raiz do repositório. deploy.ErrSemDeploy se não há arquivo ou seção;
// [deploy] inválido volta como erro (o deploy só roda com ele válido).
func LerDeploy(repo string) (deploy.Config, error) {
	raw, err := os.ReadFile(filepath.Join(repo, worktreeConfigPath))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return deploy.Config{}, deploy.ErrSemDeploy
		}
		return deploy.Config{}, fmt.Errorf("não li %s: %w", worktreeConfigPath, err)
	}
	return lerDeployTexto(string(raw))
}

// lerDeployTexto extrai o [deploy] do texto de um worktree.toml (o do disco ou o de um commit).
func lerDeployTexto(raw string) (deploy.Config, error) {
	c, err := parseWorktreeConfig(raw)
	switch {
	case err != nil:
		return deploy.Config{}, fmt.Errorf("%s inválido: %w", worktreeConfigPath, err)
	case c.DeployErr != nil:
		return deploy.Config{}, c.DeployErr
	case c.Deploy == nil:
		return deploy.Config{}, deploy.ErrSemDeploy
	}
	return *c.Deploy, nil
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
