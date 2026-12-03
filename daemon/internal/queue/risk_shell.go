package queue

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 220 (achados A4, M9, M10 da revisão de qualidade do daemon): as regras por regex olhavam o texto cru, e aspas ou
// barra invertida escondiam o comando (`bash -c 'rm -rf ~'`, `"rm" -rf ~`, `r\m -rf ~` saíam como médio). Aqui o comando
// é quebrado em palavras do jeito do shell (aspas, escape, $(...), heredoc) só para ENXERGAR melhor; nada é executado.
// Postura: o que a análise não acompanha (nome de comando montado em variável, aspas sem fechar, aninhamento fundo) é alto.

const maxAninhado = 4

const (
	descComandoMontado  = "O nome do comando é montado na hora (variável, curinga ou escape): o Podium não sabe o que vai rodar."
	descNaoAnalisavel   = "O Podium não conseguiu analisar o comando (aspas ou parênteses sem fechar, ou aninhamento demais)."
	descRedirFora       = "Escreve em arquivo fora da pasta da sessão (redirecionamento ou tee para fora dela, para ~ ou para caminho em variável)."
	descRedirDentro     = "Escreve em arquivo por redirecionamento (> ou >>)."
	descSensivelEscrita = "Mexe em arquivo sensível (segredo, chave, shell ou serviço) com um comando que escreve ou executa."
	descSensivelLeitura = "Lê um arquivo sensível (segredo, chave ou configuração)."
)

// palavra do shell: txt é o valor sem aspas nem escape; cru é como foi escrita.
type palavra struct {
	txt, cru string
	aspas    bool // teve aspas ou escape
}

// tokenSh é uma palavra ou um operador (op != ""). Em op "<<" (heredoc), hd é o índice do corpo em lexido.corpos.
type tokenSh struct {
	op string
	w  palavra
	hd int
}

type lexido struct {
	toks   []tokenSh
	subs   []string // conteúdo de $(...), `...`, <(...) e >(...): também é comando
	corpos []string // corpos de heredoc
	ok     bool
}

type lexer struct {
	s string
	i int
}

func lexShell(s string) lexido {
	l := &lexer{s: s}
	return l.run(false)
}

// operadores do shell, do mais longo para o mais curto
var opsShell = []string{"&>>", "<<<", "<<-", "&&", "||", ";;", "|&", "&>", ">>", ">|", ">&", "<&", "<>", "<<", ";", "&", "|", "(", ")", "<", ">"}

func (l *lexer) run(ateParen bool) lexido {
	out := lexido{ok: true}
	var txt, cru strings.Builder
	tem, aspas := false, false
	esperaDelim, dash := false, false
	type pend struct {
		k     int
		delim string
		dash  bool
	}
	var pends []pend
	prof := 0
	fim := func() {
		if !tem {
			return
		}
		w := palavra{txt: txt.String(), cru: cru.String(), aspas: aspas}
		txt.Reset()
		cru.Reset()
		tem, aspas = false, false
		if esperaDelim {
			esperaDelim = false
			k := len(out.corpos)
			out.corpos = append(out.corpos, "")
			out.toks = append(out.toks, tokenSh{op: "<<", hd: k})
			pends = append(pends, pend{k, w.txt, dash})
			return
		}
		out.toks = append(out.toks, tokenSh{w: w, hd: -1})
	}
	for l.i < len(l.s) {
		c := l.s[l.i]
		prox := byte(0)
		if l.i+1 < len(l.s) {
			prox = l.s[l.i+1]
		}
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			fim()
			l.i++
		case c == '\n':
			fim()
			if esperaDelim {
				out.ok = false
			}
			out.toks = append(out.toks, tokenSh{op: "\n", hd: -1})
			l.i++
			for _, p := range pends {
				out.corpos[p.k] = l.corpoHeredoc(p.delim, p.dash)
			}
			pends = nil
		case c == '#' && !tem:
			for l.i < len(l.s) && l.s[l.i] != '\n' {
				l.i++
			}
		case c == '\\':
			if prox == '\n' {
				l.i += 2
				continue
			}
			if prox != 0 {
				txt.WriteByte(prox)
				cru.WriteString(l.s[l.i : l.i+2])
			}
			tem, aspas = true, true
			l.i += 2
		case c == '$' && prox == '\'': // $'...' (ANSI-C): escapes que a análise não decodifica; o cru guarda o $
			j := l.i + 2
			for j < len(l.s) && l.s[j] != '\'' {
				if l.s[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(l.s) {
				out.ok = false
				j = len(l.s) - 1
			}
			txt.WriteString(l.s[l.i+2 : j])
			cru.WriteString(l.s[l.i : j+1])
			tem, aspas = true, true
			l.i = j + 1
		case c == '\'':
			j := strings.IndexByte(l.s[l.i+1:], '\'')
			if j < 0 {
				out.ok = false
				txt.WriteString(l.s[l.i+1:])
				cru.WriteString(l.s[l.i:])
				tem, aspas = true, true
				l.i = len(l.s)
				continue
			}
			txt.WriteString(l.s[l.i+1 : l.i+1+j])
			cru.WriteString(l.s[l.i : l.i+2+j])
			tem, aspas = true, true
			l.i += j + 2
		case c == '"':
			ini := l.i
			l.i++
			fechou := false
			for l.i < len(l.s) {
				d := l.s[l.i]
				switch {
				case d == '"':
					fechou = true
				case d == '\\' && l.i+1 < len(l.s) && strings.IndexByte("$`\"\\\n", l.s[l.i+1]) >= 0:
					txt.WriteByte(l.s[l.i+1])
					l.i += 2
					continue
				case d == '$' && l.i+1 < len(l.s) && l.s[l.i+1] == '(':
					l.i += 2
					s0 := l.i
					r := l.run(true)
					out.ok = out.ok && r.ok
					out.subs = append(out.subs, l.s[s0:max(s0, l.i-1)])
					txt.WriteString("$(…)")
					continue
				case d == '`':
					s0 := l.i + 1
					j := strings.IndexByte(l.s[s0:], '`')
					if j < 0 {
						out.ok = false
						l.i = len(l.s)
						continue
					}
					out.subs = append(out.subs, l.s[s0:s0+j])
					txt.WriteString("`…`")
					l.i = s0 + j + 1
					continue
				default:
					txt.WriteByte(d)
				}
				l.i++
				if fechou {
					break
				}
			}
			if !fechou {
				out.ok = false
			}
			cru.WriteString(l.s[ini:l.i])
			tem, aspas = true, true
		case (c == '$' || c == '<' || c == '>') && prox == '(' && (c == '$' || !tem):
			// $(...) e, no começo da palavra, <(...) / >(...): o conteúdo é comando
			ini := l.i
			l.i += 2
			s0 := l.i
			r := l.run(true)
			out.ok = out.ok && r.ok
			out.subs = append(out.subs, l.s[s0:max(s0, l.i-1)])
			txt.WriteString(l.s[ini:l.i])
			cru.WriteString(l.s[ini:l.i])
			tem = true
		case c == '`':
			s0 := l.i + 1
			j := strings.IndexByte(l.s[s0:], '`')
			if j < 0 {
				out.ok = false
				l.i = len(l.s)
				continue
			}
			out.subs = append(out.subs, l.s[s0:s0+j])
			txt.WriteString(l.s[l.i : s0+j+1])
			cru.WriteString(l.s[l.i : s0+j+1])
			tem = true
			l.i = s0 + j + 1
		case c == '$' && prox == '{':
			j := strings.IndexByte(l.s[l.i:], '}')
			if j < 0 {
				out.ok = false
				j = len(l.s) - l.i - 1
			}
			txt.WriteString(l.s[l.i : l.i+j+1])
			cru.WriteString(l.s[l.i : l.i+j+1])
			tem = true
			l.i += j + 1
		case strings.IndexByte(";&|()<>", c) >= 0:
			if ateParen && c == ')' && prof == 0 {
				fim()
				l.i++
				if esperaDelim {
					out.ok = false
				}
				return out
			}
			// "2>" e "2>&1": o número é o descritor, não uma palavra
			if tem && !aspas && (c == '<' || c == '>') && soDigitos(txt.String()) {
				txt.Reset()
				cru.Reset()
				tem = false
			}
			fim()
			op := ""
			for _, o := range opsShell {
				if strings.HasPrefix(l.s[l.i:], o) {
					op = o
					break
				}
			}
			l.i += len(op)
			switch op {
			case "(":
				prof++
			case ")":
				prof--
			case "<<", "<<-":
				if esperaDelim {
					out.ok = false
				}
				esperaDelim, dash = true, op == "<<-"
				continue
			}
			if esperaDelim {
				out.ok = false
				esperaDelim = false
			}
			out.toks = append(out.toks, tokenSh{op: op, hd: -1})
		default:
			txt.WriteByte(c)
			cru.WriteByte(c)
			tem = true
			l.i++
		}
	}
	fim()
	if ateParen || esperaDelim {
		out.ok = false
	}
	return out
}

// corpoHeredoc lê, a partir de l.i, as linhas até o delimitador (fora dele, o corpo vai até o fim).
func (l *lexer) corpoHeredoc(delim string, dash bool) string {
	var b strings.Builder
	for l.i < len(l.s) {
		j := strings.IndexByte(l.s[l.i:], '\n')
		linha := l.s[l.i:]
		if j >= 0 {
			linha = l.s[l.i : l.i+j]
			l.i += j + 1
		} else {
			l.i = len(l.s)
		}
		cmp := linha
		if dash {
			cmp = strings.TrimLeft(cmp, "\t")
		}
		if cmp == delim {
			break
		}
		b.WriteString(linha)
		b.WriteByte('\n')
	}
	return b.String()
}

func soDigitos(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// separam comandos simples
var opSeparador = map[string]bool{";": true, "&&": true, "||": true, "|": true, "|&": true, "&": true, "\n": true, "(": true, ")": true, ";;": true}

// redirecionamentos de escrita: o alvo é a palavra seguinte
var opEscrita = map[string]bool{">": true, ">>": true, ">|": true, "&>": true, "&>>": true, ">&": true, "<>": true}

// redirecionamentos de leitura: a palavra seguinte é consumida
var opLeitura = map[string]bool{"<": true, "<<<": true, "<&": true}

// programas que rodam o comando que vem depois (pulando as opções deles)
var embrulhos = map[string]bool{"env": true, "nohup": true, "time": true, "command": true, "builtin": true, "exec": true, "nice": true, "caffeinate": true}

var shells = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "mksh": true, "fish": true}

var flagC = regexp.MustCompile(`^-[a-zA-Z]*c[a-zA-Z]*$`)

type cmdSimples struct {
	args    []palavra
	alvos   []palavra // destinos de escrita (> >> &> ...)
	strings []string  // here-strings (<<<)
	corpos  []string  // heredocs
}

func comandosSimples(lx lexido) []cmdSimples {
	var out []cmdSimples
	var cur cmdSimples
	for i := 0; i < len(lx.toks); i++ {
		t := lx.toks[i]
		switch {
		case t.op == "":
			cur.args = append(cur.args, t.w)
		case opSeparador[t.op]:
			out = append(out, cur)
			cur = cmdSimples{}
		case t.op == "<<":
			cur.corpos = append(cur.corpos, lx.corpos[t.hd])
		case opEscrita[t.op] || opLeitura[t.op]:
			if i+1 < len(lx.toks) && lx.toks[i+1].op == "" {
				i++
				w := lx.toks[i].w
				switch {
				case opEscrita[t.op]:
					if !(t.op == ">&" && (soDigitos(w.txt) || w.txt == "-")) {
						cur.alvos = append(cur.alvos, w)
					}
				case t.op == "<<<":
					cur.strings = append(cur.strings, w.txt)
				}
			}
		}
	}
	return append(out, cur)
}

// palavraDeComando devolve o índice da palavra que é o programa (pula VAR=valor e embrulhos com as opções deles); -1 se não há.
func palavraDeComando(args []palavra) int {
	i := 0
	for i < len(args) && envAssign.MatchString(args[i].txt) && !args[i].aspas {
		i++
	}
	for i < len(args) && embrulhos[filepath.Base(args[i].txt)] {
		i++
		for i < len(args) && (strings.HasPrefix(args[i].txt, "-") || envAssign.MatchString(args[i].txt)) {
			i++
		}
	}
	if i >= len(args) {
		return -1
	}
	return i
}

// nomeMontado: o nome do programa depende de expansão (variável, substituição, curinga, $'...').
func nomeMontado(w palavra) bool {
	if w.txt == "[" || w.txt == "[[" {
		return false
	}
	return strings.ContainsAny(w.cru, "$`*?[")
}

var devPermitido = regexp.MustCompile(`^/dev/(?:null|stdout|stderr|tty|fd/[0-9]+)$`)

// estadoDir é o diretório em que o trecho roda: "" = desconhecido ou fora da pasta; "." = a pasta da sessão sem cwd conhecido.
type analise struct {
	cwd      string
	raizes   []string // pasta da sessão e /tmp, já resolvidas
	dir      string
	alto     efeitos
	medio    efeitos
	sensivel bool
}

type efeitos []string

func (e *efeitos) add(d ...string) {
	for _, x := range d {
		dup := false
		for _, y := range *e {
			dup = dup || x == y
		}
		if !dup {
			*e = append(*e, x)
		}
	}
}

func novaAnalise(cwd string) *analise {
	a := &analise{cwd: cwd, dir: "."}
	cand := []string{"/tmp", "/private/tmp"}
	if cwd != "" && filepath.IsAbs(cwd) {
		a.dir = filepath.Clean(cwd)
		cand = append(cand, a.dir)
	}
	for _, r := range cand {
		a.raizes = append(a.raizes, filepath.Clean(r))
		if e, err := filepath.EvalSymlinks(r); err == nil {
			a.raizes = append(a.raizes, e)
		}
	}
	return a
}

// seguirLinks resolve o próprio caminho se ele for symlink (mesmo quebrado) e depois o ancestral existente mais fundo.
func seguirLinks(p string) string {
	for n := 0; n < 40; n++ {
		st, err := os.Lstat(p)
		if err != nil || st.Mode()&os.ModeSymlink == 0 {
			break
		}
		alvo, err := os.Readlink(p)
		if err != nil {
			break
		}
		if !filepath.IsAbs(alvo) {
			alvo = filepath.Join(filepath.Dir(p), alvo)
		}
		p = filepath.Clean(alvo)
	}
	if r, ok := resolver(p); ok {
		return r
	}
	return p
}

func (a *analise) dentroDasRaizes(p string) bool {
	r := seguirLinks(p)
	for _, root := range a.raizes {
		if r == root || dentro(root, r) {
			return true
		}
	}
	return false
}

// alvoDentro diz se escrever em w fica na pasta da sessão (ou em /tmp). Na dúvida, não.
func (a *analise) alvoDentro(w palavra) bool {
	if devPermitido.MatchString(w.txt) {
		return true
	}
	if w.txt == "" || strings.ContainsAny(w.cru, "$`*?[") || strings.HasPrefix(w.txt, "~") || temPontoPonto(w.txt) || CaminhoSensivel(w.txt) {
		return false
	}
	if filepath.IsAbs(w.txt) {
		return a.dentroDasRaizes(filepath.Clean(w.txt))
	}
	switch a.dir {
	case "":
		return false
	case ".":
		return true // sem cwd: relativo e sem ".." fica na pasta em que o agente está
	}
	return a.dentroDasRaizes(filepath.Join(a.dir, w.txt))
}

func (a *analise) cd(args []palavra) {
	var alvo *palavra
	for i := range args {
		if !strings.HasPrefix(args[i].txt, "-") || args[i].txt == "-" {
			alvo = &args[i]
			break
		}
	}
	switch {
	case alvo == nil, alvo.txt == "-", strings.HasPrefix(alvo.txt, "~"), strings.ContainsAny(alvo.cru, "$`*?["), temPontoPonto(alvo.txt):
		a.dir = ""
	case filepath.IsAbs(alvo.txt):
		if a.dentroDasRaizes(filepath.Clean(alvo.txt)) {
			a.dir = filepath.Clean(alvo.txt)
		} else {
			a.dir = ""
		}
	case a.dir != "" && a.dir != ".":
		a.dir = filepath.Join(a.dir, alvo.txt)
	}
}

// sensivelEm: palavra (sem espaço: frase em mensagem de commit não conta) que aponta para caminho sensível.
func sensivelEm(w palavra) bool {
	if w.txt == "" || strings.ContainsAny(w.txt, " \t\n") {
		return false
	}
	for _, parte := range strings.FieldsFunc(w.txt, func(r rune) bool { return r == '=' || r == ':' }) {
		if CaminhoSensivel(parte) {
			return true
		}
	}
	return false
}

// analisar percorre os comandos simples: nome montado, shell com -c/heredoc (analisado por dentro), alvo de
// escrita, caminho sensível e substituições.
func (a *analise) analisar(cmd string, depth int) {
	lx := lexShell(cmd)
	if !lx.ok {
		a.alto.add(descNaoAnalisavel)
	}
	for _, s := range lx.subs {
		a.dentro(s, depth)
	}
	for _, c := range comandosSimples(lx) {
		for _, w := range c.args {
			a.sensivel = a.sensivel || sensivelEm(w)
		}
		for _, w := range c.alvos {
			a.sensivel = a.sensivel || sensivelEm(w)
		}
		i := palavraDeComando(c.args)
		nome := ""
		if i >= 0 {
			if nomeMontado(c.args[i]) {
				a.alto.add(descComandoMontado)
			}
			nome = filepath.Base(c.args[i].txt)
		}
		alvos := c.alvos
		if nome == "tee" {
			for _, w := range c.args[i+1:] {
				if !strings.HasPrefix(w.txt, "-") {
					alvos = append(alvos, w)
				}
			}
		}
		for _, w := range alvos {
			if devPermitido.MatchString(w.txt) {
				continue
			}
			if a.alvoDentro(w) {
				if nome != "tee" || len(c.alvos) > 0 {
					a.medio.add(descRedirDentro)
				}
			} else {
				a.alto.add(descRedirFora)
			}
		}
		if nome == "cd" || nome == "pushd" {
			a.cd(c.args[i+1:])
		}
		// shell em qualquer posição (xargs sh -c, find -exec bash -c, timeout 5 bash -c): o script dele também é comando
		for j, w := range c.args {
			if !shells[filepath.Base(w.txt)] {
				continue
			}
			for k := j + 1; k < len(c.args); k++ {
				if flagC.MatchString(c.args[k].txt) {
					if k+1 < len(c.args) {
						a.dentro(c.args[k+1].txt, depth)
					}
					break
				}
			}
			for _, corpo := range c.corpos {
				a.dentro(corpo, depth)
			}
			for _, s := range c.strings {
				a.dentro(s, depth)
			}
		}
	}
}

// dentro classifica um comando aninhado e junta o resultado. Ele roda no diretório ATUAL da análise (a.dir, depois dos cd
// anteriores): com o cwd original, `cd ~ && bash -c 'echo x > a.txt'` passava como escrita dentro da pasta da sessão.
func (a *analise) dentro(cmd string, depth int) {
	r, eff := classificar(a.filha(), cmd, depth+1)
	switch r {
	case api.RiscoAlto:
		a.alto.add(eff...)
	case api.RiscoMedio:
		a.medio.add(eff...)
	}
}

// tiraAspas remove aspas e barras invertidas: `"rm"`, `r\m` e `'rm'` voltam a ser rm para as regras por regex.
func tiraAspas(s string) string {
	return strings.NewReplacer(`'`, "", `"`, "", `\`, "").Replace(s)
}

// filha é a análise de um comando aninhado: mesmas raízes e cwd, mas começando no diretório em que o pai está agora.
func (a *analise) filha() *analise {
	f := novaAnalise(a.cwd)
	f.dir = a.dir
	return f
}

// classifyShell é o classificador de shell. cwd vazio = pasta desconhecida (relativo sem ".." conta como dentro dela).
func classifyShell(cmd, cwd string, depth int) (risk string, effects []string) {
	return classificar(novaAnalise(cwd), cmd, depth)
}

func classificar(a *analise, cmd string, depth int) (risk string, effects []string) {
	if depth > maxAninhado {
		return api.RiscoAlto, []string{descNaoAnalisavel}
	}
	limpo := tiraAspas(cmd)
	for _, r := range rulesAlto {
		if r.re.MatchString(cmd) || r.re.MatchString(limpo) {
			a.alto.add(r.desc)
		}
	}
	a.analisar(cmd, depth)
	semNulo := descartaNulo.ReplaceAllString(cmd, " ") // "> /dev/null" e "2>&1" não escrevem em arquivo
	for _, r := range rulesMedio {
		if r.re.MatchString(semNulo) {
			a.medio.add(r.desc)
		}
	}
	leitura := len(a.medio) == 0
	if leitura {
		for _, seg := range splitSeg.Split(cmd, -1) {
			if !segmentReadOnly(seg) {
				leitura = false
				a.medio.add("Comando fora da lista de leitura segura: tratado como escrita.")
				break
			}
		}
	}
	if a.sensivel {
		if leitura {
			a.medio.add(descSensivelLeitura)
		} else {
			a.alto.add(descSensivelEscrita)
		}
	}
	switch {
	case len(a.alto) > 0:
		return api.RiscoAlto, a.alto
	case len(a.medio) > 0:
		return api.RiscoMedio, a.medio
	}
	return api.RiscoBaixo, []string{"Só lê: não altera arquivos nem usa a rede."}
}
