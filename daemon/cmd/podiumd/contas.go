package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/accounts"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
)

// abrirContas liga o plano 03 e o 53: contas do accounts.json numa fonte única em memória (recarrega sem reiniciar),
// cota com cache (tabela cost_quota do plano 06, sem segunda cópia) lida com o token do Keychain.
func abrirContas(dir string, c *custo) (*accounts.Service, error) {
	reg, err := accounts.OpenRegistry(accounts.DefaultPath(dir))
	if err != nil {
		return nil, err
	}
	if len(reg.Snapshot()) == 0 {
		log.Printf("podiumd: nenhuma conta em %s: nenhuma sessão abre até ela existir (cadastre pela aba Contas do app ou rode: podiumd accounts add)", accounts.DefaultPath(dir))
	}
	svc := &accounts.Service{Reg: reg, DataDir: dir}
	// Plano 72: token de acesso vencido é renovado pelo claude da conta; o login da tela roda `claude auth login`/`codex login`
	// pelo daemon. Os dois liberam o recuo da cota ao terminar, para a leitura seguinte vir na hora.
	svc.Renovador = &accounts.Renovador{}
	svc.Logins = &accounts.LoginFlows{Depois: func(conta string) {
		if err := svc.Quota.Liberar(conta); err != nil {
			log.Printf("podiumd: conta %s: liberar a cota depois do login: %v", conta, err)
		}
	}}
	svc.Quota = &cost.QuotaCache{
		Store: c.cs,
		Fetcher: &cost.HTTPFetcher{
			Token:  svc.KeychainToken(),
			Client: &http.Client{Timeout: 6 * time.Second},
		},
	}
	return svc, nil
}

const usoAccounts = `uso: podiumd accounts <comando>
  list                                         lista as contas (id, provedor, nome, login, pasta, sessões vivas)
  add --name N --provider claude|codex [--dir PASTA | --own-folder]
                                               cadastra; sem --dir/--own-folder usa a pasta padrão (~/.claude, ~/.codex)
  rename ID NOVO-NOME                          muda o nome (o id não muda)
  remove ID                                    remove (recusa se houver sessão viva; a pasta de login não é apagada)`

// contasAPI é o que os comandos de conta precisam. Com o daemon no ar, vai pela API dele (assim a trava de sessão viva
// vale e a lista em memória se atualiza); sem o daemon, grava direto no accounts.json (ele não tem sessão alguma).
type contasAPI interface {
	List(ctx context.Context) ([]api.Account, error)
	Add(ctx context.Context, r api.CreateAccountRequest) (api.Account, error)
	Rename(ctx context.Context, id, name string) (api.Account, error)
	Remove(ctx context.Context, id string) error
}

type contasLocal struct{ s *accounts.Service }

func (c contasLocal) List(ctx context.Context) ([]api.Account, error) { return c.s.List(ctx), nil }
func (c contasLocal) Add(ctx context.Context, r api.CreateAccountRequest) (api.Account, error) {
	return c.s.Add(ctx, r)
}
func (c contasLocal) Rename(ctx context.Context, id, name string) (api.Account, error) {
	return c.s.Rename(ctx, id, name)
}
func (c contasLocal) Remove(ctx context.Context, id string) error { return c.s.Remove(ctx, id) }

// contasHTTP fala com o daemon em addr usando o token mestre do diretório de dados.
type contasHTTP struct {
	base, token string
	cli         *http.Client
}

func (c contasHTTP) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.cli.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		var env api.ErrorEnvelope
		if json.Unmarshal(b, &env) == nil && env.Error.Message != "" {
			return errors.New(env.Error.Message)
		}
		return fmt.Errorf("o daemon respondeu %d", resp.StatusCode)
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

func (c contasHTTP) List(ctx context.Context) ([]api.Account, error) {
	var l api.AccountList
	err := c.do(ctx, "GET", "/v1/accounts", nil, &l)
	return l.Items, err
}
func (c contasHTTP) Add(ctx context.Context, r api.CreateAccountRequest) (a api.Account, err error) {
	err = c.do(ctx, "POST", "/v1/accounts", r, &a)
	return
}
func (c contasHTTP) Rename(ctx context.Context, id, name string) (a api.Account, err error) {
	err = c.do(ctx, "PATCH", "/v1/accounts/"+url.PathEscape(id), api.RenameAccountRequest{Name: name}, &a)
	return
}
func (c contasHTTP) Remove(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/v1/accounts/"+url.PathEscape(id), nil, nil)
}

// abrirContasCLI escolhe o caminho: daemon no ar (conecta em PODIUM_ADDR) = API; senão, o arquivo.
func abrirContasCLI() (contasAPI, string, error) {
	addr := os.Getenv("PODIUM_ADDR")
	if addr == "" {
		addr = "127.0.0.1:7420"
	}
	dir := dataDir()
	if conn, err := net.DialTimeout("tcp", addr, 300*time.Millisecond); err == nil {
		conn.Close()
		tok, err := api.LoadOrCreateToken(dir)
		if err != nil {
			return nil, "", err
		}
		return contasHTTP{base: "http://" + addr, token: tok, cli: &http.Client{Timeout: 20 * time.Second}}, "daemon em " + addr, nil
	}
	reg, err := accounts.OpenRegistry(accounts.DefaultPath(dir))
	if err != nil {
		return nil, "", err
	}
	return contasLocal{&accounts.Service{Reg: reg, DataDir: dir}}, "arquivo " + accounts.DefaultPath(dir), nil
}

// runAccounts trata "podiumd accounts list|add|rename|remove".
func runAccounts(args []string, out, errw io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(errw, usoAccounts)
		return 2
	}
	if cod, ok := comandoPrivado(args, out, errw); ok {
		return cod
	}
	switch args[0] {
	case "list", "add", "rename", "remove":
	default:
		fmt.Fprintln(errw, usoAccounts)
		return 2
	}
	be, via, err := abrirContasCLI()
	if err != nil {
		fmt.Fprintln(errw, "podiumd accounts:", err)
		return 1
	}
	return runAccountsCmd(be, via, args, out, errw)
}

func runAccountsCmd(be contasAPI, via string, args []string, out, errw io.Writer) int {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	fail := func(err error) int { fmt.Fprintln(errw, "podiumd accounts:", err); return 1 }
	switch args[0] {
	case "list":
		items, err := be.List(ctx)
		if err != nil {
			return fail(err)
		}
		if len(items) == 0 {
			fmt.Fprintln(out, "nenhuma conta; cadastre com: podiumd accounts add --name Nome --provider claude")
		}
		for _, a := range items {
			fmt.Fprintf(out, "%s\t%s\t%s\tlogin=%s\tpasta=%s\tsessoes=%d\n", a.ID, a.Provider, a.Name, a.Login, a.Folder, a.LiveSessions)
		}
	case "add":
		fs := flag.NewFlagSet("accounts add", flag.ContinueOnError)
		fs.SetOutput(errw)
		name := fs.String("name", "", "nome da conta (obrigatório)")
		prov := fs.String("provider", "", "claude ou codex (obrigatório)")
		dir := fs.String("dir", "", "pasta de login existente (padrão: a pasta padrão do agente)")
		own := fs.Bool("own-folder", false, "cria uma pasta própria da conta dentro dos dados do Podium")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		a, err := be.Add(ctx, api.CreateAccountRequest{Name: *name, Provider: *prov, Dir: *dir, OwnFolder: *own})
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(out, "conta %q cadastrada (id %s, login=%s, pasta=%s) via %s\n", a.Name, a.ID, a.Login, a.Folder, via)
		if a.Login == api.LoginOut {
			fmt.Fprintln(out, "falta o login: abra a aba Contas do app e use \"Fazer login\" (ou rode o agente com a pasta dessa conta)")
		}
	case "rename":
		if len(args) != 3 {
			fmt.Fprintln(errw, "uso: podiumd accounts rename ID NOVO-NOME")
			return 2
		}
		a, err := be.Rename(ctx, args[1], args[2])
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(out, "conta %s agora se chama %q\n", a.ID, a.Name)
	case "remove":
		if len(args) != 2 {
			fmt.Fprintln(errw, "uso: podiumd accounts remove ID")
			return 2
		}
		if err := be.Remove(ctx, args[1]); err != nil {
			return fail(err)
		}
		fmt.Fprintf(out, "conta %s removida (a pasta de login não foi apagada)\n", args[1])
	}
	return 0
}
