package accounts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
)

// cofreComItens troca o `security` por um script que imita o Keychain com VÁRIOS itens do mesmo serviço (como o real): `-a <conta>`
// devolve o item daquela conta de login; sem `-a` devolve o primeiro da lista (o que o macOS escolhe). Item vazio = sai com 44.
func cofreComItens(t *testing.T, porConta map[string]string, primeiro string) {
	t.Helper()
	d := t.TempDir()
	var casos strings.Builder
	for acct, json := range porConta {
		arq := filepath.Join(d, "i-"+acct)
		if err := os.WriteFile(arq, []byte(json), 0o600); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&casos, "  *\" -a %s \"*) cat %s ;;\n", acct, arq)
	}
	semA := "exit 44"
	if primeiro != "" {
		arq := filepath.Join(d, "primeiro")
		if err := os.WriteFile(arq, []byte(primeiro), 0o600); err != nil {
			t.Fatal(err)
		}
		semA = "cat " + arq
	}
	script := "#!/bin/sh\ncase \" $* \" in\n  *-w*) case \" $* \" in\n" + casos.String() + "  *\" -a \"*) exit 44 ;;\n  *) " + semA + " ;;\n  esac ;;\n  *) exit 0 ;;\nesac\n"
	p := filepath.Join(d, "security")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := securityBin
	securityBin = p
	t.Cleanup(func() { securityBin = old })
}

func donoDoMac(t *testing.T) string {
	t.Helper()
	u, err := user.Current()
	if err != nil {
		t.Skip("sem usuário atual")
	}
	return u.Username
}

const (
	credMcp  = `{"mcpOAuth":{"x":{"serverName":"y"}}}`
	credReal = `{"claudeAiOauth":{"accessToken":"tok-real","expiresAt":%d},"mcpOAuth":{}}`
)

func svcSoToken(t *testing.T) *Service {
	t.Helper()
	return &Service{Reg: NewMemory(map[string]Entry{"conta-b": {Name: "conta-b", ClaudeConfigDir: "/contas/gg"}}), Now: func() time.Time { return t0 }}
}

// Plano 80, item 1 (conta-b): o Keychain tinha DOIS itens com o mesmo serviço: o do usuário (com o login) e um "unknown"
// criado por um claude sem USER no ambiente, só com credenciais de MCP. `security -s` sem `-a` devolvia o "unknown", o daemon via
// "sem token" e a conta logada e em uso aparecia como no_login. Tem que ler o item do usuário.
func TestKeychainEscolheOItemDoUsuarioQuandoHaDoisComOMesmoServico(t *testing.T) {
	dono := donoDoMac(t)
	cofreComItens(t, map[string]string{dono: fmt.Sprintf(credReal, t0.Add(time.Hour).UnixMilli())}, credMcp)
	tok, err := svcSoToken(t).KeychainToken()(context.Background(), "conta-b")
	if err != nil || tok != "tok-real" {
		t.Fatalf("esperava o token do item do usuário, veio %q, %v", tok, err)
	}
}

// Sem item do usuário, serve qualquer item que traga o login (contas cadastradas com outro nome de conta no Keychain).
func TestKeychainSemItemDoUsuarioUsaOQueTemLogin(t *testing.T) {
	cofreComItens(t, nil, fmt.Sprintf(credReal, t0.Add(time.Hour).UnixMilli()))
	tok, err := svcSoToken(t).KeychainToken()(context.Background(), "conta-b")
	if err != nil || tok != "tok-real" {
		t.Fatalf("%q, %v", tok, err)
	}
}

// Item existe mas nenhum traz o login (só MCP): não é "sem login" (o item está lá): é login incompleto, e o motivo diz isso.
func TestKeychainItemSemCredencialDeAcessoEhLoginIncompleto(t *testing.T) {
	cofreComItens(t, nil, credMcp)
	_, err := svcSoToken(t).KeychainToken()(context.Background(), "conta-b")
	if !errors.Is(err, cost.ErrLoginIncompleto) || errors.Is(err, cost.ErrSemLogin) {
		t.Fatalf("esperava login incompleto, veio %v", err)
	}
	if strings.Contains(err.Error(), "mcpOAuth") {
		t.Fatalf("erro vaza conteúdo: %v", err)
	}
}

// Nenhum item: continua sendo "sem login".
func TestKeychainSemItemNenhumEhSemLogin(t *testing.T) {
	cofreComItens(t, nil, "")
	_, err := svcSoToken(t).KeychainToken()(context.Background(), "conta-b")
	if !errors.Is(err, cost.ErrSemLogin) {
		t.Fatalf("esperava sem login, veio %v", err)
	}
}

// Ponta a ponta no /v1/accounts: logada (item existe) e o único item sem credencial de acesso: o motivo explica (login_incompleto), em vez de
// "no_login" ("ainda não tem login") ao lado de login=logged_in.
func TestContaLogadaSemCredencialDeAcessoExplicaOMotivo(t *testing.T) {
	cs, err := cost.Open(filepath.Join(t.TempDir(), "mesa.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := cs.Migrate(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	cofreComItens(t, nil, credMcp)
	s := svcSoToken(t)
	s.Quota = &cost.QuotaCache{Store: cs, Fetcher: &cost.HTTPFetcher{Token: s.KeychainToken()}, Now: func() time.Time { return t0 }}
	a := byID(s.List(ctx()))["conta-b"]
	if a.Login != api.LoginOK {
		t.Fatalf("o item existe: login=%q", a.Login)
	}
	if a.QuotaReason != api.QuotaReasonLoginIncomplete {
		t.Fatalf("motivo=%q, esperava %q", a.QuotaReason, api.QuotaReasonLoginIncomplete)
	}
}
