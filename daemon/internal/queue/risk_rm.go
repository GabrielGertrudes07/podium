package queue

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 100 (fluxo-102): rm cujos alvos, todos resolvidos, ficam dentro de raízes seguras vira risco médio.
// Raízes seguras: /tmp, /private/tmp e a worktree criada para a sessão. Na pasta principal do projeto o rm
// continua alto, mesmo em caminho ignorado pelo git (vendor, node_modules, build...). Postura: qualquer
// dúvida (variável, ~, substituição, aspas, symlink para fora, arquivo rastreado, .env*, .git, a própria raiz)
// mantém o risco alto. Nada aqui executa o comando; só lê o sistema de arquivos e consulta o git.

const descRmSeguro = "Apaga arquivos dentro de /tmp ou da worktree desta sessão (rm). Não há lixeira."

var rmRe = rx(startCmd + `rm(?:\s|$)`)

// ClassifyBashEm é o ClassifyBash que também enxerga o diretório da sessão: com ele, um rm cujos alvos estão
// todos em raiz segura cai para médio. Sem cwd, ou em qualquer dúvida, o resultado é o do ClassifyBash.
func ClassifyBashEm(cmd, cwd string) (risk string, effects []string) {
	risk, effects = classifyShell(cmd, cwd, 0)
	if risk != api.RiscoAlto || !rmRe.MatchString(cmd) {
		return risk, effects
	}
	// Só rebaixa se o ÚNICO motivo do alto for o rm: sem o rm, o comando não pode ser alto.
	semRm := rmRe.ReplaceAllString(cmd, " true ")
	if r, _ := classifyShell(semRm, cwd, 0); r == api.RiscoAlto {
		return risk, effects
	}
	if comandoSuspeito(cmd) || !rmTodosSeguros(cmd, cwd) {
		return risk, effects
	}
	return api.RiscoMedio, []string{descRmSeguro}
}

// Palavras que mudam o diretório, criam links ou desviam o fluxo de um jeito que a análise por segmentos não acompanha
// (achados da revisão): com qualquer uma delas, o rm continua alto.
var tokensVetados = map[string]bool{
	"ln": true, "mv": true, "pushd": true, "popd": true, "CDPATH": true, "if": true, "then": true, "else": true, "elif": true,
	"fi": true, "do": true, "done": true, "while": true, "until": true, "for": true, "case": true, "esac": true, "function": true,
	"eval": true, "exec": true, "source": true, ".": true, "alias": true, "export": true, "unset": true, "builtin": true,
	"command": true, "env": true, "xargs": true, "sudo": true, "find": true, "sh": true, "bash": true, "zsh": true,
}

func comandoSuspeito(cmd string) bool {
	if strings.ContainsAny(cmd, "'\"\\{}") || strings.Contains(cmd, "CDPATH") {
		return true
	}
	toks := strings.FieldsFunc(cmd, func(r rune) bool { return strings.ContainsRune(" \t\n;&|()", r) })
	for _, t := range toks {
		if tokensVetados[t] {
			return true
		}
		if t != "rm" && (filepath.Base(strings.TrimLeft(t, "\\")) == "rm" || strings.HasSuffix(t, "/rm")) {
			return true // /bin/rm, \rm: formas que a análise não segue
		}
	}
	return false
}

type segmento struct {
	texto, antes, depois string
}

// divide em segmentos por && || ; | e quebra de linha, guardando os separadores.
func dividirSegmentos(cmd string) []segmento {
	var out []segmento
	ini, antes := 0, ""
	push := func(fim int, sep string) {
		out = append(out, segmento{texto: cmd[ini:fim], antes: antes, depois: sep})
		antes = sep
	}
	for i := 0; i < len(cmd); {
		switch {
		case strings.HasPrefix(cmd[i:], "&&"), strings.HasPrefix(cmd[i:], "||"):
			push(i, cmd[i:i+2])
			i += 2
			ini = i
		case cmd[i] == ';', cmd[i] == '|', cmd[i] == '\n':
			push(i, cmd[i:i+1])
			i++
			ini = i
		default:
			i++
		}
	}
	push(len(cmd), "")
	return out
}

var metaProibido = regexp.MustCompile("[$`~(){}<>&'\"\\\\!#]")
var flagsRm = regexp.MustCompile(`^-[rRfvdiI]+$`)

// rmTodosSeguros vale quando todo "rm" do comando é o primeiro termo de um segmento, tem só opções simples e
// alvos literais que, resolvidos, ficam todos em raiz segura.
func rmTodosSeguros(cmd, cwd string) bool {
	if cwd == "" || !filepath.IsAbs(cwd) {
		return false
	}
	roots := raizesSeguras(cwd)
	n := len(rmRe.FindAllStringIndex(cmd, -1))
	cur := []string{filepath.Clean(cwd)} // diretórios possíveis na cadeia de && atual
	todos := append([]string{}, cur...)  // todo diretório em que algum trecho pode rodar
	seguros := 0
	for i, sg := range dividirSegmentos(cmd) {
		if i > 0 && sg.antes != "&&" {
			cur = append([]string{}, todos...) // cadeia quebrada (; || | quebra de linha): cd anterior pode ter falhado
		}
		f := strings.Fields(sg.texto)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "cd":
			novos := aplicarCd(cur, f[1:])
			todos = append(todos, novos...)
			if sg.depois == "&&" {
				cur = novos
			} else {
				cur = append(append([]string{}, cur...), novos...)
			}
		case "rm":
			if !rmSegmentoSeguro(f[1:], cur, roots) {
				return false
			}
			seguros++
		}
	}
	return n > 0 && n == seguros
}

// aplicarCd devolve os diretórios possíveis depois de um cd de destino literal ("" = desconhecido).
func aplicarCd(atuais, args []string) []string {
	if len(args) != 1 || strings.ContainsAny(args[0], "*?[") || metaProibido.MatchString(args[0]) || strings.HasPrefix(args[0], "-") ||
		temPontoPonto(args[0]) {
		return []string{""}
	}
	var novos []string
	for _, c := range atuais {
		d := args[0]
		if !filepath.IsAbs(d) {
			if c == "" {
				novos = append(novos, "")
				continue
			}
			d = filepath.Join(c, d)
		}
		novos = append(novos, filepath.Clean(d))
	}
	return novos
}

// ".." é resolvido pelo sistema depois dos symlinks, não pelo texto: não dá para prever, então é recusado.
func temPontoPonto(p string) bool {
	for _, c := range strings.Split(p, "/") {
		if c == ".." {
			return true
		}
	}
	return false
}

func rmSegmentoSeguro(args, cwds, roots []string) bool {
	var alvos []string
	fimOpcoes := false
	for _, a := range args {
		switch {
		case !fimOpcoes && a == "--":
			fimOpcoes = true
		case !fimOpcoes && strings.HasPrefix(a, "-"):
			if !flagsRm.MatchString(a) {
				return false
			}
		default:
			alvos = append(alvos, a)
		}
	}
	if len(alvos) == 0 {
		return false
	}
	for _, a := range alvos {
		if metaProibido.MatchString(a) || a == "" || strings.Contains(a, "[") || temPontoPonto(a) {
			return false
		}
		for _, c := range cwds {
			if !alvoSeguro(a, c, roots) {
				return false
			}
		}
	}
	return true
}

// raizesSeguras: /tmp, /private/tmp (e o que eles resolvem) e a raiz da worktree vinculada do cwd.
func raizesSeguras(cwd string) []string {
	roots := []string{"/tmp", "/private/tmp"}
	for _, r := range append([]string{}, roots...) {
		if e, err := filepath.EvalSymlinks(r); err == nil {
			roots = append(roots, e)
		}
	}
	if w := raizWorktree(cwd); w != "" {
		roots = append(roots, w)
	}
	return roots
}

func git(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// Config do repositório é do agente (ele pode gravar .git/config): sem fsmonitor, hooks nem config do sistema.
	base := []string{"-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "core.ignorecase=true", "-C", dir}
	c := exec.CommandContext(ctx, "git", append(base, args...)...)
	c.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0")
	out, err := c.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// raizWorktree devolve a raiz da worktree vinculada (criada com git worktree add) que contém cwd; "" na pasta principal.
func raizWorktree(cwd string) string {
	out, err := git(cwd, "rev-parse", "--show-toplevel", "--git-dir", "--git-common-dir")
	if err != nil {
		return ""
	}
	l := strings.Split(out, "\n")
	if len(l) != 3 {
		return ""
	}
	abs := func(p string) string {
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		if e, err := filepath.EvalSymlinks(p); err == nil {
			p = e
		}
		return filepath.Clean(p)
	}
	if abs(l[1]) == abs(l[2]) {
		return "" // checkout principal
	}
	return abs(l[0])
}

// proibidoNome: componente .git ou .env* (sem diferenciar maiúsculas: o APFS não diferencia).
func proibidoNome(p string) bool {
	for _, comp := range strings.Split(p, "/") {
		c := strings.ToLower(comp)
		if c == ".git" || strings.HasPrefix(c, ".env") {
			return true
		}
	}
	return false
}

func dentro(root, p string) bool {
	return p != root && strings.HasPrefix(p, strings.TrimRight(root, "/")+"/")
}

// resolver devolve o caminho com symlinks resolvidos no pai (e no alvo, se existir).
func resolver(p string) (string, bool) {
	if e, err := filepath.EvalSymlinks(p); err == nil {
		return e, true
	}
	// alvo inexistente: resolve o ancestral existente mais profundo
	resto := ""
	for d := p; d != "/" && d != "."; d = filepath.Dir(d) {
		if e, err := filepath.EvalSymlinks(d); err == nil {
			return filepath.Join(e, resto), true
		}
		resto = filepath.Join(filepath.Base(d), resto)
	}
	return "", false
}

func alvoSeguro(arg, cwd string, roots []string) bool {
	if cwd == "" && !filepath.IsAbs(arg) {
		return false
	}
	p := arg
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	p = filepath.Clean(p)
	if strings.ContainsAny(arg, "*?[") {
		ms, err := filepath.Glob(p)
		if err != nil {
			return false
		}
		if len(ms) == 0 {
			return false // não existe agora: pode ser criado pelo próprio comando (link, mv): não dá para afirmar
		}
		for _, m := range ms {
			if !alvoSeguro(m, "/", roots) {
				return false
			}
		}
		return true
	}
	if proibidoNome(p) {
		return false
	}
	if _, err := os.Lstat(p); err != nil {
		return false // tem de existir agora
	}
	r, ok := resolver(p)
	if !ok {
		return false
	}
	// pai e alvo, ambos resolvidos, têm de ficar dentro da MESMA raiz segura
	pai, ok := resolver(filepath.Dir(p))
	if !ok {
		return false
	}
	dentroDeRaiz := func(x string) bool {
		for _, root := range roots {
			if dentro(root, x) {
				return true
			}
		}
		return false
	}
	paiOk := dentroDeRaiz(pai)
	for _, root := range roots {
		paiOk = paiOk || pai == root
	}
	if !dentroDeRaiz(r) || !paiOk {
		return false
	}
	if proibidoNome(r) {
		return false
	}
	// o disco do macOS ignora maiúsculas e o git não: o rastreio só vale dentro da worktree (em /tmp não há projeto a proteger)
	for _, root := range roots {
		if root != "/tmp" && root != "/private/tmp" && dentro(root, r) && rastreado(r) {
			return false
		}
	}
	return true
}

// rastreado: o arquivo (ou algo dentro da pasta) é versionado. Na dúvida, conta como rastreado.
func rastreado(p string) bool {
	_, err := git(filepath.Dir(p), "ls-files", "--error-unmatch", "--", ":(icase,literal)"+filepath.Base(p))
	if err == nil {
		return true
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return true
	}
	switch ee.ExitCode() {
	case 1:
		return false // fora do índice
	case 128:
		out, _ := git(filepath.Dir(p), "rev-parse", "--is-inside-work-tree")
		return out == "true" // 128 dentro de repositório: erro real; fora de repositório: nada rastreado
	}
	return true
}
