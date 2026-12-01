package conectores

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"
)

// Login inicia `claude mcp login --no-browser <nome>` num PTY e devolve a URL de autorização (plano 25, rota /autenticar).
//
// Provado com o claude 2.1.332:
//   - conector claude.ai: imprime `https://claude.ai/api/organizations/<org>/mcp/start-auth/<id>` e SAI (a autorização acontece no
//     site; o conector vale na próxima vez que o Claude Code abre);
//   - servidor local com OAuth (http/sse, inclusive o de plugin): sem terminal ele recusa ("this isn't an interactive terminal"); com PTY
//     imprime a URL do provedor (redirect_uri=http://localhost:<porta>/callback) e FICA ouvindo nessa porta até o login voltar. O
//     navegador tem que ser o do computador do daemon. O processo é limitado por Espera e morto pelo PID (nunca por nome);
//   - stdio (comando local) não tem OAuth: o login falha e a rota devolve só a instrução.
type Login struct {
	// Claude resolve o binário; Env dá as variáveis da conta (CLAUDE_CONFIG_DIR). Obrigatório o primeiro.
	Claude func() (string, error)
	Env    func(account string) []string
	// Concluido roda quando o login de um servidor local volta com sucesso (invalida a lista de conectores). Opcional.
	Concluido func(account, dir string)
	// ProcurarURL é quanto esperar a URL aparecer (padrão 25 s); Espera, quanto o login local pode demorar a voltar (padrão 5 min).
	ProcurarURL time.Duration
	Espera      time.Duration

	mu     sync.Mutex
	ativos map[string]*exec.Cmd
}

// ErrSemURL: o claude não imprimiu uma URL de autorização (servidor sem OAuth, versão diferente ou falha de rede).
var ErrSemURL = errors.New("o claude não devolveu um link de autorização para este conector")

var (
	osc = regexp.MustCompile("\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)")
	csi = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")
	url = regexp.MustCompile(`https?://[^\s"'<>\x1b\x07]+`)
)

// limpa tira as sequências de escape do terminal (inclusive o hiperlink OSC 8) da saída do PTY.
func limpa(b []byte) string { return csi.ReplaceAllString(osc.ReplaceAllString(string(b), ""), "") }

// urlDe devolve a primeira URL depois do texto "Visit this URL" (ou a primeira da saída, se o texto mudar).
func urlDe(saida string) string {
	if i := strings.Index(saida, "Visit this URL"); i >= 0 {
		saida = saida[i:]
	}
	return strings.TrimRight(url.FindString(saida), ".,;)")
}

// Iniciar roda o login de `nome` e devolve a URL. chave identifica (sessão, conector): um pedido novo mata o anterior.
func (l *Login) Iniciar(ctx context.Context, chave, account, dir, nome string) (string, error) {
	bin, err := l.Claude()
	if err != nil {
		return "", err
	}
	cmd := exec.Command(bin, "mcp", "login", "--no-browser", nome)
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		cmd.Dir = dir
	}
	cmd.Env = os.Environ()
	if l.Env != nil {
		cmd.Env = append(cmd.Env, l.Env(account)...)
	}
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 50, Cols: 4000})
	if err != nil {
		return "", err
	}
	l.mu.Lock()
	if l.ativos == nil {
		l.ativos = map[string]*exec.Cmd{}
	}
	if ant := l.ativos[chave]; ant != nil && ant.Process != nil {
		_ = ant.Process.Kill() // só o PID do pedido anterior deste mesmo conector
	}
	l.ativos[chave] = cmd
	l.mu.Unlock()

	achou := make(chan string, 1)
	saiu := make(chan struct{})
	go func() { // lê o PTY até o fim (sem ler, o claude trava ao escrever) e avisa quando a URL aparece
		var buf []byte
		tmp := make([]byte, 4096)
		enviada := false
		for {
			n, err := f.Read(tmp)
			buf = append(buf, tmp[:n]...)
			if len(buf) > 1<<16 {
				buf = buf[len(buf)-1<<16:]
			}
			if !enviada {
				if u := urlDe(limpa(buf)); u != "" && strings.Contains(limpa(buf), "authorize") {
					enviada = true
					achou <- u
				}
			}
			if err != nil {
				break
			}
		}
		_ = f.Close()
		close(saiu)
	}()
	espera := l.Espera
	if espera <= 0 {
		espera = 5 * time.Minute
	}
	go func() { // espera o processo; sucesso invalida a lista; passou do prazo, mata
		fim := make(chan error, 1)
		go func() { fim <- cmd.Wait() }()
		select {
		case err := <-fim:
			if err == nil && l.Concluido != nil {
				l.Concluido(account, dir)
			}
		case <-time.After(espera):
			_ = cmd.Process.Kill()
			<-fim
		}
		l.mu.Lock()
		if l.ativos[chave] == cmd {
			delete(l.ativos, chave)
		}
		l.mu.Unlock()
	}()
	procurar := l.ProcurarURL
	if procurar <= 0 {
		procurar = 25 * time.Second
	}
	select {
	case u := <-achou:
		return u, nil
	case <-saiu:
		select { // o processo saiu: a URL pode ter vindo no último pedaço
		case u := <-achou:
			return u, nil
		default:
		}
		return "", ErrSemURL
	case <-time.After(procurar):
		_ = cmd.Process.Kill()
		return "", ErrSemURL
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		return "", ctx.Err()
	}
}
