package conectores

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	neturl "net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Gerenciador cadastra e remove servidores MCP pela configuração do próprio Claude Code (`claude mcp add-json` e `claude mcp
// remove`), com o login da conta da sessão e na pasta dela. O Podium não escreve no ~/.claude.json nem no .mcp.json: quem grava é
// o claude, e a descoberta (Descobridor) passa a enxergar o servidor novo na próxima leitura.
//
// Segredo: a configuração (URL, comando, headers, env) vai pela ENTRADA PADRÃO do `claude mcp add-json <nome> -`, nunca pela linha
// de comando (que outro processo do usuário enxerga no `ps`), e nunca entra em log, erro ou resposta.
type Gerenciador struct {
	// Claude resolve o binário; Env dá as variáveis da conta (CLAUDE_CONFIG_DIR). Obrigatório o primeiro.
	Claude func() (string, error)
	Env    func(account string) []string
	// Mudou roda depois de cadastrar ou remover (invalida a lista de conectores). Opcional.
	Mudou func(account, dir string)
	// Rodar substitui a execução do claude (testes). nil = exec de verdade.
	Rodar func(ctx context.Context, account, dir string, stdin []byte, args ...string) (stdout, stderr []byte, err error)
}

// ErrNomeEmUso: já existe um servidor com esse nome no escopo escolhido.
var ErrNomeEmUso = errors.New("já existe um conector com esse nome")

// ErrInvalido é um pedido de conector novo mal formado; a mensagem é para o dono e nunca traz segredo.
type ErrInvalido struct{ Msg string }

func (e *ErrInvalido) Error() string { return e.Msg }

var nomeOK = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
var chaveEnvOK = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
var chaveHeaderOK = regexp.MustCompile("^[!#$%&'*+\\-.^_`|~0-9A-Za-z]{1,128}$")

// escopoClaude traduz o escopo do contrato para o do `claude mcp`.
func escopoClaude(e string) (string, bool) {
	switch e {
	case "", api.ConectorEscopoUsuario:
		return "user", true
	case api.ConectorEscopoLocal:
		return "local", true
	case api.ConectorEscopoProjeto:
		return "project", true
	}
	return "", false
}

// OrigemDoEscopo é a origem com que a descoberta vai listar um servidor cadastrado nesse escopo.
func OrigemDoEscopo(e string) string {
	if e == api.ConectorEscopoProjeto {
		return api.ConectorOrigemProjeto
	}
	return api.ConectorOrigemUsuario
}

// MontarJSON valida o pedido e devolve o nome e o JSON de configuração que vai para o `claude mcp add-json`.
func MontarJSON(req api.ConectorNovoRequest) (string, []byte, error) {
	nome := strings.TrimSpace(req.Nome)
	if !nomeOK.MatchString(nome) {
		return "", nil, &ErrInvalido{"Nome inválido: use letras, números, - ou _ (até 64), começando por letra ou número."}
	}
	if nome == NomePodium || nome == nomeChrome {
		return "", nil, &ErrInvalido{"Esse nome é reservado. Escolha outro."}
	}
	if _, ok := escopoClaude(req.Escopo); !ok {
		return "", nil, &ErrInvalido{"Escopo inválido: use usuario, local ou projeto."}
	}
	if req.Escopo == api.ConectorEscopoProjeto && (len(req.Headers) > 0 || len(req.Env) > 0) {
		return "", nil, &ErrInvalido{"O escopo projeto grava no .mcp.json da pasta, que costuma ir para o git: credenciais (headers ou env) só nos escopos usuario ou local."}
	}
	cfg := map[string]any{}
	switch req.Tipo {
	case api.ConectorTipoHTTP, api.ConectorTipoSSE:
		u, err := neturl.Parse(strings.TrimSpace(req.URL))
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return "", nil, &ErrInvalido{"Endereço inválido: use uma URL http:// ou https://."}
		}
		if req.Comando != "" || len(req.Args) > 0 || len(req.Env) > 0 {
			return "", nil, &ErrInvalido{"Servidor remoto (http/sse) usa URL e headers; comando, argumentos e env são só do tipo stdio."}
		}
		cfg["type"] = req.Tipo
		cfg["url"] = u.String()
		if len(req.Headers) > 0 {
			for k := range req.Headers {
				if !chaveHeaderOK.MatchString(k) {
					return "", nil, &ErrInvalido{"Nome de header inválido."}
				}
			}
			cfg["headers"] = req.Headers
		}
	case api.ConectorTipoStdio:
		cmd := strings.TrimSpace(req.Comando)
		if cmd == "" {
			return "", nil, &ErrInvalido{"Informe o comando que inicia o servidor (ex.: npx)."}
		}
		if req.URL != "" || len(req.Headers) > 0 {
			return "", nil, &ErrInvalido{"Servidor stdio usa comando, argumentos e env; URL e headers são só dos tipos http e sse."}
		}
		cfg["type"] = "stdio"
		cfg["command"] = cmd
		args := req.Args
		if args == nil {
			args = []string{}
		}
		cfg["args"] = args
		if len(req.Env) > 0 {
			for k := range req.Env {
				if !chaveEnvOK.MatchString(k) {
					return "", nil, &ErrInvalido{"Nome de variável de ambiente inválido."}
				}
			}
			cfg["env"] = req.Env
		}
	default:
		return "", nil, &ErrInvalido{"Tipo inválido: use http, sse ou stdio."}
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return "", nil, err
	}
	return nome, b, nil
}

func (g *Gerenciador) rodar(ctx context.Context, account, dir string, stdin []byte, args ...string) ([]byte, []byte, error) {
	if g.Rodar != nil {
		return g.Rodar(ctx, account, dir, stdin, args...)
	}
	bin, err := g.Claude()
	if err != nil {
		return nil, nil, err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		cmd.Dir = dir
	}
	cmd.Env = os.Environ()
	if g.Env != nil {
		cmd.Env = append(cmd.Env, g.Env(account)...)
	}
	var out, errb bytes.Buffer
	cmd.Stdin = bytes.NewReader(stdin)
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	return out.Bytes(), errb.Bytes(), err
}

// Adicionar cadastra o servidor e devolve o id com que ele vai aparecer na lista da sessão.
func (g *Gerenciador) Adicionar(ctx context.Context, account, dir string, req api.ConectorNovoRequest) (string, error) {
	nome, cfg, err := MontarJSON(req)
	if err != nil {
		return "", err
	}
	escopo, _ := escopoClaude(req.Escopo)
	stdout, stderr, err := g.rodar(ctx, account, dir, cfg, "mcp", "add-json", "--scope", escopo, nome, "-")
	if err != nil {
		if strings.Contains(strings.ToLower(string(stdout)+string(stderr)), "already exists") {
			return "", ErrNomeEmUso
		}
		// a saída do claude pode repetir a configuração (com segredo): não sai daqui
		return "", errors.New("o claude não conseguiu cadastrar o conector")
	}
	if g.Mudou != nil {
		g.Mudou(account, dir)
	}
	return ID(OrigemDoEscopo(req.Escopo), nome), nil
}

// Remover tira o servidor `nome` da configuração (do escopo que o tiver).
func (g *Gerenciador) Remover(ctx context.Context, account, dir, nome string) error {
	if !nomeOK.MatchString(nome) {
		return &ErrInvalido{"Só dá para remover por aqui os servidores cadastrados no Claude Code (usuário, local ou projeto)."}
	}
	stdout, stderr, err := g.rodar(ctx, account, dir, nil, "mcp", "remove", nome)
	if err != nil {
		saida := strings.ToLower(string(stdout) + string(stderr))
		if strings.Contains(saida, "multiple scopes") || strings.Contains(saida, "exists in multiple") {
			return &ErrInvalido{"“" + nome + "” existe em mais de um escopo; remova pelo terminal com claude mcp remove --scope <escopo> " + nome + "."}
		}
		return errors.New("o claude não conseguiu remover o conector")
	}
	if g.Mudou != nil {
		g.Mudou(account, dir)
	}
	return nil
}
