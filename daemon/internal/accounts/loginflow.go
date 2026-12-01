package accounts

import (
	"bufio"
	"io"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/agentbin"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// loginPrazoPadrao é o tempo que o daemon espera o dono terminar o login no navegador.
const loginPrazoPadrao = 10 * time.Minute

// codigoMax: o código do login do Claude tem algumas centenas de caracteres; acima disso é colagem errada.
const codigoMax = 1024

// LoginFlows faz o login das contas sem terminal (plano 72). Antes, "Fazer login" abria uma sessão do claude e o daemon colava
// "/login" depois de 30 s sem SessionStart; numa pasta nova (tema, método de login) ou com o aviso de confiança na pasta ("Não, sair"
// marcado) o Enter colado saía do claude ou ia como código. Agora o daemon roda `claude auth login --claudeai` (ou `codex login`) com a
// pasta da conta: o agente abre o navegador deste Mac, o link fica na tela para abrir de novo, o código do fim do login do Claude é
// colado pela tela e chega ao processo pela entrada padrão, e o fim do processo diz se deu certo. O daemon nunca vê nem grava o token: é o
// agente quem grava no Keychain (Claude) ou no auth.json (Codex), como faria no terminal.
type LoginFlows struct {
	ClaudeBin, CodexBin string        // caminhos configurados (vazio: agentbin.Resolve, o mesmo do launcher)
	Timeout             time.Duration // prazo para terminar (padrão loginPrazoPadrao)
	Depois              func(account string)
	Now                 func() time.Time

	mu     sync.Mutex
	fluxos map[string]*fluxoLogin
	wg     sync.WaitGroup
}

type fluxoLogin struct {
	estado    api.AccountLoginFlow
	pid       int
	stdin     io.WriteCloser
	cancelado bool
	expirou   bool
	ultima    string // última linha do agente sem link (mensagem de erro)
	// codigos colados neste login, só para tirá-los da saída do agente (que vira mensagem); some quando o processo termina.
	codigos []string
}

// semCodigo tira da linha os códigos colados (o agente pode repetir o código recusado na mensagem de erro).
func (f *fluxoLogin) semCodigo(ln string) string {
	for _, c := range f.codigos {
		ln = strings.ReplaceAll(ln, c, "[código omitido]")
	}
	return ln
}

func (l *LoginFlows) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// Get devolve o login da conta (idle se nunca houve um desde que o daemon subiu).
func (l *LoginFlows) Get(account string) api.AccountLoginFlow {
	l.mu.Lock()
	defer l.mu.Unlock()
	if f := l.fluxos[account]; f != nil {
		return f.estado
	}
	return api.AccountLoginFlow{Account: account, State: api.LoginFlowIdle}
}

// Start começa o login da conta. Já havendo um em andamento, devolve esse (um processo por conta).
func (l *LoginFlows) Start(account string, e Entry) (api.AccountLoginFlow, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if f := l.fluxos[account]; f != nil && f.estado.State == api.LoginFlowWaiting {
		return f.estado, nil
	}
	provider := e.provider()
	nome, conf, args := "claude", l.ClaudeBin, []string{"auth", "login", "--claudeai"}
	if provider == api.ProviderOpenAI {
		nome, conf, args = "codex", l.CodexBin, []string{"login"}
	}
	bin, err := agentbin.Resolve(nome, conf)
	if err != nil {
		return api.AccountLoginFlow{}, err
	}
	dir, err := os.MkdirTemp("", "podium-login-") // pasta vazia: sem aviso de confiança nem configuração de projeto
	if err != nil {
		return api.AccountLoginFlow{}, err
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = ambienteDoAgente(os.Environ(), provider, ExpandHome(dirOf(e)))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // grupo próprio: cancelar mata o agente e o que ele abriu, pelo pid guardado
	stdin, err := cmd.StdinPipe()
	if err != nil {
		os.RemoveAll(dir)
		return api.AccountLoginFlow{}, err
	}
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return api.AccountLoginFlow{}, err
	}
	f := &fluxoLogin{
		estado: api.AccountLoginFlow{
			Account:     account,
			State:       api.LoginFlowWaiting,
			AcceptsCode: provider != api.ProviderOpenAI,
			StartedAt:   l.now().UTC().Format(time.RFC3339Nano),
		},
		pid:   cmd.Process.Pid,
		stdin: stdin,
	}
	if l.fluxos == nil {
		l.fluxos = map[string]*fluxoLogin{}
	}
	l.fluxos[account] = f

	prazo := l.Timeout
	if prazo <= 0 {
		prazo = loginPrazoPadrao
	}
	timer := time.AfterFunc(prazo, func() {
		l.mu.Lock()
		f.expirou = true
		l.mu.Unlock()
		matarGrupo(f.pid)
	})
	lido := make(chan struct{})
	l.wg.Add(2)
	go func() {
		defer l.wg.Done()
		defer close(lido)
		l.ler(f, pr)
	}()
	go func() {
		defer l.wg.Done()
		err := cmd.Wait()
		timer.Stop()
		pw.Close()
		<-lido
		stdin.Close()
		os.RemoveAll(dir)
		l.mu.Lock()
		switch {
		case f.cancelado:
			f.estado.State, f.estado.Message = api.LoginFlowCanceled, "Login cancelado."
		case f.expirou:
			f.estado.State = api.LoginFlowFailed
			f.estado.Message = "O login passou do tempo (" + prazo.String() + ") sem terminar no navegador. Comece de novo."
		case err == nil:
			f.estado.State, f.estado.Message = api.LoginFlowOK, "Login feito."
		default:
			f.estado.State = api.LoginFlowFailed
			f.estado.Message = f.ultima
			if f.estado.Message == "" {
				f.estado.Message = "O login não terminou. Tente de novo."
			}
		}
		f.estado.Message = f.semCodigo(f.estado.Message)
		f.codigos, f.ultima = nil, ""
		ok := f.estado.State == api.LoginFlowOK
		l.mu.Unlock()
		if !ok {
			log.Printf("podiumd: conta %s: o login pelo daemon não terminou (%s)", account, f.estado.State)
		}
		if ok && l.Depois != nil {
			l.Depois(account)
		}
	}()
	return f.estado, nil
}

var (
	reURL  = regexp.MustCompile(`https://[^\s"'<>]+`)
	reANSI = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]|\x1b\][^\x07]*\x07`)
	// convite do claude para colar o código, impresso sem quebra de linha antes da resposta
	reConvite = regexp.MustCompile(`(?i)^.*paste code here if prompted\s*>\s*`)
)

// ler acompanha a saída do agente: o primeiro link https vira a URL do login; a última linha sem link fica como mensagem de erro.
func (l *LoginFlows) ler(f *fluxoLogin, r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 4096), 64<<10)
	sc.Split(linhasCR)
	for sc.Scan() {
		ln := strings.TrimSpace(reConvite.ReplaceAllString(reANSI.ReplaceAllString(sc.Text(), ""), ""))
		if ln == "" {
			continue
		}
		l.mu.Lock()
		ln = f.semCodigo(ln)
		if u := reURL.FindString(ln); u != "" {
			if f.estado.URL == "" {
				f.estado.URL = u
			}
		} else {
			if utf8.RuneCountInString(ln) > 300 {
				ln = string([]rune(ln)[:300]) + "…"
			}
			f.ultima = ln
		}
		l.mu.Unlock()
	}
	io.Copy(io.Discard, r) // linha gigante: descarta o resto para o agente não travar escrevendo
}

// linhasCR divide em \n e em \r (o claude reescreve a linha com \r).
func linhasCR(data []byte, atEOF bool) (int, []byte, error) {
	for i, b := range data {
		if b == '\n' || b == '\r' {
			return i + 1, data[:i], nil
		}
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// Code entrega ao agente o código mostrado no fim do login do Claude. O código não é guardado nem registrado.
func (l *LoginFlows) Code(account, code string) (api.AccountLoginFlow, error) {
	code = strings.TrimSpace(code)
	switch {
	case code == "":
		return api.AccountLoginFlow{}, invalid("cole o código mostrado no navegador no fim do login")
	case len(code) > codigoMax:
		return api.AccountLoginFlow{}, invalid("o código colado é grande demais: copie só o código mostrado no navegador")
	case strings.IndexFunc(code, unicode.IsControl) >= 0:
		return api.AccountLoginFlow{}, invalid("o código tem quebra de linha ou caractere invisível: copie só o código mostrado no navegador")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.fluxos[account]
	if f == nil || f.estado.State != api.LoginFlowWaiting {
		return api.AccountLoginFlow{}, &ConflictError{Msg: "não há login em andamento nesta conta: clique em Fazer login de novo"}
	}
	if !f.estado.AcceptsCode {
		return api.AccountLoginFlow{}, &ConflictError{Msg: "o login do Codex termina sozinho no navegador; não há código para colar"}
	}
	f.codigos = append(f.codigos, code) // antes de escrever: o eco do agente já sai sem o código
	if _, err := io.WriteString(f.stdin, code+"\n"); err != nil {
		return api.AccountLoginFlow{}, &ConflictError{Msg: "o login já terminou: veja o resultado e, se preciso, comece de novo"}
	}
	return f.estado, nil
}

// Cancel encerra o login em andamento da conta (sem login em andamento, só devolve o estado).
func (l *LoginFlows) Cancel(account string) (api.AccountLoginFlow, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.fluxos[account]
	if f == nil {
		return api.AccountLoginFlow{Account: account, State: api.LoginFlowIdle}, nil
	}
	if f.estado.State == api.LoginFlowWaiting && !f.cancelado {
		f.cancelado = true
		matarGrupo(f.pid)
	}
	return f.estado, nil
}

// CancelarTodos encerra todos os logins em andamento (desligamento do daemon e testes).
func (l *LoginFlows) CancelarTodos() {
	l.mu.Lock()
	ids := make([]string, 0, len(l.fluxos))
	for id := range l.fluxos {
		ids = append(ids, id)
	}
	l.mu.Unlock()
	for _, id := range ids {
		l.Cancel(id)
	}
}

// Esperar aguarda os processos de login terminarem (depois de CancelarTodos, no desligamento e nos testes).
func (l *LoginFlows) Esperar() { l.wg.Wait() }

// matarGrupo mata o grupo do processo de login pelo pid que o daemon guardou (nunca por nome).
func matarGrupo(pid int) {
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}
