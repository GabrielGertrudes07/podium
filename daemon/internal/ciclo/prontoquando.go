package ciclo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 94, item B: o daemon confere o "Pronto quando" mecânico de uma executora que reportou concluida=true. "Script mede, LLM decide":
// o que é checável sem LLM (comando da lista permitida, arquivo, PR aberto) roda aqui; o resto é "não verificável" e a orquestradora decide.
// Falha NÃO reabre o plano nem encerra nada: vira um aviso curto à mãe.
//
// Formato das checagens (uma por linha da seção "Pronto quando"):
//
//	- [cmd] go test ./...          comando da lista permitida (sem shell)
//	- [arquivo] docs/x.md          o arquivo existe dentro da pasta da executora
//	- [pr] aberto                  o PR da executora está aberto (como o gh o vê)

// Tipos de checagem.
const (
	ChecaCmd     = "cmd"
	ChecaArquivo = "arquivo"
	ChecaPR      = "pr"
	ChecaTexto   = "texto" // linha que não é checagem mecânica: não verificável
)

// Checagem é uma linha do "Pronto quando".
type Checagem struct {
	Tipo string
	Alvo string
}

var reChecagem = regexp.MustCompile(`(?i)^(?:[-*+]|\d+[.)])?\s*\[(cmd|arquivo|pr)\]\s*(.*)$`)

// SecaoProntoQuando devolve o texto da seção "Pronto quando" de um plano em Markdown (do título "## Pronto quando" até o próximo "## ").
// Texto sem esse título é tomado como a própria seção (o campo `done` da proposta).
func SecaoProntoQuando(md string) string {
	linhas := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	ini := -1
	for i, l := range linhas {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "## ") && strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(t, "## ")), "pronto quando") {
			ini = i + 1
			break
		}
	}
	if ini < 0 {
		return strings.TrimSpace(md)
	}
	fim := len(linhas)
	for i := ini; i < len(linhas); i++ {
		if strings.HasPrefix(strings.TrimSpace(linhas[i]), "## ") {
			fim = i
			break
		}
	}
	return strings.TrimSpace(strings.Join(linhas[ini:fim], "\n"))
}

// ExtrairChecagens separa a seção em checagens mecânicas ([cmd], [arquivo], [pr]) e linhas de texto (não verificáveis). Linhas vazias
// somem. Uma seção sem nenhuma linha devolve lista vazia.
func ExtrairChecagens(secao string) []Checagem {
	var out []Checagem
	for _, l := range strings.Split(strings.ReplaceAll(secao, "\r\n", "\n"), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if m := reChecagem.FindStringSubmatch(l); m != nil {
			out = append(out, Checagem{Tipo: strings.ToLower(m[1]), Alvo: strings.TrimSpace(m[2])})
			continue
		}
		out = append(out, Checagem{Tipo: ChecaTexto, Alvo: l})
	}
	return out
}

// Rodar executa argv em dir e devolve a saída (stdout+stderr) e o código de saída. Erro = não conseguiu rodar (ou estourou o tempo).
type Rodar func(ctx context.Context, dir string, argv []string) (saida string, codigo int, err error)

// VerificarOpts liga a verificação ao ambiente.
type VerificarOpts struct {
	Dir     string        // pasta da executora (a worktree dela)
	Timeout time.Duration // por comando (0 = 5 min)
	Rodar   Rodar         // nil = exec real (grupo de processos, ambiente sem segredos)
	// PR devolve o PR da executora como o gh o vê (nil = sem como saber: [pr] fica não verificável). Devolver (nil, nil) = sem PR.
	PR func(ctx context.Context) (*api.GitPR, error)
}

const (
	timeoutPadrao = 5 * time.Minute
	maxSaida      = 240 // bytes do rabo da saída que vão ao relato
)

// Verificar roda as checagens e devolve o resultado. Nunca devolve erro: o que não deu para checar vira nao_verificavel com o motivo.
func Verificar(ctx context.Context, cs []Checagem, o VerificarOpts, planN int, agora time.Time) api.VerificacaoPronto {
	if o.Timeout <= 0 {
		o.Timeout = timeoutPadrao
	}
	if o.Rodar == nil {
		o.Rodar = rodarDeVerdade
	}
	v := api.VerificacaoPronto{PlanN: planN, At: agora.UTC().Format(time.RFC3339), Itens: []api.VerificacaoItem{}}
	for _, c := range cs {
		v.Itens = append(v.Itens, verificarUma(ctx, c, o))
	}
	var passou, falhou, naoVer int
	for _, it := range v.Itens {
		switch it.Status {
		case api.VerificacaoPassou:
			passou++
		case api.VerificacaoFalhou:
			falhou++
		default:
			naoVer++
		}
	}
	switch {
	case falhou > 0:
		v.Status = api.VerificacaoFalhou
	case passou > 0 && naoVer == 0:
		v.Status = api.VerificacaoPassou
	case passou > 0:
		v.Status = api.VerificacaoPassou // o mecânico passou; o resto é da orquestradora (dito no resumo)
	default:
		v.Status = api.VerificacaoNaoVerificavel
	}
	v.Resumo = fmt.Sprintf("%d passou, %d falhou, %d não verificável", passou, falhou, naoVer)
	return v
}

func verificarUma(ctx context.Context, c Checagem, o VerificarOpts) api.VerificacaoItem {
	it := api.VerificacaoItem{Tipo: c.Tipo, Alvo: limpaSaida(c.Alvo, 200), Status: api.VerificacaoNaoVerificavel}
	switch c.Tipo {
	case ChecaTexto:
		it.Saida = "não é checagem mecânica: a orquestradora decide"
	case ChecaArquivo:
		it.Status, it.Saida = checarArquivo(o.Dir, c.Alvo)
	case ChecaPR:
		it.Status, it.Saida = checarPR(ctx, c.Alvo, o)
	case ChecaCmd:
		argv, nativo, motivo := comandoPermitido(c.Alvo, o.Dir)
		switch {
		case motivo != "":
			it.Saida = "recusado: " + motivo
		case nativo != nil:
			it.Status, it.Saida = checarArquivo(o.Dir, nativo[0])
		default:
			cctx, cancel := context.WithTimeout(ctx, o.Timeout)
			saida, codigo, err := o.Rodar(cctx, o.Dir, argv)
			estouro := errors.Is(cctx.Err(), context.DeadlineExceeded)
			cancel()
			switch {
			case estouro:
				it.Status, it.Saida = api.VerificacaoFalhou, fmt.Sprintf("estourou o tempo (%s)", o.Timeout)
			case err != nil:
				it.Saida = "não consegui rodar: " + limpaSaida(err.Error(), maxSaida)
			case codigo != 0:
				it.Status, it.Saida = api.VerificacaoFalhou, fmt.Sprintf("saiu com código %d: %s", codigo, rabo(saida))
			default:
				it.Status = api.VerificacaoPassou
			}
		}
	}
	return it
}

// checarArquivo confere que o caminho existe DENTRO de dir (relativo; nada de sair por .. ou por link simbólico).
func checarArquivo(dir, alvo string) (status, saida string) {
	alvo = strings.TrimSpace(alvo)
	if alvo == "" || dir == "" {
		return api.VerificacaoNaoVerificavel, "sem caminho ou sem pasta da executora"
	}
	p, ok := dentroDe(dir, alvo)
	if !ok {
		return api.VerificacaoNaoVerificavel, "recusado: o caminho sai da pasta da executora"
	}
	if _, err := os.Stat(p); err != nil {
		return api.VerificacaoFalhou, "não existe: " + limpaSaida(alvo, 120)
	}
	return api.VerificacaoPassou, ""
}

func checarPR(ctx context.Context, alvo string, o VerificarOpts) (status, saida string) {
	if a := strings.ToLower(strings.TrimSpace(alvo)); a != "aberto" && a != "" {
		return api.VerificacaoNaoVerificavel, "recusado: só [pr] aberto é conhecido"
	}
	if o.PR == nil {
		return api.VerificacaoNaoVerificavel, "sem como conferir o PR agora"
	}
	pr, err := o.PR(ctx)
	switch {
	case err != nil:
		return api.VerificacaoNaoVerificavel, "gh indisponível: " + limpaSaida(err.Error(), 120)
	case pr == nil:
		return api.VerificacaoFalhou, "a executora não tem PR"
	case pr.State != "aberto":
		return api.VerificacaoFalhou, fmt.Sprintf("PR #%d está %s", pr.Number, limpaSaida(pr.State, 20))
	}
	return api.VerificacaoPassou, ""
}

// dentroDe resolve rel dentro de dir. Recusa caminho absoluto, "..", e link simbólico que aponte para fora (confere o que já existe).
func dentroDe(dir, rel string) (string, bool) {
	if filepath.IsAbs(rel) || strings.ContainsRune(rel, 0) {
		return "", false
	}
	p := filepath.Join(dir, rel)
	if r, err := filepath.Rel(dir, p); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", false
	}
	raiz, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		if r, err := filepath.Rel(raiz, real); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			return "", false
		}
	}
	return p, true
}

// ---- lista permitida ----

var reSeguro = regexp.MustCompile(`^[A-Za-z0-9_./:=@,+%-]+$`)

// flags do go test aceitas (as que executam outro programa ou escrevem fora, como -exec, -toolexec, -o, -coverprofile, ficam de fora).
var flagsGoTest = map[string]bool{"run": true, "count": true, "race": true, "short": true, "v": true, "timeout": true, "tags": true,
	"p": true, "failfast": true, "parallel": true, "skip": true, "shuffle": true}

// flagsComValor são as flags de flagsGoTest que levam um valor no argumento seguinte (sem "=").
var flagsComValor = map[string]bool{"run": true, "count": true, "timeout": true, "tags": true, "p": true, "parallel": true, "skip": true, "shuffle": true}

// comandoPermitido valida o comando contra a lista do daemon (go test, pnpm test, gh pr view, test -f). Não passa por shell: o texto é
// separado em palavras e qualquer caractere de shell é recusado. Devolve o argv a rodar; nativo != nil quando é "test -f" (o daemon
// confere o arquivo sem rodar nada). motivo != "" = recusado.
func comandoPermitido(cmd string, dir string) (argv []string, nativo []string, motivo string) {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return nil, nil, "comando vazio"
	}
	for _, r := range cmd {
		if unicode.IsControl(r) {
			return nil, nil, "caractere de controle no comando"
		}
	}
	ws := strings.Fields(cmd)
	for _, w := range ws {
		if !reSeguro.MatchString(w) {
			return nil, nil, fmt.Sprintf("a palavra %q tem caractere que o daemon não aceita (sem shell, sem aspas, sem pipe)", clip(w, 40))
		}
	}
	switch {
	case ws[0] == "test":
		if len(ws) != 3 || ws[1] != "-f" {
			return nil, nil, "só `test -f <arquivo>` é permitido"
		}
		return nil, []string{ws[2]}, ""
	case ws[0] == "go":
		return goTest(ws, dir)
	case ws[0] == "pnpm":
		return pnpmTest(ws, dir)
	case ws[0] == "gh":
		return ghPRView(ws)
	}
	return nil, nil, fmt.Sprintf("comando %q fora da lista permitida (go test, pnpm test, gh pr view, test -f)", clip(ws[0], 30))
}

func slicesContains(l []string, x string) bool {
	for _, v := range l {
		if v == x {
			return true
		}
	}
	return false
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// opcaoDir lê "-C <dir>" no início de ws[1:]; devolve o resto. O dir tem de ficar dentro da pasta da executora.
func opcaoDir(ws []string, flags ...string) (dirRel string, resto []string, motivo string) {
	resto = ws
	if len(resto) >= 2 {
		for _, f := range flags {
			if resto[0] == f {
				if _, ok := dentroDe(".", "x"); !ok { // nunca acontece; mantém dentroDe() usado só por quem tem dir
					return "", nil, "interno"
				}
				return resto[1], resto[2:], ""
			}
		}
	}
	return "", resto, ""
}

func goTest(ws []string, dir string) ([]string, []string, string) {
	sub, resto, m := opcaoDir(ws[1:], "-C")
	if m != "" {
		return nil, nil, m
	}
	if len(resto) == 0 || resto[0] != "test" {
		return nil, nil, "só `go test` é permitido"
	}
	args := []string{"go"}
	if sub != "" {
		if _, ok := dentroDe(dir, sub); !ok {
			return nil, nil, "o -C sai da pasta da executora"
		}
		args = append(args, "-C", sub)
	}
	args = append(args, "test")
	rest := resto[1:]
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if strings.HasPrefix(a, "-") {
			nome := strings.TrimLeft(a, "-")
			val := strings.Contains(nome, "=")
			if val {
				nome = nome[:strings.Index(nome, "=")]
			}
			if !flagsGoTest[nome] {
				return nil, nil, fmt.Sprintf("a flag %q do go test não é permitida", clip(a, 30))
			}
			args = append(args, a)
			if !val && flagsComValor[nome] && i+1 < len(rest) {
				i++
				if strings.HasPrefix(rest[i], "-") {
					return nil, nil, "valor de flag inválido"
				}
				args = append(args, rest[i])
			}
			continue
		}
		if filepath.IsAbs(a) || slicesContains(strings.Split(a, "/"), "..") {
			return nil, nil, "pacote fora da pasta da executora"
		}
		args = append(args, a)
	}
	return args, nil, ""
}

func pnpmTest(ws []string, dir string) ([]string, []string, string) {
	sub, resto, m := opcaoDir(ws[1:], "-C", "--dir")
	if m != "" {
		return nil, nil, m
	}
	if len(resto) != 1 || resto[0] != "test" {
		return nil, nil, "só `pnpm test` é permitido (sem argumentos extras)"
	}
	args := []string{"pnpm"}
	if sub != "" {
		if _, ok := dentroDe(dir, sub); !ok {
			return nil, nil, "o -C sai da pasta da executora"
		}
		args = append(args, "-C", sub)
	}
	return append(args, "test"), nil, ""
}

func ghPRView(ws []string) ([]string, []string, string) {
	if len(ws) < 3 || ws[1] != "pr" || ws[2] != "view" {
		return nil, nil, "só `gh pr view` é permitido"
	}
	for _, a := range ws[3:] {
		if strings.HasPrefix(a, "-") && a != "--json" && !strings.HasPrefix(a, "--json=") && a != "--comments" {
			return nil, nil, fmt.Sprintf("a flag %q do gh pr view não é permitida", clip(a, 30))
		}
	}
	return ws, nil, ""
}

// ---- execução ----

// rodarDeVerdade executa argv em dir com o ambiente sem segredos, em grupo de processos próprio: no tempo estourado mata o grupo
// (go test e pnpm deixam filhos). Mata só o que ele mesmo abriu, nunca por nome.
func rodarDeVerdade(ctx context.Context, dir string, argv []string) (string, int, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = ambienteLimpo(os.Environ())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	var buf limitado
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) && ctx.Err() == nil {
		return buf.String(), ee.ExitCode(), nil
	}
	if err != nil && ctx.Err() == nil {
		return buf.String(), -1, err
	}
	return buf.String(), 0, ctx.Err()
}

// ambienteLimpo tira do ambiente o que parece segredo e as variáveis do próprio Podium (token do daemon, escopo das sessões).
func ambienteLimpo(env []string) []string {
	var out []string
	for _, kv := range env {
		k := strings.ToUpper(kv[:max(0, strings.IndexByte(kv, '='))])
		if strings.HasPrefix(k, "PODIUM_") || strings.Contains(k, "TOKEN") || strings.Contains(k, "SECRET") || strings.Contains(k, "PASSWORD") ||
			strings.Contains(k, "API_KEY") || strings.HasSuffix(k, "_KEY") || strings.HasPrefix(k, "ANTHROPIC_") || strings.HasPrefix(k, "CLAUDE") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// limitado guarda só o fim da saída (64 KB): comando verboso não enche a memória do daemon.
type limitado struct{ b bytes.Buffer }

const tetoBuffer = 64 << 10

func (l *limitado) Write(p []byte) (int, error) {
	n := len(p)
	l.b.Write(p)
	if l.b.Len() > tetoBuffer {
		l.b = *bytes.NewBuffer(append([]byte(nil), l.b.Bytes()[l.b.Len()-tetoBuffer:]...))
	}
	return n, nil
}
func (l *limitado) String() string { return l.b.String() }

var reCSI = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// limpaSaida deixa o texto numa linha, sem controle de terminal nem colchetes (não forja "[Podium]"), e corta em n bytes.
func limpaSaida(s string, n int) string {
	s = reCSI.ReplaceAllString(s, "")
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '[' || r == ']':
			b.WriteRune(' ')
		case unicode.IsControl(r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	t := strings.Join(strings.Fields(b.String()), " ")
	if len(t) > n {
		t = strings.ToValidUTF8(t[:n], "") + "…"
	}
	return t
}

// rabo devolve o fim da saída (onde o go test e o pnpm dizem o que falhou), numa linha.
func rabo(s string) string {
	s = strings.TrimSpace(reCSI.ReplaceAllString(s, ""))
	if len(s) > 4*maxSaida {
		s = s[len(s)-4*maxSaida:]
	}
	t := limpaSaida(s, 100000)
	if len(t) > maxSaida {
		t = "…" + strings.ToValidUTF8(t[len(t)-maxSaida:], "")
	}
	return t
}
